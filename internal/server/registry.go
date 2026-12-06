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

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/memguard"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// MaxHeldBytes caps the plan files held in memory, raw bytes and companion
// files together (spec 11.3). It is a variable so tests can lower it.
var MaxHeldBytes int64 = 128 << 20

// MaxHeldWeight caps the memory the plans held take, the sum of their
// weights (Plan.Weight, the live heap each took in the child process): a
// quarter of the tool's memory ceiling C, which main sets from C at start
// (768 MiB at the default 3 GiB). Legitimate plans weigh 1.3 to 4.8 times
// their size when large (the 50 MB corpus plan 64 MiB, a 62.4 MB plan of
// 140,000 one-operator statements 298 MiB) and up to 7.7 times when small
// (columnstore_index_delete.sqlplan, 3.9 KB), so 128 MiB of large plans
// stays under it, while a folder of about 100 MiB or more of small dense
// plans can reach it. It is a variable so tests can lower it.
var MaxHeldWeight int64 = memguard.MemoryCeiling / 4

// MaxEntries caps the entries of the registry, loaded or not: GET
// /api/v1/plans marshals every one of them, so the list must stay bounded
// even for entries that hold no bytes. The corpus is 128 files; 10,000 is
// far above any folder of real plans. A folder is cut at it in name order,
// and an upload, a file or a new file seen by the watcher past it is
// refused. It is a variable so tests can lower it.
var MaxEntries = 10_000

// loadSem lets one plan be read and parsed at a time, whatever the route
// (folder, watcher, file, upload, reload): the memory in use is then the
// plans held plus a single load. Requests wait for their turn.
var loadSem = make(chan struct{}, 1)

// loadHook, when set, is called by withLoad while it holds loadSem. It is
// nil in production; tests use it to see the loads overlap or not.
var loadHook func()

// loadBytes parses a plan. It is a variable so tests can watch the calls.
var loadBytes = textout.LoadBytes

// withLoad runs fn holding loadSem, with name recorded as the plan being
// loaded for a ceiling stop. Every read or parse of a plan goes through it
// exactly once; fn must not call withLoad again.
func (r *Registry) withLoad(name string, fn func() error) error {
	loadSem <- struct{}{}
	defer func() { <-loadSem }()
	defer memguard.Loading(name)()
	if loadHook != nil {
		loadHook()
	}
	return fn()
}

// entryCapError is the refusal of a new entry when the registry holds
// MaxEntries of them.
func entryCapError() error {
	return fmt.Errorf("the plan list is at its %s-entry cap; close plans to add more", FormatCount(MaxEntries))
}

// FormatCount writes n with a comma between groups of three digits, as
// "10,000", for the messages that name MaxEntries.
func FormatCount(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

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

// weight is what an entry counts toward MaxHeldWeight: its plan's weight.
func (e *Entry) weight() int64 {
	if e.Plan == nil {
		return 0
	}
	return e.Plan.Weight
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

	// heldBytes is the sum of held() over byID, kept up to date wherever
	// an entry is added, replaced or removed, so that no check walks every
	// entry.
	heldBytes int64
	// heldWeight is the sum of weight() over byID, kept the same way.
	heldWeight int64

	// roots holds the folders read, each opened once, by absolute path:
	// every read of a file found in a folder goes through its root, so the
	// folder renamed and replaced by a link afterwards redirects nothing.
	roots map[string]*folder
	// warned holds, by folder, the last state reported on stderr for a
	// folder whose path no longer names the folder opened, so that each
	// state is said once.
	warned map[string]string
}

// folder is a folder opened by the registry: its root, and the target of
// the link its path was when it was first opened ("" for a real folder).
type folder struct {
	root *os.Root
	link string
	// resolved is filepath.EvalSymlinks of the folder's path at the first
	// open: the place the folder really is, parent directories included.
	resolved string
}

// warnOut receives the notices on folders whose path changed. It is a
// variable so tests can read them.
var warnOut io.Writer = os.Stderr

// NewRegistry returns an empty registry. engine is the -engine override; an
// empty engine means detect it per file.
func NewRegistry(engine plan.Engine) *Registry {
	return &Registry{
		engine: engine,
		byID:   map[string]*Entry{},
		byPath: map[string]string{},
		subs:   map[int]chan struct{}{},
		roots:  map[string]*folder{},
		warned: map[string]string{},
	}
}

// folderRoot returns the root opened on the folder dir (absolute), opening
// it on the first call and returning the same root afterwards. When the
// open fails (the folder does not exist yet), nothing is kept, so a later
// call tries again.
//
// Each call checks that dir still names the folder opened. When dir now
// names another real folder (the folder was deleted and created again),
// that folder is opened in its place. When it names a link, or nothing,
// the root kept is returned: its files are still read through it (none,
// for a deleted folder), the link is never followed, and stderr says so
// once. A folder first opened through a link (named on the command line)
// is opened again only while its path is still a link with the same
// target. Links on a parent directory count too: the folder is opened
// again by walking, from the volume root and following no link, the place
// it resolved to when first opened (so a path first opened through a
// parent link keeps working, and a parent replaced by a link is not
// followed). When that walk is refused, or the place could not be resolved
// at the first open, the folder is not opened again and stderr says so.
func (r *Registry) folderRoot(dir string) (*os.Root, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.roots[dir]; ok {
		return r.checkFolderLocked(dir, f), nil
	}
	f, err := openFolder(dir)
	if err != nil {
		return nil, err
	}
	if r.roots == nil {
		r.roots = map[string]*folder{}
	}
	r.roots[dir] = f
	return f.root, nil
}

// evalSymlinks is filepath.EvalSymlinks; a variable so a test can make it
// fail, as it does on Windows for a junction in a parent component.
var evalSymlinks = filepath.EvalSymlinks

// beforeReopen, when set by a test, runs between the check of dir and the
// walk that opens the folder again: the window a race would use.
var beforeReopen func()

const (
	goneNotice  = "the folder %s is gone; it is read again once a folder is created under that name\n"
	linkNotice  = "the folder %s was replaced by a link, which is not followed: the plans of the link's target are not read\n"
	movedNotice = "the folder %s no longer leads to the folder first opened, and is not read again; restart the tool to read it\n"
)

// openFolder opens the folder dir, recording the target of the link dir
// is, if it is one, and the place dir resolves to. When that place cannot
// be resolved (a junction in a parent directory on Windows), it is
// recorded as "" and the folder is never opened again: it is read only
// through the root opened now.
func openFolder(dir string) (*folder, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	resolved, err := evalSymlinks(dir)
	if err != nil || !filepath.IsAbs(resolved) {
		resolved = ""
	}
	f := &folder{root: root, resolved: resolved}
	if st, err := os.Lstat(dir); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		f.link, _ = os.Readlink(dir)
	}
	return f, nil
}

// openNoFollow opens the absolute path p as a root, walking it from the
// volume root one component at a time. Each component must be a real
// directory, not a link, and the root opened on it must be the directory
// seen by Lstat, so nothing swapped in between is followed.
func openNoFollow(p string) (*os.Root, error) {
	vol := filepath.VolumeName(p)
	r, err := os.OpenRoot(vol + string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	for _, c := range strings.Split(p[len(vol):], string(filepath.Separator)) {
		if c == "" {
			continue
		}
		st, err := r.Lstat(c)
		if err == nil && !st.IsDir() {
			err = errors.New("not a real directory: " + c)
		}
		var nr *os.Root
		if err == nil {
			nr, err = r.OpenRoot(c)
		}
		if err == nil {
			var ns fs.FileInfo
			if ns, err = nr.Stat("."); err != nil || !os.SameFile(st, ns) {
				nr.Close()
				nr, err = nil, errors.New("changed while opened: "+c)
			}
		}
		r.Close()
		if err != nil {
			return nil, err
		}
		r = nr
	}
	return r, nil
}

// checkFolderLocked returns the root to read dir through, f being the
// folder opened on it so far (see folderRoot). The caller holds r.mu.
func (r *Registry) checkFolderLocked(dir string, f *folder) *os.Root {
	held, _ := f.root.Stat(".") // nil when it fails: SameFile is then false
	cur, err := os.Lstat(dir)
	switch {
	case err != nil:
		// Nothing at dir. The notice promises a new read once a folder is
		// created there, which is true only if the folder can be opened
		// again and the directory above it is still the one first opened.
		if f.resolved != "" {
			if up, werr := openNoFollow(filepath.Dir(f.resolved)); werr == nil {
				up.Close()
				r.warnLocked(dir, "gone", goneNotice)
				return f.root
			}
		}
		r.warnLocked(dir, "moved", movedNotice)
		return f.root
	case cur.Mode()&fs.ModeSymlink != 0:
		target, _ := os.Readlink(dir)
		if f.link == "" || target != f.link {
			r.warnLocked(dir, "link", linkNotice)
			return f.root
		}
		if cur, err = os.Stat(dir); err != nil || !cur.IsDir() {
			r.warnLocked(dir, "gone", goneNotice)
			return f.root
		}
	case !cur.IsDir():
		r.warnLocked(dir, "gone", goneNotice)
		return f.root
	case f.link != "":
		// First opened through a link on the command line, now a real
		// directory: not the folder named.
		r.warnLocked(dir, "moved", movedNotice)
		return f.root
	}
	if os.SameFile(held, cur) {
		delete(r.warned, dir)
		return f.root
	}
	// Another folder now has the name. It is opened by walking the place
	// the folder first resolved to, following no link, and kept only if it
	// is the folder dir names now.
	if f.resolved == "" {
		r.warnLocked(dir, "moved", movedNotice)
		return f.root
	}
	if beforeReopen != nil {
		beforeReopen()
	}
	nr, err := openNoFollow(f.resolved)
	if err != nil {
		r.warnLocked(dir, "moved", movedNotice)
		return f.root
	}
	if st, err := nr.Stat("."); err != nil || !os.SameFile(st, cur) {
		nr.Close()
		r.warnLocked(dir, "moved", movedNotice)
		return f.root
	}
	r.roots[dir] = &folder{root: nr, link: f.link, resolved: f.resolved}
	delete(r.warned, dir)
	// A load holds loadSem from the moment it takes a root to its last
	// read: the old root is closed once no load is running, so no load
	// reads through a closed root.
	go func(old *os.Root) {
		loadSem <- struct{}{}
		old.Close()
		<-loadSem
	}(f.root)
	return nr
}

// warnLocked writes the notice format (with dir) to warnOut, unless state
// is the last one reported for dir. The caller holds r.mu.
func (r *Registry) warnLocked(dir, state, format string) {
	if r.warned[dir] == state {
		return
	}
	if r.warned == nil {
		r.warned = map[string]string{}
	}
	r.warned[dir] = state
	fmt.Fprintf(warnOut, format, dir)
}

// Close closes the folders the registry opened. A later read of a folder
// opens it again.
func (r *Registry) Close() error {
	r.mu.Lock()
	roots := r.roots
	r.roots = map[string]*folder{}
	r.mu.Unlock()
	var errs []error
	for _, f := range roots {
		errs = append(errs, f.root.Close())
	}
	return errors.Join(errs...)
}

// regularIn is root.Lstat of name, with a result that is not a regular
// file (a link, a FIFO, a folder) reported as absent.
func regularIn(root *os.Root, name string) (os.FileInfo, error) {
	st, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: fs.ErrNotExist}
	}
	return st, nil
}

// statEntry is what the disk says of the file of e: through its folder's
// root, a link counting as absent, for an entry found in a folder; by path,
// following a link, for a file named on the command line.
func (r *Registry) statEntry(e *Entry) (os.FileInfo, error) {
	if e.Folder == "" {
		return os.Stat(e.Path)
	}
	root, err := r.folderRoot(e.Folder)
	if err != nil {
		return nil, err
	}
	return regularIn(root, e.Name)
}

// AddFile adds the plan file at path, with the file of the same base name
// and the extension .sql beside it as its companion when present (spec
// 9.8). A path already held returns its entry. A file that fails to read or
// parse is kept as an entry with Err; a file that would take the plans held
// past MaxHeldBytes is listed NotLoaded. The error is for a path that cannot
// be made absolute, or a registry already holding MaxEntries entries.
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
	e, _, err := r.addPath(abs, "", false)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return e, nil
}

// AddFolder adds the plan files of dir, one level deep, in name order (spec
// 11.2). Files with a plan extension are always listed, a broken one with
// its error; files with another extension only when DetectEngine recognizes
// their content; .sql files never, since they are companions. Once a file
// would take the plans held past MaxHeldBytes, it and every file after it
// are listed NotLoaded, so the files loaded are a prefix in name order.
// Once the registry holds MaxEntries entries, the plan files left are not
// added: skipped counts those with a plan extension (files with another
// extension are not read past the cap, so not counted). The folder is
// opened once and kept until Close; links inside it are skipped, and a
// folder of more than textout.MaxFolderEntries entries is refused.
func (r *Registry) AddFolder(dir string) (out []*Entry, skipped int, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, 0, err
	}
	root, err := r.folderRoot(abs)
	if err != nil {
		return nil, 0, err
	}
	des, err := textout.ReadDirIn(root) // sorted by name
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", dir, err)
	}
	full := false
	for _, de := range des {
		p := filepath.Join(abs, de.Name())
		if _, err := regularIn(root, de.Name()); err != nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(de.Name()))
		if ext == ".sql" {
			continue
		}
		r.mu.Lock()
		id, held := r.byPath[p]
		var existing *Entry
		if held {
			existing = r.byID[id]
		}
		atCap := len(r.byID) >= MaxEntries
		r.mu.Unlock()
		if held {
			out = append(out, existing)
			continue
		}
		if atCap {
			if isPlanExt(ext) {
				skipped++
			}
			continue
		}
		if !isPlanExt(ext) && !r.sniff(root, de.Name(), p) {
			continue
		}
		e, overCap, err := r.addPath(p, abs, full)
		if err != nil { // the cap was reached meanwhile
			skipped++
			continue
		}
		if overCap {
			full = true
		}
		out = append(out, e)
	}
	return out, skipped, nil
}

// sniff reports whether the file name of the folder opened as root, at
// path p, which has no plan extension, holds a plan that DetectEngine
// recognizes. The read goes through withLoad and OpenIn.
func (r *Registry) sniff(root *os.Root, name, p string) bool {
	return r.withLoad(p, func() error {
		f, err := textout.OpenIn(root, name)
		if err != nil {
			return err
		}
		data, err := textout.ReadLimited(f, sqlserver.MaxPlanBytes)
		f.Close()
		if err != nil {
			return err
		}
		if textout.DetectEngine(p, data) == "" {
			return textout.ErrUnknownFormat
		}
		return nil
	}) == nil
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
// stored NotLoaded; overCap reports the second case. The error is for a
// registry holding MaxEntries entries: nothing is read or stored.
func (r *Registry) addPath(abs, folder string, notLoaded bool) (e *Entry, overCap bool, err error) {
	if r.atCap() {
		return nil, false, entryCapError()
	}
	e = &Entry{Path: abs, Folder: folder, Name: filepath.Base(abs)}
	if notLoaded {
		e.NotLoaded = true
		if st, err := r.statEntry(e); err == nil {
			e.Size = st.Size()
		}
	} else {
		r.load(e)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.byPath[abs]; ok {
		// Added by another goroutine meanwhile: keep the first.
		return r.byID[id], false, nil
	}
	if len(r.byID) >= MaxEntries {
		return nil, false, entryCapError()
	}
	if !e.NotLoaded && (r.heldLocked()+e.held() > MaxHeldBytes || r.heldWeight+e.weight() > MaxHeldWeight) {
		overCap = true
		unload(e)
	}
	r.nextID++
	e.ID = strconv.Itoa(r.nextID)
	r.byPath[abs] = e.ID
	r.insertLocked(e)
	r.notifyLocked()
	return e, overCap, nil
}

// atCap reports whether the registry holds MaxEntries entries.
func (r *Registry) atCap() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byID) >= MaxEntries
}

// insertLocked stores the new entry e, whose ID is set, at the end of the
// list and counts its bytes.
func (r *Registry) insertLocked(e *Entry) {
	r.byID[e.ID] = e
	r.order = append(r.order, e.ID)
	r.heldBytes += e.held()
	r.heldWeight += e.weight()
}

// unload turns e into a NotLoaded entry, holding no bytes and no plan.
func unload(e *Entry) {
	e.NotLoaded = true
	e.Raw, e.Companion, e.Plan, e.Err = nil, nil, nil, ""
}

// load reads e.Path and its companion into e and parses them, holding
// loadSem. A failure is recorded in e.Err.
func (r *Registry) load(e *Entry) {
	r.withLoad(e.Path, func() error {
		r.loadLocked(e)
		return nil
	})
}

// loadLocked is load, called with loadSem held. A file found in a folder
// is read through the folder's root (OpenIn: no link, no FIFO); a file
// named on the command line by path, a link allowed, its companion through
// a root opened on its directory for the load. An entry whose load fails
// keeps neither its bytes nor its companion: nothing serves them, and a
// reload reads the disk again.
func (r *Registry) loadLocked(e *Entry) {
	e.Raw, e.Companion, e.Plan, e.Err, e.NotLoaded = nil, nil, nil, "", false
	defer func() {
		if e.Plan == nil {
			e.Raw, e.Companion = nil, nil
		}
	}()
	var (
		f    *os.File
		root *os.Root
		err  error
	)
	if e.Folder != "" {
		root, err = r.folderRoot(e.Folder)
		if err == nil {
			f, err = textout.OpenIn(root, e.Name)
		}
	} else {
		f, err = os.Open(e.Path)
		if err == nil {
			if rt, err := os.OpenRoot(filepath.Dir(e.Path)); err == nil {
				defer rt.Close()
				root = rt
			}
		}
	}
	if err != nil {
		e.Err = errText(e, err)
		return
	}
	data, err := textout.ReadLimited(f, sqlserver.MaxPlanBytes)
	f.Close()
	if err != nil {
		e.Err = errText(e, err)
		return
	}
	e.Raw = data
	e.Size = int64(len(data))
	if root != nil {
		c, err := textout.CompanionIn(root, filepath.Base(e.Path), e.Path)
		if err != nil {
			e.Err = errText(e, err)
			return
		}
		e.Companion = c
	}
	r.parse(e, e.Path)
}

// parse runs LoadBytes on the bytes e holds. The caller holds loadSem
// (through withLoad); parse does not take it.
func (r *Registry) parse(e *Entry, name string) {
	e.Engine = r.engine
	if e.Engine == "" {
		e.Engine = textout.DetectEngine(name, e.Raw)
	}
	var companion []byte
	if len(e.Companion) > 0 {
		companion = e.Companion
	}
	p, err := loadBytes(name, e.Raw, companion, e.Engine)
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
	if errors.As(err, &pe) && (pe.Path == e.Path || (e.Path != "" && pe.Path == e.Name)) {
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
// past MaxHeldBytes, in which case it names the plans to close, or one
// that would take the list past MaxEntries.
func (r *Registry) AddUpload(name string, data, companion []byte) (*Entry, error) {
	if len(data) > sqlserver.MaxPlanBytes {
		return nil, fmt.Errorf("%s: file over the 64 MiB limit, refused", name)
	}
	if len(companion) > sqlserver.MaxCompanionBytes {
		return nil, fmt.Errorf("%s: %w", name, sqlserver.ErrCompanionLimit)
	}
	e := &Entry{Name: filepath.Base(name), Size: int64(len(data)), Raw: data, Companion: companion}
	r.mu.Lock()
	// The weight is known only once the plan is parsed: checked below.
	if err := r.fitsNewLocked(e.held(), 0); err != nil {
		r.mu.Unlock()
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	r.mu.Unlock()
	r.withLoad(name, func() error {
		r.parse(e, name)
		return nil
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	// Checked again, with the plan's weight: another upload may have been
	// added while parsing.
	if err := r.fitsNewLocked(e.held(), e.weight()); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	r.nextID++
	e.ID = strconv.Itoa(r.nextID)
	r.insertLocked(e)
	r.notifyLocked()
	return e, nil
}

// fitsNewLocked returns an error when a new entry of n bytes and weight w
// would take the list past MaxEntries or the plans held past MaxHeldBytes
// or MaxHeldWeight.
func (r *Registry) fitsNewLocked(n, w int64) error {
	if len(r.byID) >= MaxEntries {
		return entryCapError()
	}
	return r.fitsLocked(n, w, "")
}

// fitsLocked returns an error naming the plans to close when n more bytes
// would take the plans held past MaxHeldBytes, or w more weight past
// MaxHeldWeight. The entry except, being replaced, is not counted.
func (r *Registry) fitsLocked(n, w int64, except string) error {
	total, weight := r.heldBytes, r.heldWeight
	if e, ok := r.byID[except]; ok {
		total -= e.held()
		weight -= e.weight()
	}
	if total+n <= MaxHeldBytes && weight+w <= MaxHeldWeight {
		return nil
	}
	// Refused: the walk is only to name the plans to close.
	var held []*Entry
	for _, id := range r.order {
		if e := r.byID[id]; id != except && e.held() > 0 {
			held = append(held, e)
		}
	}
	sort.SliceStable(held, func(i, j int) bool { return held[i].held() > held[j].held() })
	names := make([]string, len(held))
	for i, e := range held {
		names[i] = e.Name
	}
	msg := fmt.Sprintf("the plans held would exceed the caps for held plans (%d MiB of files, %d MiB of memory)", MaxHeldBytes>>20, MaxHeldWeight>>20)
	if len(names) > 0 {
		msg += "; close one or more of: " + strings.Join(names, ", ")
	}
	return errors.New(msg)
}

// heldLocked returns the bytes the entries hold: the running total.
func (r *Registry) heldLocked() int64 {
	return r.heldBytes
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
	r.heldBytes -= e.held()
	r.heldWeight -= e.weight()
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
		if _, err := r.statEntry(old); errors.Is(err, fs.ErrNotExist) {
			if !old.Missing {
				r.MarkMissing(old.Path)
			}
			return fmt.Errorf("%s: %w", old.Name, ErrFileMissing)
		}
	}
	e := &Entry{ID: old.ID, Path: old.Path, Folder: old.Folder, Name: old.Name}
	if old.Path == "" {
		e.Size, e.Raw, e.Companion = old.Size, old.Raw, old.Companion
		r.withLoad(old.Name, func() error {
			r.parse(e, old.Name)
			return nil
		})
	} else {
		r.load(e)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.byID[id]
	if !ok {
		return fmt.Errorf("plan %s was removed during the reload", id)
	}
	if err := r.fitsLocked(e.held(), e.weight(), id); err != nil {
		return fmt.Errorf("%s: %w", old.Name, err)
	}
	// The entry replaced is the one found now, under the lock: another
	// reload may have replaced old meanwhile.
	r.heldBytes += e.held() - cur.held()
	r.heldWeight += e.weight() - cur.weight()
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
