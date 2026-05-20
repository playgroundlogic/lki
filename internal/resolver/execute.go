package resolver

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// DefaultTimeout is the maximum time a subprocess can run before being killed.
// Individual intents may declare tighter bounds via resource-bound parameters.
const DefaultTimeout = 5 * time.Minute

// Execute runs a ResolvedCommand and captures its output.
// Per Chapter 11.2.10:
//   - Working directory pinned to rc.WorkingDir
//   - Environment scrubbed to rc.Env (no parent env inheritance)
//   - stdout/stderr captured with MaxOutputBytes cap
//   - Wall-clock timeout applied; subprocess killed on expiry
//
// Returns an ExecutionResult. Non-zero exit code is a command failure,
// not a resolver error — the error field is nil in that case.
// An execution-level error (spawn failure, I/O error) is returned as
// ExecutionResult.Error with ExitCode = -1.
func Execute(ctx context.Context, rc *ResolvedCommand, timeout time.Duration) ExecutionResult {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	start := time.Now()

	// Create a timeout context
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(execCtx, rc.Args[0], rc.Args[1:]...)
	cmd.Dir = rc.WorkingDir
	cmd.Env = rc.Env

	// Capture stdout and stderr with size caps
	var stdoutBuf, stderrBuf cappedBuffer
	stdoutBuf.max = MaxOutputBytes
	stderrBuf.max = MaxOutputBytes
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	end := time.Now()

	result := ExecutionResult{
		Stdout:      stdoutBuf.bytes(),
		Stderr:      stderrBuf.bytes(),
		StartedAt:   start,
		CompletedAt: end,
		DurationMS:  end.Sub(start).Milliseconds(),
	}

	if err != nil {
		if execCtx.Err() == context.DeadlineExceeded {
			result.Timeout = true
			result.ExitCode = -1
			result.Error = fmt.Errorf("command timed out after %v", timeout)
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
			// ExitCode != 0 is a command failure, not a resolver error
		} else {
			// Spawn/IO error
			result.ExitCode = -1
			result.Error = fmt.Errorf("execute: %w", err)
		}
	}

	return result
}

// cappedBuffer wraps a bytes.Buffer with a maximum size cap.
// Writes beyond max are silently dropped (but the cap is noted).
type cappedBuffer struct {
	buf     bytes.Buffer
	max     int
	written int
	capped  bool
}

func (b *cappedBuffer) Write(p []byte) (n int, err error) {
	b.written += len(p)
	remaining := b.max - b.buf.Len()
	if remaining <= 0 {
		b.capped = true
		return len(p), nil // silently drop
	}
	if len(p) > remaining {
		b.capped = true
		n, err = b.buf.Write(p[:remaining])
		return len(p), err // report original length to satisfy io.Writer contract
	}
	return b.buf.Write(p)
}

func (b *cappedBuffer) bytes() []byte {
	return b.buf.Bytes()
}

// _ ensures cappedBuffer satisfies io.Writer at compile time.
var _ io.Writer = (*cappedBuffer)(nil)
