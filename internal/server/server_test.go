package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

const testAsset = "/assets/app-test.js"

// testServer is a listening Server whose handler the tests call directly.
type testServer struct {
	*Server
	reg  *Registry
	host string // 127.0.0.1:<port>
	port string
}

// newTestServer returns a server holding row_par16 as plan "1", with its
// settings in a temporary directory and an extra asset in the served build.
func newTestServer(t *testing.T) *testServer {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	idx, err := fs.ReadFile(distFiles, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	txt, err := fs.ReadFile(distFiles, "text.html")
	if err != nil {
		t.Fatal(err)
	}
	old := distFiles
	distFiles = fstest.MapFS{
		"index.html":         {Data: idx},
		"text.html":          {Data: txt},
		"assets/app-test.js": {Data: []byte("console.log(1)\n")},
	}
	t.Cleanup(func() { distFiles = old })

	reg := NewRegistry("")
	if _, err := reg.AddFile(testcorpus.Path(t, "lab/panel1/row_par16.sqlplan")); err != nil {
		t.Fatal(err)
	}
	s, err := New(reg, LoadSettings(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	host := strings.TrimPrefix(u, "http://")
	host = host[:strings.Index(host, "/")]
	return &testServer{Server: s, reg: reg, host: host, port: host[strings.LastIndex(host, ":")+1:]}
}

// do sends a request through the handler with the right Host. token is
// sent in X-Spa-Token when not empty.
func (ts *testServer) do(t *testing.T, method, target, token string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	req.Host = ts.host
	if token != "" {
		req.Header.Set("X-Spa-Token", token)
	}
	rec := httptest.NewRecorder()
	ts.Handler().ServeHTTP(rec, req)
	return rec
}

// apiRoutes is every API route but the events stream.
var apiRoutes = []struct{ method, path string }{
	{"GET", "/api/v1/plans"},
	{"POST", "/api/v1/plans"},
	{"GET", "/api/v1/plans/1"},
	{"DELETE", "/api/v1/plans/1"},
	{"GET", "/api/v1/plans/1/statements/0"},
	{"GET", "/api/v1/plans/1/raw"},
	{"GET", "/api/v1/plans/1/text"},
	{"POST", "/api/v1/plans/1/reload"},
	{"GET", "/api/v1/settings"},
	{"PUT", "/api/v1/settings"},
	{"GET", "/api/v1/nosuchroute"},
}

func TestEveryAPIRouteNeedsToken(t *testing.T) {
	ts := newTestServer(t)
	for _, r := range apiRoutes {
		for _, c := range []struct{ name, target, token string }{
			{"no token", r.path, ""},
			{"wrong token", r.path, strings.Repeat("0", len(ts.token))},
			{"token in ?t= only", r.path + "?t=" + ts.token, ""},
		} {
			rec := ts.do(t, r.method, c.target, c.token, strings.NewReader("{}"))
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s, %s: status %d, want 401", r.method, r.path, c.name, rec.Code)
			}
		}
	}
	// The token passes: every read route answers something other than 401.
	for _, r := range apiRoutes {
		if r.method != "GET" {
			continue
		}
		if rec := ts.do(t, r.method, r.path, ts.token, nil); rec.Code == http.StatusUnauthorized {
			t.Errorf("GET %s with the token: 401", r.path)
		}
	}
	// The events stream and the text window take the token in ?t= only.
	for _, p := range []string{"/api/v1/events", "/text"} {
		if rec := ts.do(t, "GET", p, "", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without ?t=: status %d, want 401", p, rec.Code)
		}
		if rec := ts.do(t, "GET", p, ts.token, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s with the header only: status %d, want 401", p, rec.Code)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		req := httptest.NewRequestWithContext(ctx, "GET", p+"?t="+ts.token, nil)
		req.Host = ts.host
		rec := httptest.NewRecorder()
		ts.Handler().ServeHTTP(rec, req)
		cancel()
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s?t=: status %d, want 200", p, rec.Code)
		}
	}
}

func TestForeignHostRefused(t *testing.T) {
	ts := newTestServer(t)
	other := "1"
	if ts.port == "1" {
		other = "2"
	}
	paths := []string{"/", testAsset, "/api/v1/plans"}
	for _, host := range []string{"evil.example:" + ts.port, "127.0.0.1:" + other, ""} {
		for _, p := range paths {
			req := httptest.NewRequest("GET", p, nil)
			req.Host = host
			req.Header.Set("X-Spa-Token", ts.token)
			rec := httptest.NewRecorder()
			ts.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("Host %q, GET %s: status %d, want 403", host, p, rec.Code)
			}
		}
	}
	for _, host := range []string{"127.0.0.1:" + ts.port, "localhost:" + ts.port} {
		for _, p := range paths {
			req := httptest.NewRequest("GET", p, nil)
			req.Host = host
			req.Header.Set("X-Spa-Token", ts.token)
			rec := httptest.NewRecorder()
			ts.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("Host %q, GET %s: status %d, want 200", host, p, rec.Code)
			}
		}
	}
}

const wantCSP = "default-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func TestHeadersOnEveryResponse(t *testing.T) {
	ts := newTestServer(t)
	type reqCase struct {
		method, target, token, host string
	}
	var cases []reqCase
	for _, r := range apiRoutes {
		if r.method == "DELETE" || r.method == "PUT" || r.method == "POST" {
			cases = append(cases, reqCase{r.method, r.path, "", ts.host}) // 401
			continue
		}
		cases = append(cases, reqCase{r.method, r.path, ts.token, ts.host})
	}
	cases = append(cases,
		reqCase{"GET", "/", "", ts.host},
		reqCase{"GET", testAsset, "", ts.host},
		reqCase{"GET", "/nosuchfile.js", "", ts.host},                     // 404
		reqCase{"GET", "/", "", "evil.example:" + ts.port},                // 403
		reqCase{"GET", "/api/v1/plans", "", ts.host},                      // 401
		reqCase{"GET", "/api/v1/plans/999", ts.token, ts.host},            // 404
		reqCase{"PATCH", "/api/v1/plans", ts.token, ts.host},              // 405
		reqCase{"GET", "/api/v1/plans/1/statements/x", ts.token, ts.host}, // 400
		reqCase{"GET", "/text", "", ts.host},                              // 401
		reqCase{"GET", "/text?t=" + ts.token, "", ts.host},
	)
	codes := map[int]bool{}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.target, nil)
		req.Host = c.host
		if c.token != "" {
			req.Header.Set("X-Spa-Token", c.token)
		}
		rec := httptest.NewRecorder()
		ts.Handler().ServeHTTP(rec, req)
		codes[rec.Code] = true
		h := rec.Result().Header
		where := fmt.Sprintf("%s %s (Host %q, status %d)", c.method, c.target, c.host, rec.Code)
		if got := h.Get("Content-Security-Policy"); got != wantCSP {
			t.Errorf("%s: CSP %q", where, got)
		}
		if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q", where, got)
		}
		if got := h.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy %q", where, got)
		}
		if got := h.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", where, got)
		}
		if _, ok := h["Set-Cookie"]; ok {
			t.Errorf("%s: Set-Cookie present", where)
		}
	}
	for _, want := range []int{200, 400, 401, 403, 404, 405} {
		if !codes[want] {
			t.Errorf("no case answered %d; the error paths are not all covered", want)
		}
	}
}

func TestPageWithoutToken(t *testing.T) {
	ts := newTestServer(t)
	idx, _ := fs.ReadFile(distFiles, "index.html")
	rec := ts.do(t, "GET", "/", "", nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), idx) {
		t.Errorf("GET /: status %d, body equal to index.html %v", rec.Code, bytes.Equal(rec.Body.Bytes(), idx))
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("GET /: Content-Type %q", ct)
	}
	rec = ts.do(t, "GET", testAsset, "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log(1)\n" {
		t.Errorf("GET %s: status %d, body %q", testAsset, rec.Code, rec.Body.String())
	}
}

func TestRawIsAttachment(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, "GET", "/api/v1/plans/1/raw", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("Content-Type %q, want application/octet-stream", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Errorf("Content-Disposition %q, want attachment", cd)
	}
	e, _ := ts.reg.Get("1")
	if !bytes.Equal(rec.Body.Bytes(), e.Raw) {
		t.Error("body is not the raw file")
	}
}

// countingReader counts the bytes read from r.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// zeros is an endless source of the byte 'x'.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

// multipartBody builds an upload body from name/content pairs.
func multipartBody(t *testing.T, files ...[2]string) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, f[0]))
		h.Set("Content-Type", "application/octet-stream")
		pw, err := w.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		pw.Write([]byte(f[1]))
	}
	w.Close()
	return &b, w.FormDataContentType()
}

func TestUploadLimits(t *testing.T) {
	ts := newTestServer(t)

	// One part over 64 MiB, chunked: refused before the whole body is read.
	const boundary = "spa-test-boundary"
	head := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"big.sqlplan\"\r\n" +
		"Content-Type: application/octet-stream\r\n\r\n"
	tail := "\r\n--" + boundary + "--\r\n"
	total := int64(len(head)) + 2*sqlserver.MaxPlanBytes + int64(len(tail))
	body := &countingReader{r: io.MultiReader(strings.NewReader(head), io.LimitReader(zeros{}, 2*sqlserver.MaxPlanBytes), strings.NewReader(tail))}
	req := httptest.NewRequest("POST", "/api/v1/plans", body)
	req.Host = ts.host
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.Header.Set("X-Spa-Token", ts.token)
	rec := httptest.NewRecorder()
	ts.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("part over 64 MiB: status %d, want 413", rec.Code)
	}
	if body.n >= total || body.n > sqlserver.MaxPlanBytes+(1<<20) {
		t.Errorf("part over 64 MiB: %d bytes of %d read, want the reading stopped near 64 MiB", body.n, total)
	}
	if n := len(ts.reg.List()); n != 1 {
		t.Errorf("after the refused upload: %d plans held, want 1", n)
	}

	// Two plans that fit one by one but not together: refused as a whole.
	a, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_par.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	e, _ := ts.reg.Get("1")
	held := int64(len(e.Raw) + len(e.Companion))
	old := MaxHeldBytes
	MaxHeldBytes = held + int64(max(len(a), len(b))) + int64(min(len(a), len(b)))/2
	t.Cleanup(func() { MaxHeldBytes = old })
	before := ts.reg.List()
	changes, stop := ts.reg.Subscribe()
	defer stop()
	mb, ct := multipartBody(t, [2]string{"a.sqlplan", string(a)}, [2]string{"b.sqlplan", string(b)})
	req = httptest.NewRequest("POST", "/api/v1/plans", mb)
	req.Host = ts.host
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-Spa-Token", ts.token)
	rec = httptest.NewRecorder()
	ts.Handler().ServeHTTP(rec, req)
	if rec.Code < 400 {
		t.Errorf("two plans over the cap: status %d, want a refusal", rec.Code)
	}
	if after := ts.reg.List(); !reflect.DeepEqual(after, before) {
		t.Errorf("two plans over the cap: registry changed, %d entries before, %d after", len(before), len(after))
	}
	// Not even for a moment: a plan added then removed signals a change.
	select {
	case <-changes:
		t.Error("two plans over the cap: the registry changed during the request")
	default:
	}

	// Each of them alone fits: the refusal above is the summed check.
	mb, ct = multipartBody(t, [2]string{"a.sqlplan", string(a)})
	req = httptest.NewRequest("POST", "/api/v1/plans", mb)
	req.Host = ts.host
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-Spa-Token", ts.token)
	rec = httptest.NewRecorder()
	ts.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(ts.reg.List()) != 2 {
		t.Errorf("one plan under the cap: status %d, %d plans held, want 200 and 2", rec.Code, len(ts.reg.List()))
	}
}

func TestJSONMatchesAPI(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, "GET", "/api/v1/plans/1/statements/0", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var api map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &api); err != nil {
		t.Fatal(err)
	}
	p, err := textout.Load(testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := textout.JSON(&buf, p); err != nil {
		t.Fatal(err)
	}
	line, _, _ := strings.Cut(buf.String(), "\n")
	var doc struct {
		Statements []json.RawMessage `json:"statements"`
	}
	if err := json.Unmarshal([]byte(line), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Statements) == 0 {
		t.Fatal("textout.JSON: no statements")
	}
	var x, y any
	if err := json.Unmarshal(api["statement"], &x); err != nil {
		t.Fatalf("API statement: %v", err)
	}
	if err := json.Unmarshal(doc.Statements[0], &y); err != nil {
		t.Fatal(err)
	}
	if x == nil || !reflect.DeepEqual(x, y) {
		t.Errorf("API statement and textout.JSON statement differ\napi:  %.300s\njson: %.300s", api["statement"], doc.Statements[0])
	}
}

func TestStatementResponse(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, "GET", "/api/v1/plans/1/statements/0?orient=ttb", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Statement struct {
			Nodes []struct {
				ID            int      `json:"id"`
				SelfElapsedMs *float64 `json:"selfElapsedMs"`
			} `json:"nodes"`
			Findings json.RawMessage `json:"findings"`
		} `json:"statement"`
		Layout struct {
			Boxes []struct {
				ID int `json:"id"`
			} `json:"boxes"`
		} `json:"layout"`
		Orientation string `json:"orientation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range resp.Statement.Nodes {
		if n.ID == 10 {
			found = true
			if n.SelfElapsedMs == nil || math.Abs(*n.SelfElapsedMs-199) > 0.5 {
				t.Errorf("node 10 selfElapsedMs %v, want 199 ± 0.5", n.SelfElapsedMs)
			}
		}
	}
	if !found {
		t.Error("no node 10")
	}
	if len(resp.Layout.Boxes) != len(resp.Statement.Nodes) || len(resp.Statement.Nodes) == 0 {
		t.Errorf("%d layout boxes for %d nodes", len(resp.Layout.Boxes), len(resp.Statement.Nodes))
	}
	ids := map[int]bool{}
	for _, b := range resp.Layout.Boxes {
		ids[b.ID] = true
	}
	for _, n := range resp.Statement.Nodes {
		if !ids[n.ID] {
			t.Errorf("node %d has no layout box", n.ID)
		}
	}
	var findings []json.RawMessage
	if f := bytes.TrimSpace(resp.Statement.Findings); len(f) == 0 || f[0] != '[' || json.Unmarshal(f, &findings) != nil {
		t.Errorf("findings %q, want an array", resp.Statement.Findings)
	}
	if resp.Orientation != "ttb" {
		t.Errorf("orientation %q, want ttb", resp.Orientation)
	}
}

func TestEventsStream(t *testing.T) {
	ts := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ts.Serve(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	}()

	base := "http://" + ts.host
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/v1/events?t="+ts.token, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: status %d, Content-Type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	// The stream says it is open once it has subscribed.
	select {
	case l := <-lines:
		if !strings.HasPrefix(l, ":") {
			t.Fatalf("first line %q, want a comment", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no opening line")
	}

	del, _ := http.NewRequest("DELETE", base+"/api/v1/plans/1", nil)
	del.Header.Set("X-Spa-Token", ts.token)
	dresp, err := http.DefaultClient.Do(del)
	if err != nil {
		t.Fatal(err)
	}
	dresp.Body.Close()
	if dresp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE: status %d", dresp.StatusCode)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("stream ended without an event")
			}
			if strings.HasPrefix(l, "event: plans") {
				return
			}
		case <-deadline:
			t.Fatal("no event after DELETE")
		}
	}
}

func TestPlanListShowsTypeCountDuration(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, "GET", "/api/v1/plans", ts.token, nil)
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("plan list %s: %v", rec.Body.String(), err)
	}
	for k, want := range map[string]string{"planType": `"actual"`, "statementCount": "1", "elapsedMs": "574"} {
		if got := string(list[0][k]); got != want {
			t.Errorf("row_par16 %s = %s, want %s", k, got, want)
		}
	}
	if _, ok := list[0]["plan"]; ok {
		t.Error("the plan list carries the whole plan")
	}

	// Statements of different types make "mixed"; one without elapsed time
	// adds nothing to the total.
	ms := 5.0
	e := &Entry{ID: "9", Plan: &plan.Plan{Statements: []*plan.Statement{
		{Type: plan.PlanActual, ElapsedMs: &ms},
		{Type: plan.PlanEstimated},
	}}}
	it := itemOf(e)
	if it.PlanType != "mixed" || it.StatementCount != 2 || it.ElapsedMs == nil || *it.ElapsedMs != 5 {
		t.Errorf("mixed plan: type %q, count %d, elapsed %v; want mixed, 2, 5", it.PlanType, it.StatementCount, it.ElapsedMs)
	}
	e.Plan.Statements[1] = &plan.Statement{Type: plan.PlanActual, ElapsedMs: &ms}
	if it := itemOf(e); it.PlanType != "actual" || it.ElapsedMs == nil || *it.ElapsedMs != 10 {
		t.Errorf("two actual statements of 5 ms: type %q, elapsed %v; want actual, 10", it.PlanType, it.ElapsedMs)
	}
}

func TestPagesNotServedByAssetPath(t *testing.T) {
	ts := newTestServer(t)
	for _, p := range []string{"/text.html", "/index.html"} {
		if rec := ts.do(t, "GET", p, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s without token: status %d, want 404", p, rec.Code)
		}
		if rec := ts.do(t, "GET", p+"?t="+ts.token, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s?t=: status %d, want 404", p, rec.Code)
		}
	}
	// Unclean paths are redirected by the mux to the clean one, refused above.
	for _, p := range []string{"/./text.html", "/assets/../text.html"} {
		rec := ts.do(t, "GET", p, "", nil)
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusTemporaryRedirect || loc != "/text.html" {
			t.Errorf("GET %s: status %d, Location %q, want 307 to /text.html", p, rec.Code, loc)
		}
	}
	txt, _ := fs.ReadFile(distFiles, "text.html")
	if rec := ts.do(t, "GET", "/text?t="+ts.token, "", nil); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), txt) {
		t.Errorf("GET /text?t=: status %d, body is text.html %v", rec.Code, bytes.Equal(rec.Body.Bytes(), txt))
	}
	if rec := ts.do(t, "GET", "/", "", nil); rec.Code != http.StatusOK {
		t.Errorf("GET /: status %d", rec.Code)
	}
}

func TestPlanSummary(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(t, "GET", "/api/v1/plans/1", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var ps struct {
		ID         string                       `json:"id"`
		Name       string                       `json:"name"`
		Engine     string                       `json:"engine"`
		Statements []map[string]json.RawMessage `json:"statements"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
		t.Fatal(err)
	}
	if ps.ID != "1" || ps.Name != "row_par16.sqlplan" || ps.Engine != "sqlserver" || len(ps.Statements) != 1 {
		t.Fatalf("header id %q name %q engine %q, %d statements", ps.ID, ps.Name, ps.Engine, len(ps.Statements))
	}
	st := ps.Statements[0]
	for k, want := range map[string]string{
		"index": "0", "parentIndex": "-1", "kind": `"StmtSimple"`, "type": `"actual"`,
		"elapsedMs": "574", "cpuMs": "2084", "estimatedCost": "24.6419",
		"estRows": "301", "actualRows": "301", "operationCount": "13", "warningCount": "0",
		"warnings": "[]",
	} {
		if got := string(st[k]); got != want {
			t.Errorf("statement 0 %s = %s, want %s", k, got, want)
		}
	}
	// The plan's WaitStats, longest first: eight waits, CXPACKET 7,418 ms
	// (61,714 waits) the longest. Until Task 21 the parser dropped them and
	// this test asserted an empty list.
	var waits []plan.Wait
	json.Unmarshal(st["waits"], &waits)
	if len(waits) != 8 || waits[0] != (plan.Wait{Type: "CXPACKET", TimeMs: 7418, Count: 61714}) {
		t.Errorf("statement 0 waits %+v, want 8 waits, CXPACKET 7418 ms first", waits)
	}
	var first string
	json.Unmarshal(st["firstLine"], &first)
	if !strings.HasPrefix(first, "select s.name, count(*) c") || strings.Contains(first, "\n") {
		t.Errorf("firstLine %q", first)
	}
}

func TestPlanText(t *testing.T) {
	ts := newTestServer(t)
	e, _ := ts.reg.Get("1")
	rec := ts.do(t, "GET", "/api/v1/plans/1/text", ts.token, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("status %d, Content-Type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got := rec.Body.String(); got != e.Plan.Statements[0].Text || !strings.HasPrefix(got, "select s.name") {
		t.Errorf("row_par16 text %.80q, want the statement text", got)
	}

	// With a companion file, its text; several statements otherwise joined
	// by a blank line.
	c, err := ts.reg.AddFile(testcorpus.Path(t, "lab/capture/batch_comments.sqlplan"))
	if err != nil || c.Plan == nil {
		t.Fatalf("batch_comments: %v", err)
	}
	comp, err := os.ReadFile(testcorpus.Path(t, "lab/capture/batch_comments.sql"))
	if err != nil {
		t.Fatal(err)
	}
	rec = ts.do(t, "GET", "/api/v1/plans/"+c.ID+"/text", ts.token, nil)
	if got := rec.Body.String(); got == "" || got != c.Plan.CompanionText || strings.TrimSpace(got) != strings.TrimSpace(string(comp)) {
		t.Errorf("batch_comments text %.120q, want the companion file", got)
	}
	noComp := *c
	p := *c.Plan
	p.CompanionText = ""
	noComp.Plan, noComp.ID = &p, "x"
	ts.reg.mu.Lock()
	ts.reg.byID["x"] = &noComp
	ts.reg.order = append(ts.reg.order, "x")
	ts.reg.mu.Unlock()
	var parts []string
	for _, st := range p.Statements {
		parts = append(parts, st.Text)
	}
	if got := ts.do(t, "GET", "/api/v1/plans/x/text", ts.token, nil).Body.String(); len(parts) < 2 || got != strings.Join(parts, "\n\n") {
		t.Errorf("%d statements without companion: text %.120q, want them joined by a blank line", len(parts), got)
	}
}

func TestReloadShowsNewContent(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	p := dir + "/plan.sqlplan"
	serial, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	par16, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, serial, 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := ts.reg.AddFile(p)
	if err != nil || e.Plan == nil {
		t.Fatalf("AddFile: %v", err)
	}
	count := func() string {
		rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID, ts.token, nil)
		var ps struct {
			Statements []map[string]json.RawMessage `json:"statements"`
		}
		json.Unmarshal(rec.Body.Bytes(), &ps)
		if len(ps.Statements) == 0 {
			t.Fatalf("no statements: %s", rec.Body.String())
		}
		return string(ps.Statements[0]["operationCount"]) + "/" + string(ps.Statements[0]["elapsedMs"])
	}
	before := count()
	if err := os.WriteFile(p, par16, 0o600); err != nil {
		t.Fatal(err)
	}
	ts.reg.MarkChanged(p)
	rec := ts.do(t, "POST", "/api/v1/plans/"+e.ID+"/reload", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reload: status %d: %s", rec.Code, rec.Body.String())
	}
	var it PlanItem
	if err := json.Unmarshal(rec.Body.Bytes(), &it); err != nil || it.Changed || it.Size != int64(len(par16)) {
		t.Errorf("reload answer %s: changed %v size %d, want false and %d", rec.Body.String(), it.Changed, it.Size, len(par16))
	}
	if after := count(); after != "13/574" || after == before {
		t.Errorf("after reload operationCount/elapsedMs %s (before %s), want 13/574", after, before)
	}
	if rec := ts.do(t, "POST", "/api/v1/plans/999/reload", ts.token, nil); rec.Code != http.StatusNotFound {
		t.Errorf("reload of an unknown plan: status %d, want 404", rec.Code)
	}
}

func TestServeReturnsOnListenerError(t *testing.T) {
	ts := newTestServer(t)
	ts.Close() // the listener fails at the first Accept
	done := make(chan error, 1)
	go func() { done <- ts.Serve(context.Background()) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("Serve on a closed listener returned nil, want the error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve on a closed listener did not return")
	}
}

func TestPlanListElapsedSkipsUnmeasured(t *testing.T) {
	ts := newTestServer(t)
	// deleted_scan: two actual statements of 2 ms and 1 ms.
	data, err := os.ReadFile(testcorpus.Path(t, "corpus/deleted_scan.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	first := []byte(`<QueryTimeStats CpuTime="2" ElapsedTime="2" />`)
	if bytes.Count(data, first) != 1 {
		t.Fatalf("deleted_scan: %d copies of %s, want 1", bytes.Count(data, first), first)
	}
	unmeasured := bytes.Replace(data, first, nil, 1)
	est, err := os.ReadFile(testcorpus.Path(t, "lab/capture/batch_comments.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		data    []byte
		elapsed string
	}{
		{"deleted_scan.sqlplan", data, "3"},
		{"deleted_scan_one_untimed.sqlplan", unmeasured, "1"},
		{"batch_comments.sqlplan", est, "null"},
	} {
		e, err := ts.reg.AddUpload(c.name, c.data, nil)
		if err != nil || e.Plan == nil {
			t.Fatalf("%s: %v %s", c.name, err, e.Err)
		}
		if c.name == "deleted_scan_one_untimed.sqlplan" && (len(e.Plan.Statements) != 2 || e.Plan.Statements[0].ElapsedMs != nil || e.Plan.Statements[1].ElapsedMs == nil) {
			t.Fatalf("%s: the edit did not leave statement 0 untimed and statement 1 timed", c.name)
		}
		var list []map[string]json.RawMessage
		json.Unmarshal(ts.do(t, "GET", "/api/v1/plans", ts.token, nil).Body.Bytes(), &list)
		var got map[string]json.RawMessage
		for _, it := range list {
			if string(it["id"]) == `"`+e.ID+`"` {
				got = it
			}
		}
		if got == nil {
			t.Fatalf("%s: not in the plan list", c.name)
		}
		if string(got["elapsedMs"]) != c.elapsed {
			t.Errorf("%s: elapsedMs %s, want %s", c.name, got["elapsedMs"], c.elapsed)
		}
	}
}

func TestStatementSummarySpills(t *testing.T) {
	ts := newTestServer(t)
	e, err := ts.reg.AddFile(testcorpus.Path(t, "corpus/spilltotempdb.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID, ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var ps PlanSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
		t.Fatal(err)
	}
	if len(ps.Statements) != 1 {
		t.Fatalf("%d statements, want 1", len(ps.Statements))
	}
	st := ps.Statements[0]
	// Node 2 (Sort) has SpillToTempDb and SortSpillDetails: one spilling
	// operator. Node 3 has ColumnsWithNoStatistics: a warning, no spill.
	if st.WarningCount != 3 || st.SpillCount != 1 {
		t.Errorf("warningCount %d spillCount %d, want 3 and 1", st.WarningCount, st.SpillCount)
	}
	if st.EstimatedCostShare == nil || *st.EstimatedCostShare != 1 {
		t.Errorf("estimatedCostShare %v, want 1 for the only statement", st.EstimatedCostShare)
	}
}

// TestStatementResponseSpillNodes checks the operators the diagram marks
// with a spill badge: decided here with analysis.IsSpill, not in the page.
func TestStatementResponseSpillNodes(t *testing.T) {
	ts := newTestServer(t)
	e, err := ts.reg.AddFile(testcorpus.Path(t, "corpus/spilltotempdb.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID+"/statements/0", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		SpillNodeIDs []int `json:"spillNodeIds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	// Node 2 (Sort) has SpillToTempDb and SortSpillDetails, listed once;
	// node 3 has ColumnsWithNoStatistics, a warning but no spill.
	if len(resp.SpillNodeIDs) != 1 || resp.SpillNodeIDs[0] != 2 {
		t.Errorf("spillNodeIds %v, want [2]", resp.SpillNodeIDs)
	}
	// A statement without spills answers an empty list, not null.
	rec = ts.do(t, "GET", "/api/v1/plans/1/statements/0", ts.token, nil)
	if !strings.Contains(rec.Body.String(), `"spillNodeIds":[]`) {
		t.Errorf("row_par16: want \"spillNodeIds\":[] in the response")
	}
}

// TestStatementResponseEstimateErrors checks the operators whose output
// edge the diagram colors: estimate off by analysis.EstimateErrorFactor or
// more, either way, the bound included.
func TestStatementResponseEstimateErrors(t *testing.T) {
	ts := newTestServer(t)
	e, err := ts.reg.AddFile(testcorpus.Path(t, "corpus/batch_hash_table_build.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID+"/statements/0", ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Under []int `json:"underestimatedNodeIds"`
		Over  []int `json:"overestimatedNodeIds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	// Node 6 (Parallelism) returned 12 times its estimate. Node 182 (Batch
	// Hash Table Build) has a factor of exactly 0.1, on the bound.
	wantOver := []int{0, 2, 11, 20, 25, 38, 47, 56, 65, 78, 89, 100, 111, 135, 164, 171, 182}
	if !slices.Equal(resp.Under, []int{6}) {
		t.Errorf("underestimatedNodeIds %v, want [6]", resp.Under)
	}
	if !slices.Equal(resp.Over, wantOver) {
		t.Errorf("overestimatedNodeIds %v, want %v", resp.Over, wantOver)
	}
}

// TestEstimateErrorsBounds pins both bounds of the estimate error lists:
// a factor of exactly 10 is underestimated, exactly 0.1 overestimated.
func TestEstimateErrorsBounds(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	st := &plan.Statement{}
	for i, v := range []*float64{f(10), f(9.999), f(0.1), f(0.10001), nil, f(1)} {
		n := plan.NewNode()
		n.ID = i
		n.ErrorFactor = v
		st.Nodes = append(st.Nodes, n)
	}
	under, over := estimateErrors(st)
	if !slices.Equal(under, []int{0}) || !slices.Equal(over, []int{2}) {
		t.Errorf("under %v over %v, want [0] and [2]", under, over)
	}
}

func TestStatementSummaryCostShare(t *testing.T) {
	ts := newTestServer(t)
	e, err := ts.reg.AddFile(testcorpus.Path(t, "corpus/Cursors/Keyset Cursor.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID, ts.token, nil)
	var ps PlanSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
		t.Fatal(err)
	}
	if len(ps.Statements) != 15 {
		t.Fatalf("%d statements, want 15", len(ps.Statements))
	}
	// StatementSubTreeCost of the plan file: 0.0246729 (PopulateQuery),
	// 0.0165768 (FetchQuery), 0.013293 (UPDATE), 0.0032875 (SELECT).
	const total = 0.0246729 + 0.0165768 + 0.013293 + 0.0032875
	for i, want := range map[int]float64{0: 0, 2: 0.0246729 / total, 3: 0.0165768 / total, 9: 0.013293 / total, 14: 0.0032875 / total} {
		got := ps.Statements[i].EstimatedCostShare
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Errorf("statement %d estimatedCostShare %v, want %g", i, got, want)
		}
	}
}

func TestCostSharesZeroTotal(t *testing.T) {
	sts := []*plan.Statement{{EstimatedCost: 0}, {EstimatedCost: 0}}
	for i, s := range costShares(sts) {
		if s != nil {
			t.Errorf("statement %d share %v, want null when the batch total is 0", i, *s)
		}
	}
}

// deref prints a *float64 as its value, or nil.
func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// TestBatchTotals: the batch Overview's totals (spec 9.6) add up the
// statements that have a value, waits by type, longest first.
func TestBatchTotals(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	ps := PlanSummary{Statements: []StatementSummary{
		{Index: 0, ElapsedMs: f(10), CPUMs: f(8), Waits: []plan.Wait{{Type: "CXPACKET", TimeMs: 4, Count: 2}}},
		{Index: 1, Waits: []plan.Wait{}},
		{Index: 2, ElapsedMs: f(30), CPUMs: f(20), Waits: []plan.Wait{{Type: "PAGEIOLATCH_SH", TimeMs: 5, Count: 1}, {Type: "CXPACKET", TimeMs: 3, Count: 1}}},
	}}
	batchTotals(&ps)
	if ps.ElapsedMs == nil || *ps.ElapsedMs != 40 || ps.CPUMs == nil || *ps.CPUMs != 28 {
		t.Errorf("elapsed %v cpu %v, want 40 and 28", deref(ps.ElapsedMs), deref(ps.CPUMs))
	}
	want := []plan.Wait{{Type: "CXPACKET", TimeMs: 7, Count: 3}, {Type: "PAGEIOLATCH_SH", TimeMs: 5, Count: 1}}
	if !slices.Equal(ps.Waits, want) {
		t.Errorf("waits %+v, want %+v", ps.Waits, want)
	}
	if ps.WaitTotalMs == nil || *ps.WaitTotalMs != 12 || ps.WaitRatio == nil || *ps.WaitRatio != 12.0/40 {
		t.Errorf("wait total %v ratio %v, want 12 and 0.3", deref(ps.WaitTotalMs), deref(ps.WaitRatio))
	}
	if s := ps.Statements[2].ElapsedShare; s == nil || *s != 0.75 {
		t.Errorf("statement 2 elapsedShare %v, want 0.75", deref(s))
	}
	if ps.Statements[1].ElapsedShare != nil {
		t.Error("an unmeasured statement has an elapsed share")
	}
	empty := PlanSummary{Statements: []StatementSummary{{Waits: []plan.Wait{}}}}
	batchTotals(&empty)
	if empty.ElapsedMs != nil || empty.WaitTotalMs != nil || empty.WaitRatio != nil || empty.Waits == nil {
		t.Errorf("estimated batch: %+v, want null totals and an empty wait list", empty)
	}
}

// The API refuses to reload a plan whose file is missing, with 409 and a
// message that says so, and keeps serving the plan held.
func TestReloadMissingFileRefused(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "gone.sqlplan")
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	e, _ := ts.reg.AddFile(p)
	os.Remove(p)
	ts.reg.MarkMissing(p)
	rec := ts.do(t, "POST", "/api/v1/plans/"+e.ID+"/reload", ts.token, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "missing") {
		t.Errorf("reload of a missing file: %d %q, want 409 saying the file is missing", rec.Code, rec.Body.String())
	}
	if rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID, ts.token, nil); rec.Code != http.StatusOK {
		t.Errorf("the plan held is no longer served: %d %s", rec.Code, rec.Body.String())
	}
}

// The statements tree and the Overview give the same returned rows: on a
// statement whose root has no counters (a Compute Scalar), actualRows is
// Go's RowsReturned, not the root's missing value.
func TestStatementSummaryRowsReturned(t *testing.T) {
	ts := newTestServer(t)
	e, err := ts.reg.AddFile(testcorpus.Path(t, "corpus/stack overflow/how unsung am i.sqlplan"))
	if err != nil || e.Plan == nil {
		t.Fatalf("AddFile: %v %s", err, e.Err)
	}
	checked := 0
	for _, st := range e.Plan.Statements {
		root := st.Root()
		if root == nil || root.ActualTotalRows != nil || st.RowsReturned == nil {
			continue
		}
		checked++
		got := summarize(st)
		if got.ActualRows == nil || *got.ActualRows != *st.RowsReturned {
			t.Errorf("statement %d: actualRows %v, want RowsReturned %v", st.Index, deref(got.ActualRows), *st.RowsReturned)
		}
	}
	if checked == 0 {
		t.Fatal("no statement whose root has no counters: the test checks nothing")
	}
}

// TestHarmRawRefusedForFailedParse: a folder entry that fails to parse
// holds no bytes, and the raw route serves nothing for a plan that failed,
// even an upload, which keeps its bytes for its reload.
func TestHarmRawRefusedForFailedParse(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.sqlplan"), []byte("SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, r, "x.sqlplan"); e == nil || e.Err == "" {
		t.Fatalf("entry %+v, want x.sqlplan with its error", e)
	}
	r.mu.Lock()
	held := r.heldBytes
	r.mu.Unlock()
	if held != 0 {
		t.Errorf("running total of held bytes %d after a failed folder entry, want 0", held)
	}

	ts := newTestServer(t)
	e, err := ts.reg.AddUpload("x.sqlplan", []byte("SECRET"), nil)
	if err != nil || e.Err == "" {
		t.Fatalf("AddUpload: %+v, %v; want an entry with its error", e, err)
	}
	for _, q := range []string{"", "?as=text"} {
		rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID+"/raw"+q, ts.token, nil)
		if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), "SECRET") {
			t.Errorf("GET raw%s of a failed upload: status %d, body %q; want 409 without SECRET", q, rec.Code, rec.Body.String())
		}
	}
}

// TestHarmIdleTimeoutSet: the server closes idle keep-alive connections
// after 120 s and keeps its 5 s limit on reading a request's headers.
func TestHarmIdleTimeoutSet(t *testing.T) {
	ts := newTestServer(t)
	srv := ts.httpServer()
	if srv.IdleTimeout != 120*time.Second || srv.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("IdleTimeout %v, ReadHeaderTimeout %v; want 2m0s and 5s", srv.IdleTimeout, srv.ReadHeaderTimeout)
	}
	if srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Errorf("ReadTimeout %v, WriteTimeout %v; want none, the events stream is long-lived", srv.ReadTimeout, srv.WriteTimeout)
	}
}

// TestHarmWriteJSONEncodeError: a value that cannot be encoded answers 500
// with a fixed message, and nothing of the value is sent.
func TestHarmWriteJSONEncodeError(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]float64{"x": math.NaN()})
	if want := "internal error: cannot encode the response\n"; rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("writeJSON of NaN: status %d, body %q; want 500 and %q", rec.Code, rec.Body.String(), want)
	}
}

// maxWriteRecorder records the largest single Write.
type maxWriteRecorder struct {
	*httptest.ResponseRecorder
	maxWrite int
}

func (m *maxWriteRecorder) Write(p []byte) (int, error) {
	m.maxWrite = max(m.maxWrite, len(p))
	return m.ResponseRecorder.Write(p)
}

// TestHarmListStreams: the plan list is written one item at a time, with
// the same bytes as the whole list encoded at once.
func TestHarmListStreams(t *testing.T) {
	data, err := os.ReadFile(testcorpus.Path(t, "lab/capture/forced_qs.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 5132 {
		t.Fatalf("forced_qs.sqlplan is %d bytes, want 5,132", len(data))
	}
	ts := newTestServer(t)
	for range 2_000 {
		if _, err := ts.reg.AddUpload("forced_qs.sqlplan", data, nil); err != nil {
			t.Fatal(err)
		}
	}
	want, err := json.Marshal(items(ts.reg.List()))
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	req := httptest.NewRequest("GET", "/api/v1/plans", nil)
	req.Host = ts.host
	req.Header.Set("X-Spa-Token", ts.token)
	rec := &maxWriteRecorder{ResponseRecorder: httptest.NewRecorder()}
	ts.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatalf("GET /api/v1/plans: status %d, %d bytes; want 200 and the %d bytes of json.Marshal plus a newline", rec.Code, rec.Body.Len(), len(want))
	}
	t.Logf("list of %d bytes, largest write %d bytes", len(want), rec.maxWrite)
	if rec.maxWrite > 64<<10 {
		t.Errorf("largest write %d bytes, want at most 64 KiB", rec.maxWrite)
	}
}
