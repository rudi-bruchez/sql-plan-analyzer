package server

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// forbiddenSource lists what the page source must never contain (spec 11.4):
// a plan string is text, never markup.
var forbiddenSource = []string{"{@html", "bind:innerHTML", "innerHTML", "outerHTML", "insertAdjacentHTML"}

// staticStyle matches a static style attribute in a template, in any case
// (HTML attribute names are case-insensitive, so STYLE= applies too); the
// style: directive, which has a colon, does not match.
var staticStyle = regexp.MustCompile(`(?i)\bstyle\s*=\s*["']`)

func TestWebSourceHasNoRawHTML(t *testing.T) {
	root := filepath.Join("..", "..", "web", "src")
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("web source folder: %v", err)
	}
	files := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// Fixtures are plan data for the tests, not page source.
			if filepath.Base(p) == "fixtures" && filepath.Base(filepath.Dir(p)) == "lib" {
				return filepath.SkipDir
			}
			return nil
		}
		files++
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			for _, bad := range forbiddenSource {
				if strings.Contains(line, bad) {
					t.Errorf("%s:%d: forbidden %q", p, n, bad)
				}
			}
			if strings.HasSuffix(p, ".svelte") && staticStyle.MatchString(line) {
				t.Errorf("%s:%d: static style attribute (use a style: directive or a class)", p, n)
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no file under web/src: the check looked at nothing")
	}
}
