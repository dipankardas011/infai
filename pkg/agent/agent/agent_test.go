package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

type loopTestModel struct {
	specs contracts.ProvisionedModel
}

func (m *loopTestModel) Generate(context.Context, []contracts.ChatMessage, []contracts.Tool, *contracts.GenerateOptions) (contracts.ChatMessage, *contracts.TokenUsage, error) {
	return contracts.NewAssistantMessage("done"), &contracts.TokenUsage{}, nil
}

func (m *loopTestModel) GetModelSpecs() contracts.ProvisionedModel { return m.specs }

// runSidecarLoop runs a sidecar loop to its end against an acceptance script
// that reports failures in turn, and returns how many times the script ran
// and every event the loop published.
func runSidecarLoop(t *testing.T, maxTurns uint64, failures []string) (int, []contracts.EventStream) {
	t.Helper()

	mailbox := contracts.NewAgentMailboxForSession()
	mailbox.AllowFilling()
	mailbox.AllowDraining()
	if err := mailbox.SendMessage(context.Background(), contracts.NewUserMessage("make the check pass")); err != nil {
		t.Fatal(err)
	}
	mailbox.PreventFilling()

	calls := 0
	eval := func(context.Context) error {
		failure := failures[min(calls, len(failures)-1)]
		calls++
		return errors.New(failure)
	}

	events := make(chan contracts.EventStream)
	var published []contracts.EventStream
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for event := range events {
			published = append(published, event)
		}
	}()

	a, err := NewAgent(
		&loopTestModel{},
		contracts.SidecarLoopAgent,
		mailbox,
		func(context.Context, []contracts.ChatMessage) error { return nil },
		events,
		nil,
		nil,
		"",
		WithMaxTurns(maxTurns),
		WithEval(eval),
	)
	if err != nil {
		t.Fatal(err)
	}

	a.StartLoop(context.Background(), nil)
	close(events)
	<-drained
	return calls, published
}

func lastState(events []contracts.EventStream) string {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == contracts.EventSessionTransitionState && events[i].Content != nil {
			return *events[i].Content
		}
	}
	return ""
}

func TestSidecarLoopStopsOnRepeatedSameAcceptanceFailure(t *testing.T) {
	calls, events := runSidecarLoop(t, 50, []string{"evaluation failed: stderr:\nboom"})

	if calls != maxSameAcceptanceFailures {
		t.Fatalf("acceptance script ran %d times, want %d", calls, maxSameAcceptanceFailures)
	}
	last := events[len(events)-1]
	if last.Kind != contracts.EventSessionFatal || last.Content == nil {
		t.Fatalf("last event = %q, want %q", last.Kind, contracts.EventSessionFatal)
	}
	if !strings.Contains(*last.Content, "3 times in a row") || !strings.Contains(*last.Content, "boom") {
		t.Fatalf("fatal reason %q does not say why the loop stopped", *last.Content)
	}
}

func TestSidecarLoopKeepsGoingWhileAcceptanceFailureChanges(t *testing.T) {
	// The same failure twice, then a different one, starts the count again.
	failures := []string{"a", "a", "b", "b", "c", "c"}
	calls, events := runSidecarLoop(t, uint64(len(failures)), failures)

	if calls != len(failures) {
		t.Fatalf("acceptance script ran %d times, want %d", calls, len(failures))
	}
	for _, event := range events {
		if event.Kind == contracts.EventSessionFatal {
			t.Fatalf("loop stopped with %q although the failure kept changing", *event.Content)
		}
	}
	if got := lastState(events); got != string(contracts.SessionMaxIterationExhausted) {
		t.Fatalf("last state = %q, want %q", got, contracts.SessionMaxIterationExhausted)
	}
}

func TestSidecarLoopCountsOnlyConsecutiveSameFailures(t *testing.T) {
	failures := []string{"a", "a", "b", "a", "a", "a"}
	calls, events := runSidecarLoop(t, 50, failures)

	if calls != len(failures) {
		t.Fatalf("acceptance script ran %d times, want %d", calls, len(failures))
	}
	if last := events[len(events)-1]; last.Kind != contracts.EventSessionFatal {
		t.Fatalf("last event = %q, want %q", last.Kind, contracts.EventSessionFatal)
	}
}
