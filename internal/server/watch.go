package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
)

// sig is what a polling pass sees of a file: its size and modification time.
type sig struct {
	size int64
	mod  time.Time
}

func sigOf(st os.FileInfo) sig { return sig{st.Size(), st.ModTime()} }

func (a sig) equal(b sig) bool { return a.size == b.size && a.mod.Equal(b.mod) }

// Watcher polls one folder, one level deep (spec 11.2), and keeps a Registry
// in step with it: a new plan file is added, a rewritten one is marked
// Changed, a deleted one is marked Missing. A file is acted on only once its
// size and modification time are the same on two consecutive passes, so a
// file still being written is not read half-way. A .sql file is a companion
// of the plan beside it: a new, rewritten or deleted one marks that plan
// Changed, and a .sql file alone is never added.
type Watcher struct {
	reg *Registry
	dir string // absolute

	mu      sync.Mutex
	seen    map[string]sig // every candidate file as of the last pass
	known   map[string]sig // plan files as of the last time they were handled
	skipped map[string]sig // files read and found not to be plans
	sql     map[string]sig // companion files as of the last time they were handled
}

// NewWatcher returns a watcher of dir for reg. The plan files and companions
// of dir that reg already holds count as handled, so the first pass does not
// report them as changed.
func NewWatcher(reg *Registry, dir string) *Watcher {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	w := &Watcher{
		reg:     reg,
		dir:     dir,
		seen:    map[string]sig{},
		known:   map[string]sig{},
		skipped: map[string]sig{},
		sql:     map[string]sig{},
	}
	root, err := reg.folderRoot(dir)
	if err != nil {
		return w // Poll opens the folder once it exists
	}
	for _, e := range w.entries() {
		if st, err := reg.statEntry(e); err == nil {
			w.known[e.Path] = sigOf(st)
		}
		cp := companionPath(e.Path)
		if st, err := regularIn(root, filepath.Base(cp)); err == nil {
			w.sql[cp] = sigOf(st)
		}
	}
	return w
}

// companionPath is the .sql file beside the plan file at path.
func companionPath(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + ".sql"
}

// entries returns the entries of the registry that are files of the watched
// folder.
func (w *Watcher) entries() []*Entry {
	var out []*Entry
	for _, e := range w.reg.List() {
		if e.Path != "" && filepath.Dir(e.Path) == w.dir {
			out = append(out, e)
		}
	}
	return out
}

// Run polls every interval until ctx is done.
func (w *Watcher) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Poll()
		}
	}
}

// Poll makes one polling pass over the folder. Every file is looked at
// through the folder's root, opened once: a link is skipped, and a plan or
// companion that became a link counts as gone.
func (w *Watcher) Poll() {
	w.mu.Lock()
	defer w.mu.Unlock()

	root, err := w.reg.folderRoot(w.dir)
	if err != nil {
		return
	}

	held := map[string]*Entry{}
	for _, e := range w.entries() {
		held[e.Path] = e
	}

	// Deleted files, and companions that came, changed or went.
	for p, e := range held {
		if _, err := w.reg.statEntry(e); err != nil {
			if os.IsNotExist(err) && !e.Missing {
				w.reg.MarkMissing(p)
			}
			continue
		}
		cp := companionPath(p)
		cst, err := regularIn(root, filepath.Base(cp))
		old, had := w.sql[cp]
		switch {
		case err == nil:
			s := sigOf(cst)
			if prev, ok := w.seen[cp]; (!had || !old.equal(s)) && ok && prev.equal(s) {
				w.sql[cp] = s
				w.reg.MarkChanged(p)
			}
			w.seen[cp] = s
		case os.IsNotExist(err) && had:
			delete(w.sql, cp)
			delete(w.seen, cp)
			w.reg.MarkChanged(p)
		}
	}

	des, err := textout.ReadDirIn(root) // sorted by name
	if err != nil {
		return
	}
	seen := map[string]sig{}
	for k, v := range w.seen { // keep the companions seen above
		if strings.EqualFold(filepath.Ext(k), ".sql") {
			seen[k] = v
		}
	}
	for _, de := range des {
		p := filepath.Join(w.dir, de.Name())
		st, err := regularIn(root, de.Name())
		if err != nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(de.Name()))
		if ext == ".sql" {
			continue
		}
		s := sigOf(st)
		seen[p] = s
		prev, ok := w.seen[p]
		stable := ok && prev.equal(s)
		if !stable {
			continue
		}
		// A rewrite that keeps both the size and the modification time is
		// invisible here, by design: that is the rule of spec 11.2.
		if e, ok := held[p]; ok {
			if k, had := w.known[p]; !had {
				w.known[p] = s // added by someone else: not a change
				if e.Missing {
					w.reg.MarkChanged(p)
				}
			} else if !k.equal(s) || e.Missing {
				w.known[p] = s
				w.reg.MarkChanged(p)
			}
			continue
		}
		if k, ok := w.skipped[p]; ok && k.equal(s) {
			continue
		}
		// Handled before, no longer held, file unchanged: the plan was
		// closed. It comes back when the file changes, or leaves and returns
		// (known is forgotten once the file is gone).
		if k, ok := w.known[p]; ok && k.equal(s) {
			continue
		}
		// Past MaxEntries nothing is added, nor read: the file is tried
		// again on a later pass, once plans were closed.
		if w.reg.atCap() {
			continue
		}
		if !isPlanExt(ext) && !w.reg.sniff(root, de.Name(), p) {
			w.skipped[p] = s
			continue
		}
		delete(w.skipped, p)
		// An entry that does not fit under the cap is stored NotLoaded, and
		// being held it is not tried again on the next pass.
		if _, _, err := w.reg.addPath(p, w.dir, false); err != nil {
			continue // MaxEntries reached meanwhile
		}
		w.known[p] = s
		if cst, err := regularIn(root, filepath.Base(companionPath(p))); err == nil {
			w.sql[companionPath(p)] = sigOf(cst)
		}
	}
	w.seen = seen
	for k := range w.known { // forget files that left the folder
		if _, ok := seen[k]; !ok && held[k] == nil { // a held one keeps it through a deletion
			if _, err := regularIn(root, filepath.Base(k)); err != nil {
				delete(w.known, k)
			}
		}
	}
}
