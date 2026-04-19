//go:build windows

// Package main is the 1stProtect agent entry point.
// Dispatches between Windows service mode (svc.Run) and console dev mode
// (--console flag or when not launched by SCM).
package main

import (
	"log"
	"os"

	"golang.org/x/sys/windows/svc"

	"github.com/Raz18/windows-application/internal/agent"
	"github.com/Raz18/windows-application/internal/service"
)

const serviceName = "1stProtectAgent"

func main() {
	cfg := agent.LoadConfig()

	a, err := agent.New(cfg)
	if err != nil {
		log.Fatalf("agent init failed: %v", err)
	}

	consoleFlag := false
	for _, arg := range os.Args[1:] {
		if arg == "--console" {
			consoleFlag = true
			break
		}
	}

	isService, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("svc.IsWindowsService failed: %v", err)
	}

	if isService && !consoleFlag {
		if err := svc.Run(serviceName, service.NewHandler(a)); err != nil {
			log.Fatalf("svc.Run failed: %v", err)
		}
		return
	}

	if err := a.RunConsole(); err != nil {
		log.Fatalf("agent.RunConsole failed: %v", err)
	}
}
