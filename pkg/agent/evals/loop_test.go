package evals

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEvalAllowsTenMinutesForProjectBuilds(t *testing.T) {
	if defaultEvalTimeout != 10*time.Minute {
		t.Fatalf("default eval timeout = %s, want 10m", defaultEvalTimeout)
	}
}

func TestEvalFailureLabelsStderrAndStdout(t *testing.T) {
	err := NewEvalScriptHandler(t.TempDir(), "echo build-error >&2; echo test-summary; exit 1")(context.Background())
	if err == nil {
		t.Fatal("evaluation unexpectedly passed")
	}

	message := err.Error()
	stderr := strings.Index(message, "stderr:\nbuild-error")
	stdout := strings.Index(message, "stdout:\ntest-summary")
	if stderr == -1 || stdout == -1 {
		t.Fatalf("evaluation error did not label both streams: %q", message)
	}
	if stderr > stdout {
		t.Fatalf("stderr should precede stdout: %q", message)
	}
}

func TestEvalFailureWithoutOutputExplainsMissingDiagnostics(t *testing.T) {
	err := NewEvalScriptHandler(t.TempDir(), "exit 1")(context.Background())
	if err == nil {
		t.Fatal("evaluation unexpectedly passed")
	}

	want := "evaluation failed: exit status 1; the acceptance script printed nothing, so no failure details are available"
	if err.Error() != want {
		t.Fatalf("evaluation error = %q, want %q", err, want)
	}
}

func TestEvalStopsOnThirdConsecutiveMatchingFailure(t *testing.T) {
	cwd := t.TempDir()
	eval := NewEvalScriptHandler(cwd, `read -r result < result; if [[ $result == pass ]]; then exit 0; fi; echo "$result" >&2; exit 1`)
	for i, result := range []string{"a", "a", "b", "b", "pass", "b", "b", "b"} {
		if err := os.WriteFile(filepath.Join(cwd, "result"), []byte(result+"\n"), 0600); err != nil {
			t.Fatal(err)
		}

		err := eval(context.Background())
		if got, want := err == nil, result == "pass"; got != want {
			t.Fatalf("attempt %d: got %v, want pass = %v", i+1, err, want)
		}
		var terminal *NonRecoverableEvalErr
		if got, want := errors.As(err, &terminal), i == 7; got != want {
			t.Fatalf("attempt %d: got %v, want non-recoverable = %v", i+1, err, want)
		}
		if terminal != nil {
			if got := errors.Unwrap(terminal).Error(); got != "evaluation failed: stderr:\nb" {
				t.Fatalf("underlying failure = %q", got)
			}
			if !strings.Contains(terminal.Error(), "3 times in a row") || !strings.Contains(terminal.Error(), "stderr:\nb") {
				t.Fatalf("stop reason lacks the streak or diagnostic: %v", terminal)
			}
		}
	}
}

func TestEvalStopsWhenItsContextIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cwd := t.TempDir()
	result := make(chan error, 1)
	go func() {
		result <- NewEvalScriptHandler(cwd, "while :; do :; done")(ctx)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("evaluation error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("evaluation did not stop after context cancellation")
	}
}
