//go:build windows

package main

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
)

func TestWindowsServiceStopCancelsRuntime(t *testing.T) {
	original := windowsServiceRun
	windowsServiceRun = func(ctx context.Context, _, _, _ string) int {
		<-ctx.Done()
		return 0
	}
	defer func() { windowsServiceRun = original }()

	requests := make(chan svc.ChangeRequest, 1)
	statuses := make(chan svc.Status, 4)
	done := make(chan struct {
		stop bool
		code uint32
	}, 1)
	go func() {
		stop, code := (&artexWindowsService{}).Execute(nil, requests, statuses)
		done <- struct {
			stop bool
			code uint32
		}{stop: stop, code: code}
	}()

	select {
	case <-statuses: // StartPending
	case <-time.After(2 * time.Second):
		t.Fatal("service did not report StartPending")
	}
	select {
	case <-statuses: // Running
	case <-time.After(2 * time.Second):
		t.Fatal("service did not report Running")
	}

	requests <- svc.ChangeRequest{Cmd: svc.Stop}
	select {
	case <-statuses: // StopPending
	case <-time.After(2 * time.Second):
		t.Fatal("service did not report StopPending")
	}
	select {
	case result := <-done:
		if result.stop || result.code != 0 {
			t.Fatalf("Execute() = (%v, %d), want (false, 0)", result.stop, result.code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("service runtime did not stop after SCM Stop")
	}
}
