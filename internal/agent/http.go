//go:build windows

// http.go: HTTP server on 127.0.0.1:0 serving /health, publishing the
// kernel-assigned port to %ProgramData%\1stProtect\port.txt.
//
// Single Responsibility (DESIGN_SPEC §7.4 item 3, §11 Phase 2 item 5):
// bind loopback, publish port, serve /health. No retry/restart (Rule #8 —
// SCM handles recovery via MSI). No auth, no additional endpoints (Rule §9).
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// HTTPServer owns the loopback HTTP listener and the port.txt handshake file.
type HTTPServer struct {
	logger   *Logger
	srv      *http.Server
	listener net.Listener
	port     int
	wg       sync.WaitGroup
}

// NewHTTPServer constructs an HTTPServer. The logger must be non-nil.
func NewHTTPServer(logger *Logger) *HTTPServer {
	return &HTTPServer{logger: logger}
}

// Start binds 127.0.0.1:0, reads the kernel-assigned port, writes it to
// port.txt SYNCHRONOUSLY on the caller's goroutine (pre-flight H1), then
// dispatches the serving goroutine. Returns nil only when port.txt is safely
// on disk. Per Rule #8 there is no retry — listener errors propagate.
func (h *HTTPServer) Start(ctx context.Context) error {
	// Rule #5: bind literal loopback, kernel-assigned port.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("http: listen 127.0.0.1:0: %w", err)
	}
	h.listener = listener
	h.port = listener.Addr().(*net.TCPAddr).Port

	programData := os.Getenv("ProgramData")
	if programData == "" {
		programData = "C:\\ProgramData"
	}
	portDir := filepath.Join(programData, "1stProtect")
	if err := os.MkdirAll(portDir, 0755); err != nil {
		return fmt.Errorf("http: create port dir %q: %w", portDir, err)
	}

	// Rule #6: single integer, no trailing whitespace, no newline.
	portPath := filepath.Join(portDir, "port.txt")
	if err := os.WriteFile(portPath, []byte(strconv.Itoa(h.port)), 0644); err != nil {
		return fmt.Errorf("http: write port.txt %q: %w", portPath, err)
	}
	// H1: verify port.txt is on disk before returning.
	if _, err := os.Stat(portPath); err != nil {
		return fmt.Errorf("port.txt not on disk: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.handleHealth)
	h.srv = &http.Server{Handler: mux}

	h.logger.Info(fmt.Sprintf("http listening on 127.0.0.1:%d", h.port))

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		if err := h.srv.Serve(h.listener); err != nil && err != http.ErrServerClosed {
			h.logger.Error(fmt.Sprintf("http serve error: %v", err))
		}
	}()
	return nil
}

// Stop shuts down the HTTP server with a fresh 2-second deadline derived from
// context.Background() (pre-flight H2 — the argument ctx may already be
// cancelled and MUST NOT be reused here).
func (h *HTTPServer) Stop(ctx context.Context) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	shutdownErr := h.srv.Shutdown(shutdownCtx)
	h.wg.Wait()
	if shutdownErr != nil {
		h.logger.Error(fmt.Sprintf("http shutdown error: %v", shutdownErr))
		return fmt.Errorf("http: shutdown: %w", shutdownErr)
	}
	return nil
}

// handleHealth serves GET /health with {"status":"Running"} (DESIGN_SPEC §4).
// No auth. Non-GET methods get 405. Method is on HTTPServer so it can log
// per-request at DEBUG level — necessary for T3 to observe LOG_LEVEL=DEBUG
// behavior (the rest of the agent's hot path is INFO/ERROR only).
func (h *HTTPServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h.logger.Debug(fmt.Sprintf("GET /health from %s", r.RemoteAddr))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "Running"})
}
