package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/layout"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/probe"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/analysis"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// CSP is the Content Security Policy of every response (spec 11.4).
const CSP = "default-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// tokenHeader carries the token on API requests; the events stream and the
// query text window take it in the URL parameter t instead (spec 11.3).
const tokenHeader = "X-Spa-Token"

// distFiles is the served build. A variable so tests can add an asset.
var distFiles fs.FS = mustSub(distFS, "dist")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// Server serves the page and the JSON API on 127.0.0.1 (spec 11.3).
type Server struct {
	reg      *Registry
	settings *Settings
	token    string
	listener net.Listener
	port     int // 0 until Listen: every Host is then refused
}

// New returns a server for reg and st with a random token.
func New(reg *Registry, st *Settings) (*Server, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("server: token: %w", err)
	}
	for _, name := range []string{"index.html", "text.html"} {
		if _, err := fs.Stat(distFiles, name); err != nil {
			return nil, fmt.Errorf("server: embedded build: %w", err)
		}
	}
	return &Server{reg: reg, settings: st, token: hex.EncodeToString(raw[:])}, nil
}

// Listen binds 127.0.0.1:port, 0 for any free port, and returns the URL to
// open, token included. There is no option to bind another address.
func (s *Server) Listen(port int) (string, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return "", fmt.Errorf("server: listen: %w", err)
	}
	s.listener = ln
	s.port = ln.Addr().(*net.TCPAddr).Port
	return fmt.Sprintf("http://127.0.0.1:%d/?t=%s", s.port, s.token), nil
}

// Close releases the socket of a server that is not serving.
func (s *Server) Close() error {
	if s.listener == nil {
		return nil
	}
	return s.listener.Close()
}

// shutdownGrace is how long Serve waits for connections to drain.
var shutdownGrace = 2 * time.Second

// Serve serves on the socket of Listen until ctx ends, then shuts down.
// Every request context derives from ctx, so an open events stream ends at
// once instead of holding the shutdown for the grace period.
func (s *Server) Serve(ctx context.Context) error {
	if s.listener == nil {
		return errors.New("server: Serve before Listen")
	}
	// ctx ends the server; so does srv.Serve failing on its own (a closed
	// listener, an Accept error), which cancels ctx here so that the
	// shutdown goroutine ends and Serve returns the error.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv := s.httpServer()
	srv.BaseContext = func(net.Listener) context.Context { return ctx }
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			srv.Close()
		}
	}()
	err := srv.Serve(s.listener)
	cancel()
	<-done
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ReadHeaderTimeout bounds the reading of a request's headers, so that a
// client sending them slowly cannot hold a connection open.
const ReadHeaderTimeout = 5 * time.Second

// IdleTimeout closes a keep-alive connection that sends no request for
// that long, so that idle connections do not pile up. There is no
// ReadTimeout or WriteTimeout: the events stream is long-lived, and a
// statement response of 180 MB may take long to write.
const IdleTimeout = 120 * time.Second

// httpServer returns the http.Server of Serve, without its BaseContext.
func (s *Server) httpServer() *http.Server {
	return &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: ReadHeaderTimeout,
		IdleTimeout:       IdleTimeout,
	}
}

// Handler returns the routes behind the security layers: headers first, so
// that refusals carry them too, then the Host check, then the token.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// Every /api/ path but the events stream goes through the token check,
	// unknown ones included; the API mux answers 404 and 405 behind it.
	apiMux := http.NewServeMux()
	mux.Handle("/api/", s.requireHeaderToken(apiMux))
	api := apiMux.HandleFunc
	api("GET /api/v1/plans", s.listPlans)
	api("POST /api/v1/plans", s.upload)
	api("GET /api/v1/plans/{id}", s.getPlan)
	api("DELETE /api/v1/plans/{id}", s.deletePlan)
	api("POST /api/v1/plans/{id}/reload", s.reloadPlan)
	api("GET /api/v1/plans/{id}/statements/{n}", s.getStatement)
	api("GET /api/v1/plans/{id}/raw", s.getRaw)
	api("GET /api/v1/plans/{id}/text", s.getText)
	api("GET /api/v1/settings", s.getSettings)
	api("PUT /api/v1/settings", s.putSettings)
	mux.Handle("GET /api/v1/events", s.requireURLToken(http.HandlerFunc(s.events)))
	mux.Handle("GET /text", s.requireURLToken(http.HandlerFunc(s.textPage)))
	mux.HandleFunc("/", s.asset)
	return securityHeaders(s.hostCheck(mux))
}

// securityHeaders sets the headers every response carries (spec 11.3).
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", CSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// hostCheck refuses a Host other than 127.0.0.1:<port> or
// localhost:<port>, against DNS rebinding: a page whose name now resolves
// to 127.0.0.1 still sends its own name. A missing Host and another port
// are refused too.
func (s *Server) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) hostAllowed(host string) bool {
	if s.port == 0 {
		return false
	}
	h, p, err := net.SplitHostPort(host)
	if err != nil || p != strconv.Itoa(s.port) {
		return false
	}
	return h == "127.0.0.1" || strings.EqualFold(h, "localhost")
}

func (s *Server) tokenOK(got string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

// requireHeaderToken guards an API route: the token in X-Spa-Token only.
func (s *Server) requireHeaderToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.tokenOK(r.Header.Get(tokenHeader)) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireURLToken guards the events stream and the text window, which a
// browser opens from a URL: the token in the parameter t only.
func (s *Server) requireURLToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.tokenOK(r.URL.Query().Get("t")) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// asset serves the page and the built files without token: they hold no
// plan data. Read from the embedded build directly rather than through
// http.FileServer, whose error responses drop Cache-Control.
func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	switch name {
	case "":
		name = "index.html"
	case "index.html", "text.html":
		// Reachable only through / and /text, so that the token /text
		// asks for is not bypassed by the file's own path.
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, name)
}

// textPage serves the query text window (spec 9.8).
func (s *Server) textPage(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, "text.html")
}

func (s *Server) serveFile(w http.ResponseWriter, name string) {
	if !fs.ValidPath(name) {
		http.NotFound(w, nil)
		return
	}
	st, err := fs.Stat(distFiles, name)
	if err != nil || st.IsDir() {
		http.NotFound(w, nil)
		return
	}
	data, err := fs.ReadFile(distFiles, name)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Write(data)
}

// encodeErrorMessage is the body of the 500 answered when a response
// cannot be encoded; the error itself goes to stderr only.
const encodeErrorMessage = "internal error: cannot encode the response"

// headerWriter sends the status header on its first Write, so that a
// response which fails to encode before anything is written can still
// answer an error.
type headerWriter struct {
	w      http.ResponseWriter
	status int
	sent   bool
}

func (h *headerWriter) Write(p []byte) (int, error) {
	if !h.sent {
		h.sent = true
		h.w.Header().Set("Content-Type", "application/json; charset=utf-8")
		h.w.WriteHeader(h.status)
	}
	return h.w.Write(p)
}

// writeJSON sends v as JSON followed by a newline. The Encoder writes
// only once the whole value is encoded, so a failure has written nothing
// and answers 500; json.Marshal would hold one more copy of a statement
// response that can reach 180 MB.
func writeJSON(w http.ResponseWriter, status int, v any) {
	hw := &headerWriter{w: w, status: status}
	if err := json.NewEncoder(hw).Encode(v); err != nil && !hw.sent {
		log.Printf("server: encoding a response: %v", err)
		http.Error(w, encodeErrorMessage, http.StatusInternalServerError)
	}
}

// PlanItem is one entry of the plan list: the Entry without its plan and
// its bytes, so the list stays small.
type PlanItem struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Folder    string      `json:"folder"`
	Path      string      `json:"path"`
	Size      int64       `json:"size"`
	Engine    plan.Engine `json:"engine"`
	Err       string      `json:"err"`
	Changed   bool        `json:"changed"`
	Missing   bool        `json:"missing"`
	NotLoaded bool        `json:"notLoaded"`

	// What the list shows of a loaded plan (spec 9.2): the plan type of its
	// statements, or "mixed" when they differ; the statement count; the sum
	// of the elapsed times of the statements that have one, null only when
	// none has (an estimated plan). SET and DECLARE statements of an actual
	// plan have no QueryTimeStats and must not hide the batch total.
	PlanType       string   `json:"planType"`
	StatementCount int      `json:"statementCount"`
	ElapsedMs      *float64 `json:"elapsedMs"`
}

// planTypeMixed is the plan type of a plan whose statements differ.
const planTypeMixed = "mixed"

func itemOf(e *Entry) PlanItem {
	it := PlanItem{ID: e.ID, Name: e.Name, Folder: e.Folder, Path: e.Path, Size: e.Size,
		Engine: e.Engine, Err: e.Err, Changed: e.Changed, Missing: e.Missing, NotLoaded: e.NotLoaded}
	if e.Plan == nil || len(e.Plan.Statements) == 0 {
		return it
	}
	sts := e.Plan.Statements
	it.StatementCount = len(sts)
	it.PlanType = string(sts[0].Type)
	var total float64
	measured := false
	for _, st := range sts {
		if string(st.Type) != it.PlanType {
			it.PlanType = planTypeMixed
		}
		if st.ElapsedMs != nil {
			total += *st.ElapsedMs
			measured = true
		}
	}
	if measured {
		it.ElapsedMs = &total
	}
	return it
}

func items(es []*Entry) []PlanItem {
	out := make([]PlanItem, len(es))
	for i, e := range es {
		out[i] = itemOf(e)
	}
	return out
}

// listPlans writes the plan list one item at a time, so that its peak is
// one item and not the whole list: at the MaxEntries cap with folder paths
// near 3,900 bytes, the whole list encodes to about 80 MB. The bytes are
// those of the whole list encoded at once. The 200 is sent with "[", so an
// item that fails to encode ends the response early and is logged.
func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	hw := &headerWriter{w: w, status: http.StatusOK}
	var buf bytes.Buffer
	if _, err := io.WriteString(hw, "["); err != nil {
		return
	}
	for i, e := range s.reg.List() {
		if i > 0 {
			if _, err := io.WriteString(hw, ","); err != nil {
				return
			}
		}
		if err := textout.EncodeTo(hw, &buf, itemOf(e)); err != nil {
			log.Printf("server: encoding the plan list: %v", err)
			return
		}
	}
	io.WriteString(hw, "]\n")
}

// loadedPlan returns the entry of the request's {id} and its plan, or
// answers 404 (unknown) or 409 (not loaded, or failed to parse).
func (s *Server) loadedPlan(w http.ResponseWriter, r *http.Request) (*Entry, bool) {
	e, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		http.Error(w, "no such plan", http.StatusNotFound)
		return nil, false
	}
	if e.Plan == nil {
		msg := e.Err
		if msg == "" {
			msg = "plan not loaded"
		}
		http.Error(w, msg, http.StatusConflict)
		return nil, false
	}
	return e, true
}

// StatementSummary is one statement of the statements tree, with what the
// batch Overview adds up (spec 9.6).
type StatementSummary struct {
	Index          int           `json:"index"`
	ParentIndex    int           `json:"parentIndex"`
	Kind           string        `json:"kind"`
	FirstLine      string        `json:"firstLine"`
	Type           plan.PlanType `json:"type"`
	ElapsedMs      *float64      `json:"elapsedMs"`
	CPUMs          *float64      `json:"cpuMs"`
	EstimatedCost  float64       `json:"estimatedCost"`
	EstRows        *float64      `json:"estRows"`
	ActualRows     *float64      `json:"actualRows"`
	OperationCount int           `json:"operationCount"`
	WarningCount   int           `json:"warningCount"`
	// SpillCount is the number of operators with a spill warning, each
	// counted once whatever the number of its spill warnings.
	SpillCount int `json:"spillCount"`
	// EstimatedCostShare is the statement's estimated cost over the sum of
	// the estimated costs of the plan's statements; null when that sum is 0.
	EstimatedCostShare *float64 `json:"estimatedCostShare"`
	// ElapsedShare is the statement's elapsed time over the batch elapsed
	// (PlanSummary.ElapsedMs); null when either is missing or the total is 0.
	ElapsedShare *float64       `json:"elapsedShare"`
	Waits        []plan.Wait    `json:"waits"`
	Warnings     []plan.Warning `json:"warnings"`
	// TextStart and TextEnd locate the statement's text in the batch text
	// of GET /api/v1/plans/{id}/text, in UTF-16 code units; -1 when it is
	// not part of it (batchText). PlanText is then the statement's own text,
	// so that the text window can still show it; empty otherwise.
	TextStart     int    `json:"textStart"`
	TextEnd       int    `json:"textEnd"`
	PlanText      string `json:"planText"`
	TextTruncated bool   `json:"textTruncated"`
	TextSource    string `json:"textSource"`
	// The attributes that identify the text elsewhere (spec 9.8), each
	// empty when the plan does not have it.
	QueryHash                 string `json:"queryHash"`
	StatementSqlHandle        string `json:"statementSqlHandle"`
	ParentObjectID            string `json:"parentObjectId"`
	DatabaseContextSettingsID string `json:"databaseContextSettingsId"`
}

// PlanSummary is the plan header and its statements, with the batch
// totals the Overview shows when the root of the statements tree is
// selected (spec 9.6).
type PlanSummary struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Engine plan.Engine `json:"engine"`
	// TextSource says where the batch text comes from: "companion" (the
	// .sql file next to the plan) or "plan".
	TextSource string             `json:"textSource"`
	Statements []StatementSummary `json:"statements"`
	// ElapsedMs and CPUMs sum the statements that have a measured time,
	// null when none has (the plan list's rule).
	ElapsedMs *float64 `json:"elapsedMs"`
	CPUMs     *float64 `json:"cpuMs"`
	// Waits adds up the waits of every statement by wait type, longest
	// first; WaitTotalMs is their sum (null without waits) and WaitRatio
	// that sum over ElapsedMs, a ratio and never a share (spec 8.1.5).
	Waits       []plan.Wait `json:"waits"`
	WaitTotalMs *float64    `json:"waitTotalMs"`
	WaitRatio   *float64    `json:"waitRatio"`
}

// batchTotals fills the batch totals of ps and each statement's
// ElapsedShare from its statements.
func batchTotals(ps *PlanSummary) {
	sum := func(get func(s *StatementSummary) *float64) *float64 {
		var total float64
		measured := false
		for i := range ps.Statements {
			if v := get(&ps.Statements[i]); v != nil {
				total += *v
				measured = true
			}
		}
		if !measured {
			return nil
		}
		return &total
	}
	ps.ElapsedMs = sum(func(s *StatementSummary) *float64 { return s.ElapsedMs })
	ps.CPUMs = sum(func(s *StatementSummary) *float64 { return s.CPUMs })
	ps.Waits = []plan.Wait{}
	at := map[string]int{}
	var waited float64
	for _, s := range ps.Statements {
		for _, w := range s.Waits {
			waited += w.TimeMs
			i, ok := at[w.Type]
			if !ok {
				at[w.Type] = len(ps.Waits)
				ps.Waits = append(ps.Waits, plan.Wait{Type: w.Type})
				i = len(ps.Waits) - 1
			}
			ps.Waits[i].TimeMs += w.TimeMs
			ps.Waits[i].Count += w.Count
		}
	}
	slices.SortStableFunc(ps.Waits, func(a, b plan.Wait) int { return cmp.Compare(b.TimeMs, a.TimeMs) })
	if len(ps.Waits) > 0 {
		ps.WaitTotalMs = &waited
		if ps.ElapsedMs != nil && *ps.ElapsedMs > 0 {
			r := waited / *ps.ElapsedMs
			ps.WaitRatio = &r
		}
	}
	for i := range ps.Statements {
		s := &ps.Statements[i]
		if s.ElapsedMs != nil && ps.ElapsedMs != nil && *ps.ElapsedMs > 0 {
			v := *s.ElapsedMs / *ps.ElapsedMs
			s.ElapsedShare = &v
		}
	}
}

// firstLine returns the first line of text that is not blank, trimmed.
func firstLine(text string) string {
	for l := range strings.SplitSeq(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

func summarize(st *plan.Statement) StatementSummary {
	sum := StatementSummary{
		Index: st.Index, ParentIndex: st.ParentIndex, Kind: st.Kind,
		FirstLine: firstLine(st.Text), Type: st.Type,
		ElapsedMs: st.ElapsedMs, CPUMs: st.CPUMs, EstimatedCost: st.EstimatedCost,
		OperationCount: len(st.Nodes), Waits: st.Waits,
		TextTruncated: st.TextTruncated, TextSource: st.TextSource,
		QueryHash: st.QueryHash, StatementSqlHandle: st.StatementSqlHandle,
		ParentObjectID: st.ParentObjectID, DatabaseContextSettingsID: st.DatabaseContextSettingsID,
	}
	if sum.Waits == nil {
		sum.Waits = []plan.Wait{}
	}
	if root := st.Root(); root != nil {
		if !root.EstRowsUnknown {
			est := root.EstRows
			sum.EstRows = &est
		}
		// The same value as the Overview's rows returned: the root's, or
		// the first operator's with counters down the first-child line.
		sum.ActualRows = st.RowsReturned
	}
	// The statement's own warnings, then every operator's.
	sum.Warnings = append([]plan.Warning{}, st.Warnings...)
	for _, n := range st.Nodes {
		sum.Warnings = append(sum.Warnings, n.Warnings...)
	}
	sum.WarningCount = len(sum.Warnings)
	spilling := map[int]bool{}
	for _, w := range sum.Warnings {
		if analysis.IsSpill(w.Kind) {
			spilling[w.NodeID] = true
		}
	}
	sum.SpillCount = len(spilling)
	return sum
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) {
	e, ok := s.loadedPlan(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, planSummary(e))
}

// planSummary is the answer of getPlan for the loaded entry e.
func planSummary(e *Entry) PlanSummary {
	ps := PlanSummary{ID: e.ID, Name: e.Name, Engine: e.Engine, Statements: make([]StatementSummary, len(e.Plan.Statements))}
	ps.TextSource = "plan"
	if e.Plan.CompanionText != "" {
		ps.TextSource = "companion"
	}
	shares := costShares(e.Plan.Statements)
	_, spans := batchText(e.Plan)
	for i, st := range e.Plan.Statements {
		ps.Statements[i] = summarize(st)
		ps.Statements[i].EstimatedCostShare = shares[i]
		ps.Statements[i].TextStart, ps.Statements[i].TextEnd = spans[i][0], spans[i][1]
		if spans[i][0] < 0 {
			ps.Statements[i].PlanText = st.Text
		}
	}
	batchTotals(&ps)
	return ps
}

// StatementResponse is one statement with its diagram layout.
type StatementResponse struct {
	Statement   *plan.Statement `json:"statement"`
	Layout      layout.Result   `json:"layout"`
	Orientation string          `json:"orientation"`
	// SpillNodeIDs lists, in increasing order, the operators with a spill
	// warning (analysis.IsSpill): the diagram's spill badge.
	SpillNodeIDs []int `json:"spillNodeIds"`
	// UnderestimatedNodeIDs and OverestimatedNodeIDs list, in increasing
	// order, the operators whose actual rows per execution are off the
	// estimate by analysis.EstimateErrorFactor or more (the bound included),
	// one way or the other: the diagram colors their output edge.
	UnderestimatedNodeIDs []int `json:"underestimatedNodeIds"`
	OverestimatedNodeIDs  []int `json:"overestimatedNodeIds"`
}

// estimateErrors returns the operators of st whose estimate error factor
// reaches analysis.EstimateErrorFactor, under and over, in increasing order.
func estimateErrors(st *plan.Statement) (under, over []int) {
	under, over = []int{}, []int{}
	for _, n := range st.Nodes {
		if n.ErrorFactor == nil {
			continue
		}
		switch f := *n.ErrorFactor; {
		case f >= analysis.EstimateErrorFactor:
			under = append(under, n.ID)
		case f <= 1.0/analysis.EstimateErrorFactor:
			over = append(over, n.ID)
		}
	}
	slices.Sort(under)
	slices.Sort(over)
	return under, over
}

// spillNodes returns the ids of the operators of st with a spill warning,
// each once, in increasing order.
func spillNodes(st *plan.Statement) []int {
	ids := []int{}
	for _, n := range st.Nodes {
		for _, w := range n.Warnings {
			if analysis.IsSpill(w.Kind) {
				ids = append(ids, n.ID)
				break
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// getStatement answers statement n, its position in the plan's statements
// (the statement's Index), laid out for ?orient=rtl (default) or ttb.
func (s *Server) getStatement(w http.ResponseWriter, r *http.Request) {
	o := layout.RTL
	switch v := r.URL.Query().Get("orient"); v {
	case "", "rtl":
	case "ttb":
		o = layout.TTB
	default:
		http.Error(w, "orient: want rtl or ttb", http.StatusBadRequest)
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		http.Error(w, "statement number: want 0 or more", http.StatusBadRequest)
		return
	}
	e, ok := s.loadedPlan(w, r)
	if !ok {
		return
	}
	if n >= len(e.Plan.Statements) {
		http.Error(w, "no such statement", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, statementResponse(e.Plan.Statements[n], o))
}

// statementResponse is the answer of getStatement for st laid out in o.
func statementResponse(st *plan.Statement, o layout.Orientation) StatementResponse {
	under, over := estimateErrors(st)
	return StatementResponse{
		Statement:             st,
		Layout:                layout.Compute(st, o),
		Orientation:           string(o),
		SpillNodeIDs:          spillNodes(st),
		UnderestimatedNodeIDs: under,
		OverestimatedNodeIDs:  over,
	}
}

// getRaw sends the original file as a download, never rendered. With
// ?as=text it sends the plan as UTF-8 text for the XML tab instead: the
// encoding is detected as the parser detects it (sqlserver.Decode), so that
// a UTF-16 file reads the same in the tab as in the model.
func (s *Server) getRaw(w http.ResponseWriter, r *http.Request) {
	e, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		http.Error(w, "no such plan", http.StatusNotFound)
		return
	}
	// Without a plan (not loaded, or failed: a folder entry then holds no
	// bytes, an upload keeps them for its reload) nothing is served.
	if e.Plan == nil {
		http.Error(w, "plan not loaded", http.StatusConflict)
		return
	}
	switch r.URL.Query().Get("as") {
	case "":
	case "text":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(rawText(e.Engine, e.Raw))
		return
	default:
		http.Error(w, "as: want text or nothing", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", attachment(e.Name))
	w.Write(e.Raw)
}

// init gives the child process of probe.Check the passes the server runs
// per request on a loaded plan.
//
// Rule for later changes: any per-request pass over a whole plan or a
// whole statement is called from extraPasses, so that the child runs it
// under its time and memory limits before the server ever does.
func init() {
	probe.Extra = extraPasses
}

// extraPasses runs, on the plan p loaded from raw, what the routes compute
// and encode for it: the plan summary (batchText included), every
// statement in both orientations (layout included), the plan list item,
// and the text of the XML tab. The encodings go to io.Discard through an
// Encoder, as writeJSON and listPlans do.
func extraPasses(p *plan.Plan, raw []byte) {
	e := &Entry{ID: "x", Name: "x", Size: int64(len(raw)), Engine: p.Engine, Plan: p, Raw: raw}
	encode := func(v any) {
		if err := json.NewEncoder(io.Discard).Encode(v); err != nil {
			log.Printf("server: encoding in the probe: %v", err)
		}
	}
	encode(planSummary(e))
	for _, st := range p.Statements {
		for _, o := range []layout.Orientation{layout.RTL, layout.TTB} {
			encode(statementResponse(st, o))
		}
	}
	encode(itemOf(e))
	rawText(e.Engine, raw)
}

// rawText is the plan's bytes as UTF-8 text for the XML tab: decoded as
// the parser decodes them for SQL Server (sqlserver.Decode), invalid UTF-8
// replaced otherwise. Only one of the two runs, so the SQL Server branch
// makes no second plan-sized copy.
func rawText(engine plan.Engine, raw []byte) []byte {
	if engine == plan.EngineSQLServer {
		text, _ := sqlserver.Decode(raw)
		return text
	}
	return bytes.ToValidUTF8(raw, []byte(string(utf8.RuneError)))
}

// attachment returns a Content-Disposition for a download named name.
func attachment(name string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}

// getText answers the batch text for the Text tab and the .sql download:
// the companion file when there is one, else the statement texts in order,
// separated by a blank line.
func (s *Server) getText(w http.ResponseWriter, r *http.Request) {
	e, ok := s.loadedPlan(w, r)
	if !ok {
		return
	}
	text, _ := batchText(e.Plan)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, text)
}

func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	if !s.reg.Remove(r.PathValue("id")) {
		http.Error(w, "no such plan", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reloadPlan reloads an entry (spec 9.2: a changed entry is reloaded on
// click) and answers its new list item.
func (s *Server) reloadPlan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.reg.Get(id); !ok {
		http.Error(w, "no such plan", http.StatusNotFound)
		return
	}
	if err := s.reg.Reload(id); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	e, ok := s.reg.Get(id)
	if !ok {
		http.Error(w, "no such plan", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, itemOf(e))
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settings.Get())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxSettingsBytes+1))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			http.Error(w, "settings too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.settings.Put(data); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uploadName returns the part of a client file name after the last / or
// \, whatever the platform: filepath.Base keeps "C:\x\y.sqlplan" whole on
// Linux and makes "." of "".
func uploadName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return strings.TrimSpace(name)
}

// uploadFile is one plan of an upload and its companion text.
type uploadFile struct {
	name      string
	data      []byte
	companion []byte
}

// upload adds the files of a multipart/form-data body, one part per file
// under the name "file" (spec 11.3). A .sql part is the companion of the
// plan part of the same base name. Each part is read through a limit of
// 64 MiB, 16 MiB for a .sql part (413 beyond, without reading the rest);
// the request is refused as
// a whole when its files would take the plans held past MaxHeldBytes.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxHeldBytes+sqlserver.MaxPlanBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "want multipart/form-data: "+err.Error(), http.StatusBadRequest)
		return
	}
	var plans []*uploadFile
	companions := map[string][]byte{} // lower-case base name to text
	var compNames []string
	var total int64
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			uploadReadError(w, err)
			return
		}
		if part.FormName() != "file" {
			http.Error(w, "unexpected form field "+strconv.Quote(part.FormName()), http.StatusBadRequest)
			return
		}
		name := uploadName(part.FileName())
		if name == "" {
			http.Error(w, "a file part has no name", http.StatusBadRequest)
			return
		}
		// A companion is read through its own 16 MiB limit, a plan
		// through 64 MiB. Part.Close would drain the rest of an oversized
		// part: never called, so the reading stops at the limit.
		ext := path.Ext(name)
		companion := strings.EqualFold(ext, ".sql")
		limit := int64(sqlserver.MaxPlanBytes)
		if companion {
			limit = sqlserver.MaxCompanionBytes
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			uploadReadError(w, err)
			return
		}
		if int64(len(data)) > limit {
			msg := name + ": file over the 64 MiB limit, refused"
			if companion {
				msg = name + ": " + sqlserver.ErrCompanionLimit.Error()
			}
			http.Error(w, msg, http.StatusRequestEntityTooLarge)
			return
		}
		total += int64(len(data))
		if companion {
			key := strings.ToLower(strings.TrimSuffix(name, ext))
			if _, dup := companions[key]; dup {
				http.Error(w, name+": two companion files with the same name", http.StatusBadRequest)
				return
			}
			companions[key] = data
			compNames = append(compNames, name)
		} else {
			plans = append(plans, &uploadFile{name: name, data: data})
		}
	}
	if len(plans) == 0 {
		http.Error(w, "no plan file in the upload", http.StatusBadRequest)
		return
	}
	used := map[string]bool{}
	for _, p := range plans {
		key := strings.ToLower(strings.TrimSuffix(p.name, path.Ext(p.name)))
		if c, ok := companions[key]; ok {
			p.companion = c
			used[key] = true
		}
	}
	for _, n := range compNames {
		if key := strings.ToLower(strings.TrimSuffix(n, path.Ext(n))); !used[key] {
			http.Error(w, n+": no plan file of the same name in the upload", http.StatusBadRequest)
			return
		}
	}

	// The whole request against the cap, before adding any of it.
	s.reg.mu.Lock()
	// Bytes only: no weight is known before the parts are parsed;
	// AddUpload checks the weight of each part.
	err = s.reg.fitsLocked(total, 0, "")
	s.reg.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	var added []*Entry
	for _, p := range plans {
		e, err := s.reg.AddUpload(p.name, p.data, p.companion)
		if err != nil {
			// Another upload took the room meanwhile: undo this request.
			for _, a := range added {
				s.reg.Remove(a.ID)
			}
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		added = append(added, e)
	}
	writeJSON(w, http.StatusOK, items(added))
}

// uploadReadError answers a failure to read the body: 413 when the body
// limit was hit, 400 otherwise.
func uploadReadError(w http.ResponseWriter, err error) {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		http.Error(w, "upload too large", http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, "upload: "+err.Error(), http.StatusBadRequest)
}

// events streams a server-sent event "plans" after every change to the
// plan list, for the page to fetch the list again. The registry's cancel
// does not close the channel, so the loop ends on the request context.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, cancel := s.reg.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	io.WriteString(w, ": open\n\n")
	fl.Flush()
	keepAlive := time.NewTicker(30 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if _, err := io.WriteString(w, "event: plans\ndata: {}\n\n"); err != nil {
				return
			}
			fl.Flush()
		case <-keepAlive.C:
			if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// costShares returns each statement's estimated cost over the batch total,
// nil for every statement when the total is not positive.
func costShares(sts []*plan.Statement) []*float64 {
	out := make([]*float64, len(sts))
	var total float64
	for _, st := range sts {
		total += st.EstimatedCost
	}
	if !(total > 0) {
		return out
	}
	for i, st := range sts {
		v := st.EstimatedCost / total
		out[i] = &v
	}
	return out
}
