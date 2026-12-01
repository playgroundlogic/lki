//go:build unix

package main

import (
	"syscall"
	"testing"
	"time"
)

// The signal wiring: SIGINT cancels the context instead of killing the
// process.
func TestInterruptContext_SIGINT(t *testing.T) {
	ctx := interruptContext()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGINT did not cancel the context")
	}
}
