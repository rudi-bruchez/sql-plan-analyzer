// Command sql-plan-analyzer reads SQL Server execution plans and shows where
// the time went: as text or JSON on standard output (-format), or in a local
// browser page served on 127.0.0.1 (server mode, the default).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/memguard"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/server"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// Exit statuses: 1 for a file that could not be read, 2 for a usage error
// or a PostgreSQL plan (supported from version 1.1).
const (
	exitError       = 1
	exitUnsupported = 2
)

// exitCeiling is the exit status of a stop by the memory ceiling.
const exitCeiling = 3

// The bounds of SPA_MEMORY_CEILING_MB. Under MinCeilingMB a plan cannot be
// loaded at all; MaxCeilingMB (1 TiB) is a bound on typing mistakes, under
// which no product of the ceiling overflows.
const (
	MinCeilingMB = 128
	MaxCeilingMB = 1 << 20
)

// ceilingEnv names the environment variable that replaces the memory
// ceiling, in MiB (tests, and users on small machines).
const ceilingEnv = "SPA_MEMORY_CEILING_MB"

// exit ends the process; tests replace it.
var exit = os.Exit

func main() {
	stop := memguard.Start(ceilingFromEnv(os.Getenv, os.Stderr), ceilingExit)
	status := run(os.Args[1:], os.Stdout, os.Stderr)
	stop()
	exit(status)
}

// ceilingExit stops the tool when the memory ceiling is passed: msg says
// which ceiling and what was being loaded.
func ceilingExit(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	exit(exitCeiling)
}

// ceilingFromEnv returns the memory ceiling: SPA_MEMORY_CEILING_MB in MiB
// when it is an integer from MinCeilingMB to MaxCeilingMB, otherwise
// memguard.MemoryCeiling, with a warning on warn unless the variable is
// empty.
func ceilingFromEnv(getenv func(string) string, warn io.Writer) uint64 {
	v := getenv(ceilingEnv)
	if v == "" {
		return memguard.MemoryCeiling
	}
	mb, err := strconv.ParseUint(v, 10, 64)
	if err != nil || mb < MinCeilingMB || mb > MaxCeilingMB {
		fmt.Fprintf(warn, "%s=%q ignored: want an integer from %d to %d (MiB); the ceiling stays %s\n",
			ceilingEnv, v, MinCeilingMB, MaxCeilingMB, memguard.FormatSize(memguard.MemoryCeiling))
		return memguard.MemoryCeiling
	}
	return mb << 20
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sql-plan-analyzer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: sql-plan-analyzer [flags] [file or folder ...]")
		fs.PrintDefaults()
		fmt.Fprintln(stderr, "With -format json, each plan is one JSON document on its own line (JSON Lines).")
	}
	port := fs.Int("port", 0, "port of the local server; 0 picks any free port, the URL is printed")
	noBrowser := fs.Bool("no-browser", false, "print the URL without opening a browser")
	watch := fs.Bool("watch", false, "watch the folders given for new and changed plans")
	engine := fs.String("engine", "", "sqlserver | postgres, overrides detection")
	format := fs.String("format", "", "text | json: print the analysis and exit, no server; json writes one line per plan (JSON Lines)")
	top := fs.Int("top", textout.DefaultTop, "rows of the top operator sections in text output")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return exitUnsupported
	}
	if *top < 1 {
		fmt.Fprintf(stderr, "-top %d: want 1 or more\n", *top)
		return exitUnsupported
	}
	if *showVersion {
		fmt.Fprintln(stdout, "sql-plan-analyzer", version)
		return 0
	}
	var eng plan.Engine
	switch *engine {
	case "":
	case "sqlserver":
		eng = plan.EngineSQLServer
	case "postgres":
		fmt.Fprintln(stderr, textout.ErrPostgresNotSupported)
		return exitUnsupported
	default:
		fmt.Fprintf(stderr, "-engine %q: want sqlserver or postgres\n", *engine)
		return exitUnsupported
	}
	switch *format {
	case "":
		return serve(fs.Args(), eng, *port, *noBrowser, *watch, stdout, stderr)
	case "text", "json":
	default:
		fmt.Fprintf(stderr, "-format %q: want text or json\n", *format)
		return exitUnsupported
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "-format needs at least one plan file or folder")
		return exitUnsupported
	}
	files, status := expand(fs.Args(), stderr)
	// Each folder's root is closed after its last entry, and those left
	// open when the loop ends early are closed on return.
	closed := map[*os.Root]bool{}
	defer func() {
		for _, f := range files {
			if f.Root != nil && !closed[f.Root] {
				closed[f.Root] = true
				f.Root.Close()
			}
		}
	}()
	if afterExpand != nil {
		afterExpand()
	}
	w := bufio.NewWriter(stdout)
	defer w.Flush()
	for i, f := range files {
		st, fatal := formatOne(w, stderr, f, eng, *format, *top, i > 0)
		if f.Root != nil && (i+1 == len(files) || files[i+1].Root != f.Root) {
			closed[f.Root] = true
			f.Root.Close()
		}
		if fatal {
			return exitError
		}
		status = max(status, st)
	}
	return status
}

// afterExpand, when set, is called by run between the listing of the
// arguments and the loading of the files. It is nil in production; tests
// use it to change the folder in between.
var afterExpand func()

// formatOne loads the plan file of f and writes its analysis to w, inside
// memguard.Loading so that a ceiling stop while writing the output also
// names the file. It returns the exit status for this file, and fatal when
// the output could not be written.
func formatOne(w, stderr io.Writer, f formatInput, eng plan.Engine, format string, top int, sep bool) (status int, fatal bool) {
	defer memguard.Loading(f.Path)()
	var p *plan.Plan
	var err error
	if f.Root != nil {
		p, err = textout.LoadFolderEntry(f.Root, f.Name, f.Path, eng)
	} else {
		p, err = textout.LoadEngine(f.Path, eng)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		if errors.Is(err, textout.ErrPostgresNotSupported) {
			return exitUnsupported, false
		}
		return exitError, false
	}
	if format == "json" {
		err = textout.JSON(w, p)
	} else {
		if sep {
			fmt.Fprintln(w)
		}
		err = textout.Text(w, p, top)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError, true
	}
	return 0, false
}

// addArgs adds the files and folders of args to reg, and watches the
// folders when watch is set until ctx ends. It reports whether a folder is
// watched.
func addArgs(ctx context.Context, reg *server.Registry, args []string, watch bool, stderr io.Writer) bool {
	watching := false
	for _, a := range args {
		// A path that cannot be read stays in the list with its error
		// (AddFile records it), and is reported with the others below.
		st, err := os.Stat(a)
		if err == nil && st.IsDir() {
			var skipped int
			_, skipped, err = reg.AddFolder(a)
			if skipped > 0 {
				fmt.Fprintf(stderr, "%d files beyond the %s-entry cap were skipped\n", skipped, server.FormatCount(server.MaxEntries))
			}
			if watch && err == nil {
				go server.NewWatcher(reg, a).Run(ctx, 2*time.Second)
				watching = true
			}
		} else {
			_, err = reg.AddFile(a)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
		}
	}
	return watching
}

// serve loads the files and folders of args, listens on 127.0.0.1:port,
// prints the URL and opens it unless noBrowser, then serves until
// interrupted. A file that cannot be read is reported and listed with its
// error: the page still opens with the others.
func serve(args []string, eng plan.Engine, port int, noBrowser, watch bool, stdout, stderr io.Writer) int {
	if port < 0 || port > 65535 {
		fmt.Fprintf(stderr, "-port %d: want 0 to 65535\n", port)
		return exitUnsupported
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	reg := server.NewRegistry(eng)
	defer reg.Close()
	watching := addArgs(ctx, reg, args, watch, stderr)
	if watch && !watching {
		fmt.Fprintln(stderr, "-watch: no folder given, nothing to watch")
	}
	for _, e := range reg.List() {
		switch {
		case e.Err != "":
			fmt.Fprintf(stderr, "%s: %s\n", e.Name, e.Err)
		case e.NotLoaded:
			fmt.Fprintf(stderr, "%s: not loaded, the plans held would exceed %d MiB\n", e.Name, server.MaxHeldBytes>>20)
		}
	}
	srv, err := server.New(reg, server.LoadSettings(stderr))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	url, err := srv.Listen(port)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	fmt.Fprintln(stdout, url)
	if !noBrowser {
		name, cleanup, err := server.OpenBrowser(url)
		if err != nil {
			fmt.Fprintf(stderr, "browser not opened (%s: %v): open the URL above\n", name, err)
		}
		// The page holding the token lives until shutdown: a browser may
		// start late, and a killed process leaves a file of a dead server.
		defer cleanup()
	}
	if err := srv.Serve(ctx); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	return 0
}

// planExtensions are the extensions of the files read from a folder.
var planExtensions = map[string]bool{".sqlplan": true, ".sqplan": true, ".xml": true, ".json": true}

// formatInput is one file for -format: a file named on the command line
// (Root nil), or the entry Name of a folder opened as Root. Path names it
// in the output.
type formatInput struct {
	Path string
	Root *os.Root
	Name string
}

// expand replaces each folder of args by its plan files, one level deep
// (spec 11.2), sorted by name. A folder is opened once as a root and listed
// through it, links skipped; its entries are read through that root, so the
// folder replaced by a link after the listing redirects nothing. A folder
// that yields no entry has its root closed here; the others are closed by
// run. A file named explicitly is kept whatever its extension: its engine
// is then detected from its content.
func expand(args []string, stderr io.Writer) ([]formatInput, int) {
	var out []formatInput
	status := 0
	for _, a := range args {
		st, err := os.Stat(a)
		if err != nil {
			fmt.Fprintln(stderr, err)
			status = exitError
			continue
		}
		if !st.IsDir() {
			out = append(out, formatInput{Path: a})
			continue
		}
		root, err := os.OpenRoot(a)
		if err != nil {
			fmt.Fprintln(stderr, err)
			status = exitError
			continue
		}
		entries, err := textout.ReadDirIn(root) // sorted by name
		if err != nil {
			root.Close()
			fmt.Fprintf(stderr, "%s: %v\n", a, err)
			status = exitError
			continue
		}
		n := 0
		for _, e := range entries {
			if e.Type().IsRegular() && planExtensions[strings.ToLower(filepath.Ext(e.Name()))] {
				out = append(out, formatInput{Path: filepath.Join(a, e.Name()), Root: root, Name: e.Name()})
				n++
			}
		}
		if n == 0 {
			root.Close()
		}
	}
	return out, status
}
