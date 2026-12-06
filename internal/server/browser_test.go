package server

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const harmToken = "tok-" + "test-token-not-a-secret"
const harmURL = "http://127.0.0.1:4321/?t=" + harmToken + "&x=<\"'>"

// harmRecordLauncher replaces startProcess with a recorder and returns the
// arguments it was given.
func harmRecordLauncher(t *testing.T) *[]string {
	t.Helper()
	var got []string
	old := startProcess
	startProcess = func(name string, args ...string) error {
		got = append([]string{name}, args...)
		return nil
	}
	t.Cleanup(func() { startProcess = old })
	return &got
}

// harmOpenedPage returns the argument that is the path of an existing
// open.html, whatever the shape of the platform's arguments.
func harmOpenedPage(t *testing.T, argv []string) string {
	t.Helper()
	for _, a := range argv {
		if filepath.Base(a) == "open.html" {
			if _, err := os.Stat(a); err == nil {
				return a
			}
		}
	}
	t.Fatalf("no argument is the path of an existing open.html: %q", argv)
	return ""
}

func TestHarmOpenBrowserKeepsTokenOffArgv(t *testing.T) {
	got := harmRecordLauncher(t)
	_, cleanup, err := OpenBrowser(harmURL)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	for _, a := range *got {
		if strings.Contains(a, harmToken) {
			t.Fatalf("argument %q holds the token", a)
		}
	}
	harmOpenedPage(t, *got)
}

func TestHarmOpenBrowserFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits")
	}
	got := harmRecordLauncher(t)
	_, cleanup, err := OpenBrowser(harmURL)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	page := harmOpenedPage(t, *got)
	fi, err := os.Stat(page)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", fi.Mode().Perm())
	}
	di, err := os.Stat(filepath.Dir(page))
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %v, want 0700", di.Mode().Perm())
	}
}

func TestHarmOpenBrowserFileRedirects(t *testing.T) {
	got := harmRecordLauncher(t)
	_, cleanup, err := OpenBrowser(harmURL)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	b, err := os.ReadFile(harmOpenedPage(t, *got))
	if err != nil {
		t.Fatal(err)
	}
	want := "http://127.0.0.1:4321/?t=" + harmToken + "&amp;x=&lt;&#34;&#39;&gt;"
	s := string(b)
	if !strings.Contains(s, "url="+want+"\"") || !strings.Contains(s, "href=\""+want+"\"") {
		t.Errorf("page does not redirect to the escaped URL:\n%s", s)
	}
}

func TestHarmOpenBrowserFailureRemovesDirectory(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	old := startProcess
	startProcess = func(string, ...string) error { return os.ErrNotExist }
	t.Cleanup(func() { startProcess = old })
	_, cleanup, err := OpenBrowser(harmURL)
	if err == nil {
		t.Fatal("want the launcher error")
	}
	cleanup()
	m, _ := filepath.Glob(filepath.Join(tmp, "sql-plan-analyzer-*"))
	if len(m) != 0 {
		t.Errorf("directory left behind after a failed start: %v", m)
	}
}

func TestHarmOpenBrowserCleanup(t *testing.T) {
	got := harmRecordLauncher(t)
	_, cleanup, err := OpenBrowser(harmURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	dir := filepath.Dir(harmOpenedPage(t, *got))
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("directory still there after cleanup: %v", err)
	}
	cleanup()
}
