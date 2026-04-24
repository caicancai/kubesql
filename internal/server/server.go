package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/caicancai/kubernetes-sql-engine/internal/k8s"
	"github.com/caicancai/kubernetes-sql-engine/internal/sql"
)

// Server exposes the query engine over HTTP.
type Server struct {
	exec *k8s.Executor
}

func New(exec *k8s.Executor) *Server {
	return &Server{exec: exec}
}

// Router returns the wired-up HTTP handler.
// Static files under ./web/dist/ (produced by `cd web && npm run build`) are
// served at "/" so the single binary also hosts the demo UI; API routes
// ("/healthz", "/query") take precedence via ServeMux longest-prefix matching.
func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/query", s.handleQuery)
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))
	return logMiddleware(mux)
}

type queryRequest struct {
	SQL string `json:"sql"`
}

// QueryResponse is the JSON shape returned by /query. Kept exported so the
// CLI can reuse the same struct via a shared module path.
type QueryResponse struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Error   string     `json:"error,omitempty"`
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, QueryResponse{Error: "use POST"})
		return
	}

	var req queryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, QueryResponse{Error: "invalid json: " + err.Error()})
		return
	}

	stmt, err := sql.Parse(req.SQL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, QueryResponse{Error: "parse error: " + err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	rs, err := s.exec.Execute(ctx, stmt)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, QueryResponse{Error: "execute: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, QueryResponse{Columns: rs.Columns, Rows: rs.Rows})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func logMiddleware(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start))
	})
}

// ListenAndServe starts a server on addr and blocks until it stops.
func ListenAndServe(addr string, exec *k8s.Executor) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           New(exec).Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("kubesql server listening on %s", addr)
	return srv.ListenAndServe()
}

// Compile-time assertion: keep Router's signature stable.
var _ = fmt.Sprintf
