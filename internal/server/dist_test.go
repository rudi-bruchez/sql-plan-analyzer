package server

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// External references a page that works offline must not contain (spec 13):
// a src or href attribute, a CSS url(), an import specifier, with a scheme
// or protocol-relative (//host, which the browser completes with the page's
// scheme). Other occurrences of http:// stay allowed: a Svelte 5 build holds
// https://svelte.dev/e/... in error strings and XML namespace URIs.
var externalRefs = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["']?\s*https?://`),
	regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["']?\s*//[^/\s"'>]`),
	regexp.MustCompile(`(?i)\burl\(\s*["']?\s*https?://`),
	regexp.MustCompile(`(?i)\burl\(\s*["']?\s*//[^/\s"')]`),
	regexp.MustCompile(`\bimport\s*\(?\s*["'` + "`" + `]\s*https?://`),
	regexp.MustCompile(`\bfrom\s*["'` + "`" + `]\s*https?://`),
	regexp.MustCompile(`@import\s+["']?\s*https?://`),
}

func TestDistIsOffline(t *testing.T) {
	files := 0
	err := fs.WalkDir(distFS, "dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch filepath.Ext(p) {
		case ".html", ".js", ".mjs", ".css":
		default:
			return nil
		}
		files++
		data, err := fs.ReadFile(distFS, p)
		if err != nil {
			return err
		}
		for _, re := range externalRefs {
			if loc := re.FindIndex(data); loc != nil {
				line := 1 + bytes.Count(data[:loc[0]], []byte("\n"))
				t.Errorf("%s:%d: external reference %q", p, line, data[loc[0]:loc[1]])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no page, script or style in dist: the check looked at nothing")
	}
}

// TestDistMatchesSource rebuilds web in a temporary copy and compares the
// result with the committed dist, file list and bytes (spec 11.4).
func TestDistMatchesSource(t *testing.T) {
	required := os.Getenv("SPA_CHECK_DIST") == "1"
	if !required {
		t.Skip("SPA_CHECK_DIST not set: dist drift not checked")
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Fatalf("SPA_CHECK_DIST=1 and npm is missing: %v", err)
	}
	tmp := t.TempDir()
	web := filepath.Join(tmp, "web")
	copyTree(t, filepath.Join("..", "..", "web"), web)
	for _, args := range [][]string{{"ci"}, {"run", "build"}} {
		cmd := exec.Command(npm, args...)
		cmd.Dir = web
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("npm %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	// vite.config.ts writes to ../internal/server/dist, so the copy builds
	// into tmp/internal/server/dist and never touches the real one.
	built := filepath.Join(tmp, "internal", "server", "dist")
	got := listFiles(t, built)
	want := listFiles(t, "dist")
	for _, f := range got {
		if !slices.Contains(want, f) {
			t.Errorf("built but not committed: %s", f)
		}
	}
	for _, f := range want {
		if !slices.Contains(got, f) {
			t.Errorf("committed but not built: %s", f)
		}
	}
	for _, f := range got {
		if !slices.Contains(want, f) {
			continue
		}
		a, _ := os.ReadFile(filepath.Join(built, f))
		b, _ := os.ReadFile(filepath.Join("dist", f))
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs between the build and the committed dist", f)
		}
	}
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// copyTree copies src to dst without node_modules.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
