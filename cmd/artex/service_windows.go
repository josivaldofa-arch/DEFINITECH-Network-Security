//go:build windows

package main

import (
	"context"
	"log"
	"path/filepath"

	"github.com/Autumn-27/artex/config"
	"golang.org/x/sys/windows/svc"
)

const windowsServiceName = "DEFINITECHNetworkSecurity"

var windowsServiceRun = runWithContext

func runWindowsService() (bool, int) {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return false, 0
	}
	if err := svc.Run(windowsServiceName, &artexWindowsService{}); err != nil {
		log.Printf("[service] Windows Service Control Manager: %v", err)
		return true, 1
	}
	return true, 0
}

type artexWindowsService struct{}

func (*artexWindowsService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- windowsServiceRun(ctx, "127.0.0.1:8787", filepath.Join(config.BaseDir(), "data"), "127.0.0.1:8788")
	}()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				code := <-done
				return false, uint32(code)
			}
		case code := <-done:
			cancel()
			return false, uint32(code)
		}
	}
}
