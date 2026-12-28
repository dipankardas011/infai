package evals

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	// evalReasonLimit caps how much of what the script printed reaches the model:
	// a failing build or test run can print megabytes, and this message lands in
	// the sidecar's own context.
	evalReasonLimit           = 2000
	defaultEvalTimeout        = 10 * time.Minute
	maxSameAcceptanceFailures = 3
)

type NonRecoverableEvalErr struct {
	failure error
}

func (e *NonRecoverableEvalErr) Error() string {
	return fmt.Sprintf("acceptance script failed %d times in a row with the same output, so the loop stopped before its turn budget ran out: %s", maxSameAcceptanceFailures, e.failure)
}

func (e *NonRecoverableEvalErr) Unwrap() error { return e.failure }

// NewEvalScriptHandler runs a sidecar's acceptance check and tracks repeated
// failures for that handler. Call the returned function serially.
func NewEvalScriptHandler(cwd string, evalScript string) func(context.Context) error {
	var lastFailure string
	var failureStreak int

	return func(ctx context.Context) error {
		timeoutCause := fmt.Errorf("evaluation timed out after %s", defaultEvalTimeout)
		ctx, cancel := context.WithTimeoutCause(ctx, defaultEvalTimeout, timeoutCause)
		defer cancel()

		cmd := exec.CommandContext(ctx, "/usr/bin/env", "bash", "-s")
		cmd.Dir = cwd

		cmd.Stdin = bytes.NewBufferString(evalScript)
		cmd.WaitDelay = 5 * time.Second

		var stdout, stderr bytes.Buffer
		cmd.Stderr = &stderr
		cmd.Stdout = &stdout

		runErr := cmd.Run()

		var failure error
		cause := context.Cause(ctx)

		switch {
		case cause != nil && cause != timeoutCause:
			return cause // Canceled attempts are not graded.
		case runErr == nil:
			lastFailure = ""
			failureStreak = 0
			return nil
		case cause == timeoutCause:
			failure = timeoutCause
		default:
			failure = fmt.Errorf("evaluation failed: %s", failureReason(runErr, stderr.String(), stdout.String()))
		}

		if message := failure.Error(); message != lastFailure {
			lastFailure = message
			failureStreak = 1
		} else {
			failureStreak++
		}

		if failureStreak >= maxSameAcceptanceFailures {
			return &NonRecoverableEvalErr{failure: failure}
		}
		return failure
	}
}

// failureReason reports diagnostics emitted by the caller-provided acceptance
// script. stderr comes first, then stdout. If neither stream has output, it
// explicitly says no failure details are available.
func failureReason(runErr error, stderr, stdout string) string {
	parts := make([]string, 0, 2)
	for _, stream := range []struct {
		label  string
		output string
	}{
		{label: "stderr", output: stderr},
		{label: "stdout", output: stdout},
	} {
		if trimmed := strings.TrimSpace(stream.output); trimmed != "" {
			parts = append(parts, fmt.Sprintf("%s:\n%s", stream.label, trimmed))
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%v; the acceptance script printed nothing, so no failure details are available", runErr)
	}
	return clipReason(strings.Join(parts, "\n"))
}

func clipReason(reason string) string {
	if len(reason) <= evalReasonLimit {
		return reason
	}
	return reason[:evalReasonLimit] + "\n… (output truncated)"
}
