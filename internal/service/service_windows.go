//go:build windows

// Package service — Windows SCM glue for the 1stProtect agent.
// service_windows.go: implements svc.Handler to drive Agent lifecycle.
package service

import (
	"context"

	"golang.org/x/sys/windows/svc"

	"github.com/Raz18/windows-application/internal/agent"
)

type handler struct {
	agent *agent.Agent
}

// NewHandler wraps an Agent in an svc.Handler suitable for svc.Run.
func NewHandler(a *agent.Agent) svc.Handler {
	return &handler{agent: a}
}

// Execute drives the agent lifecycle in response to SCM commands.
// Signals Running after Start succeeds; handles Interrogate/Stop/Shutdown.
// NO retry logic — if Start fails, signal Stopped and return a non-zero exit.
func (h *handler) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (ssec bool, errno uint32) {
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := h.agent.Start(ctx); err != nil {
		changes <- svc.Status{State: svc.Stopped}
		return false, 1
	}

	const accepts = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.Running, Accepts: accepts}

loop:
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			break loop
		default:
			// ignore unknown commands
		}
	}

	changes <- svc.Status{State: svc.StopPending}
	cancel()
	_ = h.agent.Stop(context.Background())
	changes <- svc.Status{State: svc.Stopped}
	return false, 0
}
