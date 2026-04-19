//go:build windows

// agent.go: Agent lifecycle — composes Config, Logger, and HTTPServer; owns
// heartbeat goroutine; exposes Start/Stop/RunConsole.
package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// Agent is the top-level lifecycle owner: Config + Logger + HTTPServer +
// heartbeat goroutine. Safe for concurrent Start/Stop via mu.
type Agent struct {
	cfg     Config
	logger  *Logger
	http    *HTTPServer
	wg      sync.WaitGroup
	mu      sync.Mutex
	started bool
}

// New constructs an Agent with the given config. Creates the file-backed
// Logger (A1: same logger in service and console modes) and the HTTPServer
// but does not start them.
func New(cfg Config) (*Agent, error) {
	logger, err := NewLogger(cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("agent: new logger: %w", err)
	}
	return &Agent{cfg: cfg, logger: logger, http: NewHTTPServer(logger)}, nil
}

// Start launches the HTTP server + heartbeat goroutine. Returns
// errors.New("agent already started") on re-entry (A2). Rule #8: no retry.
func (a *Agent) Start(ctx context.Context) error {
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		return errors.New("agent already started")
	}
	a.started = true
	a.mu.Unlock()

	a.logger.Info("service starting")
	if err := a.http.Start(ctx); err != nil {
		a.logger.Error(fmt.Sprintf("http start failed: %v", err))
		return err
	}

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.logger.Info("heartbeat") // L1: first beat at t=0.
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.logger.Info("heartbeat")
			}
		}
	}()
	return nil
}

// Stop shuts down the HTTP server, waits for the heartbeat to exit, and
// closes the logger (Rule #9). Proceeds past http.Stop errors.
func (a *Agent) Stop(ctx context.Context) error {
	a.logger.Info("service stopping")
	if err := a.http.Stop(ctx); err != nil {
		a.logger.Error(fmt.Sprintf("http stop error: %v", err))
	}
	a.wg.Wait()
	if err := a.logger.Close(); err != nil {
		return err
	}
	return nil
}

// RunConsole blocks the calling goroutine, translating SIGINT/SIGTERM into a
// graceful Stop. Intended for `agent.exe --console` dev mode.
func (a *Agent) RunConsole() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	if err := a.Start(ctx); err != nil {
		return err
	}
	<-sigCh
	cancel() // signal heartbeat to exit
	return a.Stop(context.Background())
}
