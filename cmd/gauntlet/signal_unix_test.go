//go:build unix

package main

import (
	"syscall"
	"testing"
	"time"
)

func TestInterruptContext_SIGINT(t *testing.T) {
	ctx, interrupted := interruptContext("gauntlet-test")
	if interrupted() {
		t.Fatal("interrupted before any signal")
	}
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGINT did not cancel the context")
	}
	if !interrupted() {
		t.Error("interrupted() = false after SIGINT")
	}
}
