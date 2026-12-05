package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
)

// The strings of testdata/hostile.sqlplan (spec 13): each must reach the
// page as text, and none may run.
const (
	hostileScript = "<script>alert(1)</script>"
	hostileImg    = "<img src=x onerror=alert(1)>"
	hostileJS     = "javascript:alert(1)"
	hostileText   = "SELECT * FROM [<script>alert(1)</script>] AS [javascript:alert(1)] WHERE [id]=@1 AND [lastname]=N'<img src=x onerror=alert(1)>' -- Иванов, 张伟"
)

// needTool skips, or fails when SPA_E2E_REQUIRED=1 says the run needs the
// tool: a skip is never reported as a pass.
func needTool(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("SPA_E2E_REQUIRED") == "1" {
		t.Fatalf("SPA_E2E_REQUIRED=1: "+format, args...)
	}
	t.Skipf(format, args...)
}

// findDeno looks on PATH, then where the Deno installer puts it, which is
// often not on PATH.
func findDeno() string {
	if p, err := exec.LookPath("deno"); err == nil {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(home, ".deno", "bin", "deno")
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p
	}
	return ""
}

// lookChromium looks for Chrome or Chromium on PATH, then for the newest
// Chromium that Playwright downloaded.
func lookChromium() string {
	for _, n := range []string{"chromium-browser", "chromium", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	found, _ := filepath.Glob(filepath.Join(home, ".cache", "ms-playwright", "chromium-*", "chrome-linux*", "chrome"))
	sort.Strings(found)
	if len(found) > 0 {
		return found[len(found)-1]
	}
	return ""
}

// launchChromium starts a headless browser for one test and returns deno's
// path and the browser's DevTools port.
func launchChromium(t *testing.T) (deno, port string) {
	t.Helper()
	chrome := lookChromium()
	if chrome == "" {
		needTool(t, "no Chrome or Chromium found; this test drives the real page in a real browser")
	}
	deno = findDeno()
	if deno == "" {
		needTool(t, "deno not installed; the DevTools protocol needs a WebSocket and Go's standard library has none")
	}
	t.Logf("browser: %s", chrome)
	// Not t.TempDir: the browser goes on writing into its profile while it
	// shuts down, and the framework's cleanup would fail on a directory that
	// is not empty yet. It is removed once the process is gone.
	profile, err := os.MkdirTemp("", "spa-e2e-*")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(chrome,
		"--headless", "--disable-gpu", "--no-sandbox", "--no-first-run",
		"--window-size=1600,1000",
		"--remote-debugging-port=0",
		"--user-data-dir="+profile,
		"about:blank")
	if err := cmd.Start(); err != nil {
		needTool(t, "could not start %s: %v", chrome, err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		// The browser's helper processes can still write for a moment
		// after the main one is gone; measured once in seven runs.
		for range 20 {
			if os.RemoveAll(profile) == nil {
				if _, err := os.Stat(profile); os.IsNotExist(err) {
					break
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	port, err = devToolsPort(profile, 30*time.Second)
	if err != nil {
		t.Fatalf("%v; the browser did not report a debugging port", err)
	}
	return deno, port
}

func devToolsPort(profile string, wait time.Duration) (string, error) {
	deadline := time.Now().Add(wait)
	path := filepath.Join(profile, "DevToolsActivePort")
	for time.Now().Before(deadline) {
		f, err := os.Open(path)
		if err == nil {
			sc := bufio.NewScanner(f)
			ok := sc.Scan()
			port := strings.TrimSpace(sc.Text())
			f.Close()
			if ok && port != "" && port != "0" {
				return port, nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", fmt.Errorf("no DevToolsActivePort in %s after %s", profile, wait)
}

func lastJSONLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "{") {
			return l
		}
	}
	return ""
}

type e2eInjected struct {
	Scripts int `json:"scripts"`
	ImgX    int `json:"imgX"`
	OnError int `json:"onerror"`
	JSURL   int `json:"jsURL"`
}

type e2ePlan struct {
	Opened   bool           `json:"opened"`
	Drawn    bool           `json:"drawn"`
	Nodes    int            `json:"nodes"`
	Links    int            `json:"links"`
	Tabs     []string       `json:"tabs"`
	Icons    map[string]int `json:"icons"`
	Injected e2eInjected    `json:"injected"`
}

type e2eResult struct {
	Problems      []string           `json:"problems"`
	Dialogs       []string           `json:"dialogs"`
	CSP           []string           `json:"csp"`
	Listed        bool               `json:"listed"`
	ListedReload  bool               `json:"listedAfterReload"`
	ScriptsAtLoad int                `json:"scriptsAtLoad"`
	Plans         map[string]e2ePlan `json:"plans"`
	InjectedMain  e2eInjected        `json:"injectedMain"`
	Sync          struct {
		SelectedRows    []string `json:"selectedRows"`
		DiagramSelected []string `json:"diagramSelected"`
		RowClicked      string   `json:"rowClicked"`
		DiagramAfterRow []string `json:"diagramAfterRow"`
		Before          []int    `json:"before"`
		Asc             []int    `json:"asc"`
		Desc            []int    `json:"desc"`
		AscAria         string   `json:"ascAria"`
		DescAria        string   `json:"descAria"`
		ColumnsBefore   []string `json:"columnsBefore"`
		Added           string   `json:"added"`
		ColumnsAdded    []string `json:"columnsAdded"`
		ColumnsRemoved  []string `json:"columnsRemoved"`
	} `json:"sync"`
	Fields struct {
		Header       string   `json:"header"`
		Predicates   []string `json:"predicates"`
		TopOpsObject string   `json:"topOpsObject"`
		Aliases      []string `json:"aliases"`
		Tables       []string `json:"tables"`
	} `json:"fields"`
	TextWindow struct {
		Loaded        bool        `json:"loaded"`
		Text          string      `json:"text"`
		CSP           []string    `json:"csp"`
		ScriptsAtLoad int         `json:"scriptsAtLoad"`
		Injected      e2eInjected `json:"injected"`
	} `json:"textWindow"`
	Text string `json:"text"`
}

// TestE2E loads the real page in a real browser against the real server,
// on a plan whose strings are markup and script (spec 13) and on row_par16,
// and checks what only a browser can answer: that the policy is never
// violated, that nothing runs, that the hostile strings are shown as text,
// that the icons load, and that the diagram and Top Operations share the
// selection, sort and change columns.
func TestE2E(t *testing.T) {
	deno, cdpPort := launchChromium(t)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reg := NewRegistry("")
	hostile, err := reg.AddFile(filepath.Join("testdata", "hostile.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	if hostile.Err != "" {
		t.Fatalf("hostile.sqlplan does not load: %s", hostile.Err)
	}
	if got := hostile.Plan.Statements[0].Text; got != hostileText {
		t.Fatalf("hostile.sqlplan's statement text is %q, want %q", got, hostileText)
	}
	if _, err := reg.AddFile(testcorpus.Path(t, "lab/panel1/row_par16.sqlplan")); err != nil {
		t.Fatal(err)
	}
	srv, err := New(reg, LoadSettings(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	pageURL, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()
	defer func() {
		stop()
		if err := <-served; err != nil {
			t.Errorf("serve: %v", err)
		}
	}()
	u, err := url.Parse(pageURL)
	if err != nil {
		t.Fatal(err)
	}
	textURL := fmt.Sprintf("%s://%s/text?t=%s&plan=%s", u.Scheme, u.Host, u.Query().Get("t"), url.QueryEscape(hostile.ID))

	dctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	run := exec.CommandContext(dctx, deno, "run", "--quiet", "--allow-net=127.0.0.1",
		filepath.Join("testdata", "e2e-driver.js"), pageURL, cdpPort, textURL)
	out, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("driver failed: %v\n%s", err, out)
	}
	var got e2eResult
	if err := json.Unmarshal([]byte(lastJSONLine(string(out))), &got); err != nil {
		t.Fatalf("could not read the driver's report: %v\nraw output:\n%s", err, out)
	}

	if !got.Listed {
		t.Fatal("the plan list never showed the two plans; nothing below means anything")
	}
	if !got.ListedReload {
		t.Fatalf("after a reload of the page (F5) the plan list no longer shows the two plans: the session was lost; problems: %v", got.Problems)
	}
	for _, name := range []string{"hostile.sqlplan", "row_par16.sqlplan"} {
		p, ok := got.Plans[name]
		if !ok || !p.Opened || !p.Drawn || p.Nodes == 0 {
			t.Fatalf("%s: opened=%v drawn=%v with %d nodes; the diagram never showed it", name, p.Opened, p.Drawn, p.Nodes)
		}
		t.Logf("%s: %d nodes clicked, %d links clicked, tabs %v, %d icons", name, p.Nodes, p.Links, p.Tabs, len(p.Icons))
		if len(p.Tabs) < 2 {
			t.Errorf("%s: only the tabs %v were opened", name, p.Tabs)
		}
		if len(p.Icons) == 0 {
			t.Errorf("%s: no operator icon drawn, so none was checked", name)
		}
		for href, w := range p.Icons {
			if w <= 0 {
				t.Errorf("%s: icon %s has naturalWidth %d: it did not load", name, href, w)
			}
		}
		checkInjected(t, name, p.Injected, got.ScriptsAtLoad)
	}
	checkInjected(t, "page at the end", got.InjectedMain, got.ScriptsAtLoad)
	checkInjected(t, "text window", got.TextWindow.Injected, got.TextWindow.ScriptsAtLoad)

	if len(got.Problems) > 0 {
		t.Errorf("the browser reported %d problem(s):\n  %s", len(got.Problems), strings.Join(got.Problems, "\n  "))
	}
	if len(got.Dialogs) > 0 {
		t.Errorf("a dialog opened, so a plan string ran as script: %v", got.Dialogs)
	}
	if len(got.CSP) > 0 {
		t.Errorf("securitypolicyviolation on the page: %v", got.CSP)
	}
	if len(got.TextWindow.CSP) > 0 {
		t.Errorf("securitypolicyviolation in the text window: %v", got.TextWindow.CSP)
	}

	// The hostile strings, and the statement text with its Cyrillic and
	// Chinese characters, shown as they are in the plan.
	for _, s := range []string{hostileScript, hostileImg, hostileJS, hostileText} {
		if !strings.Contains(got.Text, s) {
			t.Errorf("the page never showed %q as text", s)
		}
	}

	// Each hostile string where its field shows it, exactly: the text
	// search above passes on the statement text alone, which contains all
	// three, so a field that escapes twice or drops its string would hide
	// behind it.
	f := got.Fields
	if f.Header != hostileText {
		t.Errorf("statement header shows %q, want %q", f.Header, hostileText)
	}
	if want := "[StackOverflow].[dbo].[" + hostileScript + "].[PK_People_id] AS [" + hostileJS + "]"; f.TopOpsObject != want {
		t.Errorf("Top Operations object cell of node 0 shows %q, want %q", f.TopOpsObject, want)
	}
	if want := "[" + hostileJS + "].lastname=N'" + hostileImg + "'"; !slices.Contains(f.Predicates, want) {
		t.Errorf("the predicates in Properties are %q, want one to be %q", f.Predicates, want)
	}
	if len(f.Aliases) != 4 || slices.ContainsFunc(f.Aliases, func(a string) bool { return a != "["+hostileJS+"]" }) {
		t.Errorf("the Alias cells of Columns are %q, want 4 times %q", f.Aliases, "["+hostileJS+"]")
	}
	if want := "[StackOverflow].[dbo].[" + hostileScript + "]"; len(f.Tables) != 4 || slices.ContainsFunc(f.Tables, func(s string) bool { return s != want }) {
		t.Errorf("the Table cells of Columns are %q, want 4 times %q", f.Tables, want)
	}
	if !got.TextWindow.Loaded || !strings.Contains(got.TextWindow.Text, hostileText) {
		t.Errorf("the text window loaded=%v and does not show the statement text %q", got.TextWindow.Loaded, hostileText)
	}

	s := got.Sync
	if !slices.Equal(s.SelectedRows, []string{"10"}) {
		t.Errorf("node 10 selected in the diagram selects the Top Operations rows %v, want [10]", s.SelectedRows)
	}
	if !slices.Equal(s.DiagramSelected, []string{"10"}) {
		t.Errorf("after clicking node 10 the diagram shows %v selected", s.DiagramSelected)
	}
	if s.RowClicked == "" || !slices.Equal(s.DiagramAfterRow, []string{s.RowClicked}) {
		t.Errorf("clicking the Top Operations row of node %s selects %v in the diagram", s.RowClicked, s.DiagramAfterRow)
	}
	if len(s.Asc) < 2 || !slices.IsSorted(s.Asc) || s.AscAria != "ascending" {
		t.Errorf("sorting on Node: %v (aria-sort %q), want ascending", s.Asc, s.AscAria)
	}
	desc := slices.Clone(s.Desc)
	slices.Reverse(desc)
	if len(s.Desc) < 2 || !slices.IsSorted(desc) || s.DescAria != "descending" {
		t.Errorf("sorting on Node again: %v (aria-sort %q), want descending", s.Desc, s.DescAria)
	}
	if slices.Equal(s.Before, s.Asc) && slices.Equal(s.Before, s.Desc) {
		t.Errorf("sorting changed nothing: %v", s.Before)
	}
	if s.Added == "" || len(s.ColumnsAdded) != len(s.ColumnsBefore)+1 || !slices.Contains(s.ColumnsAdded, s.Added) {
		t.Errorf("ticking column %q: headings %v, then %v", s.Added, s.ColumnsBefore, s.ColumnsAdded)
	}
	// Unticking keeps the order of the full column list, not the one before
	// the change, so the headings are compared as a set.
	if back, before := slices.Sorted(slices.Values(s.ColumnsRemoved)), slices.Sorted(slices.Values(s.ColumnsBefore)); !slices.Equal(back, before) {
		t.Errorf("unticking column %q: headings %v, want those of %v back", s.Added, s.ColumnsRemoved, s.ColumnsBefore)
	}
}

// checkInjected fails on what a plan string turned into markup leaves
// behind: a script element the build did not ship, an image with src x, an
// event handler attribute, a javascript: URL.
func checkInjected(t *testing.T, where string, got e2eInjected, scripts int) {
	t.Helper()
	if got.Scripts != scripts || got.ImgX != 0 || got.OnError != 0 || got.JSURL != 0 {
		t.Errorf("%s: markup from a plan string: %d script elements (%d at load), %d img src=x, %d onerror, %d javascript: URLs",
			where, got.Scripts, scripts, got.ImgX, got.OnError, got.JSURL)
	}
}
