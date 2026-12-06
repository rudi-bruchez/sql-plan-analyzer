package textout

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// TestHarmCompanionOverLimit: a companion over MaxCompanionBytes beside a
// plan fails the load with a message naming the limit.
func TestHarmCompanionOverLimit(t *testing.T) {
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "p.sqlplan")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	companion := append([]byte("SELECT 1;\n"), bytes.Repeat([]byte(" "), 16<<20+1-len("SELECT 1;\n"))...)
	if err := os.WriteFile(filepath.Join(dir, "p.sql"), companion, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadEngine(path, "")
	if err == nil || !strings.Contains(err.Error(), "16 MiB") {
		t.Errorf("err = %v, want a refusal naming 16 MiB", err)
	}
}

// symlink makes newname a link to oldname, skipping the test on Windows
// when links need a privilege the account lacks.
func symlink(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

// TestHarmOpenInSwap: OpenIn refuses a file swapped between its check and
// its open. The check is faked to see decoy.sqlplan, a regular file of the
// folder, while the name is a link to a SECRET file of the same folder (the
// root would follow it), then a FIFO, whose open must not block.
func TestHarmOpenInSwap(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "decoy.sqlplan"), []byte("decoy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, "secret.txt", filepath.Join(dir, "x.sqlplan"))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	decoy, err := root.Lstat("decoy.sqlplan")
	if err != nil {
		t.Fatal(err)
	}
	old := lstatIn
	t.Cleanup(func() { lstatIn = old })
	lstatIn = func(root *os.Root, name string) (os.FileInfo, error) {
		if name == "x.sqlplan" || name == "fifo.sqlplan" {
			return decoy, nil
		}
		return old(root, name)
	}

	if f, err := OpenIn(root, "x.sqlplan"); err == nil {
		data, _ := io.ReadAll(f)
		f.Close()
		t.Errorf("OpenIn of a link checked as decoy.sqlplan read %q, want an error", data)
	}

	fifo := filepath.Join(dir, "fifo.sqlplan")
	if !mkfifo(t, fifo) {
		return
	}
	done := make(chan error, 1)
	go func() {
		f, err := OpenIn(root, "fifo.sqlplan")
		if err == nil {
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("OpenIn of a FIFO checked as decoy.sqlplan succeeded, want an error")
		}
	case <-time.After(time.Second):
		unblockFIFO(fifo)
		t.Fatal("OpenIn of a FIFO did not return within 1 s")
	}
}

// TestHarmLoadEngineSkipsLinkedCompanion: a plan named directly loads, and
// a .sql beside it that is a link (here to a file of the same folder that
// would match the statement) is not read.
func TestHarmLoadEngineSkipsLinkedCompanion(t *testing.T) {
	src := testcorpus.Path(t, "lab/panel1/long_statement.sqlplan")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	orig, err := LoadBytes(src, data, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "p.sqlplan")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	secret := orig.Statements[0].Text + ", 99999) -- SECRET\n"
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, "secret.txt", filepath.Join(dir, "p.sql"))
	p, err := LoadEngine(path, "")
	if err != nil {
		t.Fatalf("LoadEngine: %v", err)
	}
	var out bytes.Buffer
	if err := Text(&out, p, DefaultTop); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.CompanionText, "SECRET") || strings.Contains(out.String(), "SECRET") || p.Statements[0].TextSource == "companion" {
		t.Errorf("the linked companion was read: TextSource %q", p.Statements[0].TextSource)
	}
}

// TestHarmLoadEngineReadOnce: ReadLimited reads a regular file into one
// buffer of its size, where io.ReadAll's doubling allocates about 2.4
// times the file.
func TestHarmLoadEngineReadOnce(t *testing.T) {
	const size = 32 << 20
	path := filepath.Join(t.TempDir(), "big.sqlplan")
	w, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte("a"), 1<<20)
	for range size >> 20 {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	data, err := ReadLimited(f, sqlserver.MaxPlanBytes)
	runtime.ReadMemStats(&after)
	if err != nil || len(data) != size {
		t.Fatalf("ReadLimited: %d bytes, %v; want %d", len(data), err, size)
	}
	alloc := after.TotalAlloc - before.TotalAlloc
	t.Logf("ReadLimited of %d bytes allocated %d (%.2f times)", size, alloc, float64(alloc)/size)
	if float64(alloc) > 1.2*size {
		t.Errorf("ReadLimited of %d bytes allocated %d, over 1.2 times the file", size, alloc)
	}
}

// TestHarmDetectBounded: engine detection of a file without a plan
// extension reads JSON a token at a time. A 60 MB array of zeros is ruled
// out at its first number, allocating under 16 MiB; 60 MB of an object
// whose first key holds a long array before its Plan key is recognized in
// under 15 s, its live heap staying under 64 MiB above the start (decoding
// the same text into values holds several hundred MiB); text trailing the
// JSON value rules it out, as on the 1.0 code.
func TestHarmDetectBounded(t *testing.T) {
	const size = 60_000_000
	zeros := make([]byte, 0, size+2)
	zeros = append(zeros, '[')
	for len(zeros) < size-1 {
		zeros = append(zeros, '0', ',')
	}
	zeros = append(zeros, '0', ']')
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := DetectEngine("x.txt", zeros)
	runtime.ReadMemStats(&after)
	if got != "" {
		t.Errorf("array of zeros: engine %q, want none", got)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc >= 16<<20 {
		t.Errorf("array of zeros: %d bytes allocated, want under 16 MiB", alloc)
	}
	zeros = nil

	defer debug.SetGCPercent(debug.SetGCPercent(10))
	ones := make([]byte, 0, size+32)
	ones = append(ones, `[{"a":[`...)
	for len(ones) < size {
		ones = append(ones, '1', ',')
	}
	ones = append(ones, `1],"Plan":{}}]`...)
	runtime.GC()
	heap := func() uint64 {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64()
	}
	start := heap()
	var peak uint64
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			if v := heap(); v > peak {
				peak = v
			}
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
	testplans.WithinTime(t, 15*time.Second, func() {
		got = DetectEngine("x.txt", ones)
	})
	close(done)
	wg.Wait()
	if got != plan.EnginePostgres {
		t.Errorf("object with Plan after a long array: engine %q, want postgres", got)
	}
	if peak > start && peak-start >= 64<<20 {
		t.Errorf("live heap rose %d MiB during detection, want under 64 MiB", (peak-start)>>20)
	}
	t.Logf("live heap rose %d MiB", (max(peak, start)-start)>>20)
	runtime.KeepAlive(ones)

	if got := DetectEngine("x.txt", []byte(`[{"Plan":{}}] trailing`)); got != "" {
		t.Errorf("trailing text: engine %q, want none", got)
	}
}

// TestHarmDetectBoundedToken: a string or a number of 60 MiB in a text
// detected by content is refused before it is decoded, allocating under
// 16 MiB; the PostgreSQL corpus files, named without their extension, are
// still detected.
func TestHarmDetectBoundedToken(t *testing.T) {
	const size = 60 << 20
	for _, c := range []struct {
		name       string
		head, tail string
		fill       byte
	}{
		{"string", `[{"a":"`, `","Plan":{}}]`, 'x'},
		{"number", `[{"a":`, `,"Plan":{}}]`, '1'},
	} {
		data := make([]byte, 0, size+len(c.head)+len(c.tail))
		data = append(data, c.head...)
		data = append(data, bytes.Repeat([]byte{c.fill}, size)...)
		data = append(data, c.tail...)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := DetectEngine("x.txt", data)
		runtime.ReadMemStats(&after)
		if got != "" {
			t.Errorf("%s of 60 MiB: engine %q, want none", c.name, got)
		}
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc >= 16<<20 {
			t.Errorf("%s of 60 MiB: %d bytes allocated, want under 16 MiB", c.name, alloc)
		}
	}
	matches, err := filepath.Glob(filepath.Join("..", "..", "testdata", "plans", "postgres", "*", "*.json"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no PostgreSQL corpus file found: %v", err)
	}
	for _, f := range matches {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if got := DetectEngine("x.txt", data); got != plan.EnginePostgres {
			t.Errorf("%s named x.txt: engine %q, want postgres", f, got)
		}
	}
}
