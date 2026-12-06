// Package server serves the plan viewer: the plans held in memory, the
// watched folders, the JSON API and the embedded page (spec section 11.3).
package server

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// MaxHeldBytes caps the plan files held in memory, raw bytes and companion
// files together (spec 11.3). It is a variable so tests can lower it.
var MaxHeldBytes int64 = 128 << 20

// Entry is one plan in the list: a file, or an upload when Path is empty.
// An entry is never modified once published: every change stores a new
// Entry, so a pointer returned by List or Get stays safe to read on any
// goroutine.
type Entry struct {
	ID        string      `json:"id"`
	Path      string      `json:"path"`
	Folder    string      `json:"folder"`
	Name      string      `json:"name"`
	Size      int64       `json:"size"`
	Engine    plan.Engine `json:"engine"`
	Plan      *plan.Plan  `json:"plan,omitempty"`
	Raw       []byte      `json:"-"`
	Companion []byte      `json:"-"`
	Err       string      `json:"err"`
	Changed   bool        `json:"changed"`
	Missing   bool        `json:"missing"`
	NotLoaded bool        `json:"notLoaded"`
}

// held is what an entry counts toward MaxHeldBytes.
func (e *Entry) held() int64 {
	return int64(len(e.Raw) + len(e.Companion))
}

// Registry holds the plans of a session. It is safe for concurrent use by
// the HTTP handlers and the folder watcher.
type Registry struct {
	engine plan.Engine

	mu      sync.Mutex
	order   []string // IDs in the order they were added
	byID    map[string]*Entry
	byPath  map[string]string // absolute path to ID
	nextID  int
	subs    map[int]chan struct{}
	nextSub int
}

// NewRegistry returns an empty registry. engine is the -engine override; an
// empty engine means detect it per file.
func NewRegistry(engine plan.Engine) *Registry {
	return &Registry{
		engine: engine,
		byID:   map[string]*Entry{},
		byPath: map[string]string{},
		subs:   map[int]chan struct{}{},
	}
}

// AddFile adds the plan file at path, with the file of the same base name
// and the extension .sql beside it as its companion when present (spec
// 9.8). A path already held returns its entry. A file that fails to read or
// parse is kept as an entry with Err; a file that would take the plans held
// past MaxHeldBytes is listed NotLoaded. The error is for a path that cannot
// be made absolute.
func (r *Registry) AddFile(path string) (*Entry, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if id, ok := r.byPath[abs]; ok {
		e := r.byID[id]
		r.mu.Unlock()
		return e, nil
	}
	r.mu.Unlock()
	e, _ := r.addPath(abs, "", false)
	return e, nil
}

// AddFolder adds the plan files of dir, one level deep, in name order (spec
// 11.2). Files with a plan extension are always listed, a broken one with
// its error; files with another extension only when DetectEngine recognizes
// their content; .sql files never, since they are companions. Once a file
// would take the plans held past MaxHeldBytes, it and every file after it
// are listed NotLoaded, so the files loaded are a prefix in name order.
func (r *Registry) AddFolder(dir string) ([]*Entry, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	des, err := os.ReadDir(abs) // sorted by name
	if err != nil {
		return nil, err
	}
	var out []*Entry
	full := false
	for _, de := range des {
		p := filepath.Join(abs, de.Name())
		st, err := os.Stat(p) // follows symbolic links
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(de.Name()))
		if ext == ".sql" {
			continue
		}
		if !isPlanExt(ext) {
			data, err := readLimited(p)
			if err != nil || textout.DetectEngine(p, data) == "" {
				continue
			}
		}
		r.mu.Lock()
		id, held := r.byPath[p]
		var existing *Entry
		if held {
			existing = r.byID[id]
		}
		r.mu.Unlock()
		if held {
			out = append(out, existing)
			continue
		}
		e, overCap := r.addPath(p, abs, full)
		if overCap {
			full = true
		}
		out = append(out, e)
	}
	return out, nil
}

// isPlanExt reports whether ext (lower case, with its dot) names a plan
// file: the extensions DetectEngine maps without reading the content.
func isPlanExt(ext string) bool {
	switch ext {
	case ".sqlplan", ".sqplan", ".xml", ".json":
		return true
	}
	return false
}

// addPath reads and stores the file at the absolute path abs. With
// notLoaded, or when the file does not fit under the cap, the entry is
// stored NotLoaded; overCap reports the second case.
func (r *Registry) addPath(abs, folder string, notLoaded bool) (e *Entry, overCap bool) {
	e = &Entry{Path: abs, Folder: folder, Name: filepath.Base(abs)}
	if notLoaded {
		e.NotLoaded = true
		if st, err := os.Stat(abs); err == nil {
			e.Size = st.Size()
		}
	} else {
		r.load(e)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.byPath[abs]; ok {
		// Added by another goroutine meanwhile: keep the first.
		return r.byID[id], false
	}
	if !e.NotLoaded && r.heldLocked()+e.held() > MaxHeldBytes {
		overCap = true
		unload(e)
	}
	r.nextID++
	e.ID = strconv.Itoa(r.nextID)
	r.byPath[abs] = e.ID
	r.byID[e.ID] = e
	r.order = append(r.order, e.ID)
	r.notifyLocked()
	return e, overCap
}

// unload turns e into a NotLoaded entry, holding no bytes and no plan.
func unload(e *Entry) {
	e.NotLoaded = true
	e.Raw, e.Companion, e.Plan, e.Err = nil, nil, nil, ""
}

// load reads e.Path and its companion into e and parses them. A failure is
// recorded in e.Err.
func (r *Registry) load(e *Entry) {
	e.Raw, e.Companion, e.Plan, e.Err, e.NotLoaded = nil, nil, nil, "", false
	data, err := readLimited(e.Path)
	if err != nil {
		e.Err = errText(e, err)
		return
	}
	e.Raw = data
	e.Size = int64(len(data))
	ext := filepath.Ext(e.Path)
	if !strings.EqualFold(ext, ".sql") {
		cp := strings.TrimSuffix(e.Path, ext) + ".sql"
		if st, err := os.Stat(cp); err == nil && st.Mode().IsRegular() {
			c, err := readCompanion(cp)
			if err != nil {
				e.Err = errText(e, err)
				return
			}
			e.Companion = c
		}
	}
	r.parse(e, e.Path)
}

// parse runs LoadBytes on the bytes e holds.
func (r *Registry) parse(e *Entry, name string) {
	e.Engine = r.engine
	if e.Engine == "" {
		e.Engine = textout.DetectEngine(name, e.Raw)
	}
	var companion []byte
	if len(e.Companion) > 0 {
		companion = e.Companion
	}
	p, err := textout.LoadBytes(name, e.Raw, companion, e.Engine)
	if err != nil {
		e.Err = errText(e, err)
		return
	}
	e.Plan = p
}

// errText is the message of err for the plan list, which shows the entry's
// name and holds its path in a title: the path that prefixes most messages
// is dropped, and any other path in the entry's folder (its companion) is
// cut to its base name.
func errText(e *Entry, err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) && pe.Path == e.Path {
		return pe.Op + ": " + pe.Err.Error()
	}
	s := err.Error()
	for _, p := range []string{e.Path, e.Name} {
		if p != "" && strings.HasPrefix(s, p+": ") {
			s = s[len(p)+2:]
			break
		}
	}
	if e.Path != "" {
		s = strings.ReplaceAll(s, filepath.Dir(e.Path)+string(filepath.Separator), "")
	}
	return s
}

// AddUpload adds a plan received from the page (spec 11.3). Each upload is a
// new entry with a new ID. A plan that fails to parse is kept with Err. The
// error is for a file over 64 MiB, or one that would take the plans held
// past MaxHeldBytes; it names the plans to close.
func (r *Registry) AddUpload(name string, data, companion []byte) (*Entry, error) {
	if len(data) > sqlserver.MaxPlanBytes {
		return nil, fmt.Errorf("%s: file over the 64 MiB limit, refused", name)
	}
	if len(companion) > sqlserver.MaxCompanionBytes {
		return nil, fmt.Errorf("%s: %w", name, sqlserver.ErrCompanionLimit)
	}
	e := &Entry{Name: filepath.Base(name), Size: int64(len(data)), Raw: data, Companion: companion}
	r.mu.Lock()
	if err := r.fitsLocked(e.held(), ""); err != nil {
		r.mu.Unlock()
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	r.mu.Unlock()
	r.parse(e, name)
	r.mu.Lock()
	defer r.mu.Unlock()
	// Checked again: another upload may have been added while parsing.
	if err := r.fitsLocked(e.held(), ""); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	r.nextID++
	e.ID = strconv.Itoa(r.nextID)
	r.byID[e.ID] = e
	r.order = append(r.order, e.ID)
	r.notifyLocked()
	return e, nil
}

// fitsLocked returns an error naming the plans to close when n more bytes
// would take the plans held past MaxHeldBytes. The entry except, being
// replaced, is not counted.
func (r *Registry) fitsLocked(n int64, except string) error {
	var total int64
	var held []*Entry
	for _, id := range r.order {
		if id == except {
			continue
		}
		e := r.byID[id]
		if e.held() > 0 {
			total += e.held()
			held = append(held, e)
		}
	}
	if total+n <= MaxHeldBytes {
		return nil
	}
	sort.SliceStable(held, func(i, j int) bool { return held[i].held() > held[j].held() })
	names := make([]string, len(held))
	for i, e := range held {
		names[i] = e.Name
	}
	msg := fmt.Sprintf("the plans held would exceed %d MiB", MaxHeldBytes>>20)
	if len(names) > 0 {
		msg += "; close one or more of: " + strings.Join(names, ", ")
	}
	return errors.New(msg)
}

// heldLocked returns the bytes the entries hold.
func (r *Registry) heldLocked() int64 {
	var total int64
	for _, e := range r.byID {
		total += e.held()
	}
	return total
}

// Remove drops an entry from memory (never from the disk). It reports
// whether the ID was held.
func (r *Registry) Remove(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byID[id]
	if !ok {
		return false
	}
	delete(r.byID, id)
	if e.Path != "" && r.byPath[e.Path] == id {
		delete(r.byPath, e.Path)
	}
	for i, x := range r.order {
		if x == id {
			r.order = append(r.order[:i:i], r.order[i+1:]...)
			break
		}
	}
	r.notifyLocked()
	return true
}

// List returns the entries in the order they were added.
func (r *Registry) List() []*Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*Entry, len(r.order))
	for i, id := range r.order {
		out[i] = r.byID[id]
	}
	return out
}

// Get returns the entry with the given ID.
func (r *Registry) Get(id string) (*Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byID[id]
	return e, ok
}

// MarkChanged marks the entry of a file rewritten on disk; it is reloaded on
// request (spec 9.2). A file that reappears is no longer missing.
func (r *Registry) MarkChanged(path string) {
	r.mark(path, func(e *Entry) { e.Changed, e.Missing = true, false })
}

// MarkMissing marks the entry of a file deleted from disk.
func (r *Registry) MarkMissing(path string) {
	r.mark(path, func(e *Entry) { e.Missing = true })
}

func (r *Registry) mark(path string, f func(*Entry)) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.byPath[abs]
	if !ok {
		return
	}
	e := *r.byID[id]
	f(&e)
	r.byID[id] = &e
	r.notifyLocked()
}

// ErrFileMissing is the error of Reload on a file that is no longer on
// disk: the plan held in memory is kept.
var ErrFileMissing = errors.New("the file is missing on disk; the plan held in memory is kept")

// Reload reads an entry again: a file from disk, with its companion, which
// clears Changed and Missing and loads a NotLoaded entry; an upload from the
// bytes it holds. A file that now fails to parse keeps the entry with Err.
// The error is for an unknown ID, or a file that would take the plans held
// past MaxHeldBytes, in which case the entry is left as it was.
func (r *Registry) Reload(id string) error {
	r.mu.Lock()
	old, ok := r.byID[id]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("no plan with ID %s", id)
	}
	if old.Path != "" {
		if _, err := os.Stat(old.Path); errors.Is(err, fs.ErrNotExist) {
			if !old.Missing {
				r.MarkMissing(old.Path)
			}
			return fmt.Errorf("%s: %w", old.Name, ErrFileMissing)
		}
	}
	e := &Entry{ID: old.ID, Path: old.Path, Folder: old.Folder, Name: old.Name}
	if old.Path == "" {
		e.Size, e.Raw, e.Companion = old.Size, old.Raw, old.Companion
		r.parse(e, old.Name)
	} else {
		r.load(e)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[id]; !ok {
		return fmt.Errorf("plan %s was removed during the reload", id)
	}
	if err := r.fitsLocked(e.held(), id); err != nil {
		return fmt.Errorf("%s: %w", old.Name, err)
	}
	r.byID[id] = e
	r.notifyLocked()
	return nil
}

// Subscribe returns a channel that receives a signal after every change to
// the registry, and a function that ends the subscription. Signals are
// coalesced: a subscriber that has not read the last one gets no second
// one, and calls List to see the current state. The cancel function may be
// called more than once and from any goroutine; the channel is not closed.
func (r *Registry) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	r.nextSub++
	n := r.nextSub
	r.subs[n] = ch
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.subs, n)
		r.mu.Unlock()
	}
}

// notifyLocked signals every subscriber without blocking.
func (r *Registry) notifyLocked() {
	for _, ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// readCompanion reads at most MaxCompanionBytes+1 bytes of a companion
// file, and refuses a larger one with sqlserver.ErrCompanionLimit.
func readCompanion(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, sqlserver.MaxCompanionBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(data) > sqlserver.MaxCompanionBytes {
		return nil, fmt.Errorf("%s: %w", path, sqlserver.ErrCompanionLimit)
	}
	return data, nil
}

// readLimited reads at most MaxPlanBytes+1 bytes of a file, so that an
// oversized file is refused rather than held in memory whole.
func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, sqlserver.MaxPlanBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(data) > sqlserver.MaxPlanBytes {
		return nil, fmt.Errorf("%s: file over the 64 MiB limit, refused", path)
	}
	return data, nil
}
