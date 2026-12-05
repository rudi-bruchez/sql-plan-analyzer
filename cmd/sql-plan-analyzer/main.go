// Command sql-plan-analyzer reads SQL Server execution plans and shows where
// the time went: as text or JSON on standard output (-format), or in a local
// browser page (server mode, built in a later task).
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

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

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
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
		_, _, _ = port, noBrowser, watch
		fmt.Fprintln(stderr, "server not built yet: use -format text or -format json")
		return exitError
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
	w := bufio.NewWriter(stdout)
	defer w.Flush()
	for i, f := range files {
		p, err := textout.LoadEngine(f, eng)
		if err != nil {
			fmt.Fprintln(stderr, err)
			if errors.Is(err, textout.ErrPostgresNotSupported) {
				status = max(status, exitUnsupported)
			} else {
				status = max(status, exitError)
			}
			continue
		}
		if *format == "json" {
			err = textout.JSON(w, p)
		} else {
			if i > 0 {
				fmt.Fprintln(w)
			}
			err = textout.Text(w, p, *top)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitError
		}
	}
	return status
}

// planExtensions are the extensions of the files read from a folder.
var planExtensions = map[string]bool{".sqlplan": true, ".sqplan": true, ".xml": true, ".json": true}

// expand replaces each folder of args by its plan files, one level deep
// (spec 11.2), sorted by name. A file named explicitly is kept whatever its
// extension: its engine is then detected from its content.
func expand(args []string, stderr io.Writer) ([]string, int) {
	var out []string
	status := 0
	for _, a := range args {
		st, err := os.Stat(a)
		if err != nil {
			fmt.Fprintln(stderr, err)
			status = exitError
			continue
		}
		if !st.IsDir() {
			out = append(out, a)
			continue
		}
		entries, err := os.ReadDir(a)
		if err != nil {
			fmt.Fprintln(stderr, err)
			status = exitError
			continue
		}
		var names []string
		for _, e := range entries {
			if e.Type().IsRegular() && planExtensions[strings.ToLower(filepath.Ext(e.Name()))] {
				names = append(names, filepath.Join(a, e.Name()))
			}
		}
		sort.Strings(names)
		out = append(out, names...)
	}
	return out, status
}
