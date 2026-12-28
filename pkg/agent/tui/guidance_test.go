package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

type answerRecorder struct {
	stubChatClient
	sent *[]contracts.ApprovalConclusion
}

func (r answerRecorder) ResolveApproval(_ context.Context, _ Approval, conclusion contracts.ApprovalConclusion) error {
	*r.sent = append(*r.sent, conclusion)
	return nil
}

func learningApprovalModel(t *testing.T) (*chatModel, *[]contracts.ApprovalConclusion) {
	t.Helper()
	sent := &[]contracts.ApprovalConclusion{}
	m := newChatModel(context.Background(), answerRecorder{sent: sent}, nil, RunOptions{})
	m.modal = nil
	_ = m.composer.Focus()
	_, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m.composer.SetValue("queued prompt")
	m.showApproval(&Approval{ToolCall: &contracts.ToolCall{Function: contracts.Function{
		Name: contracts.LearnFromExperienceTool, Arguments: `{"kind":"root_cause","observed":"o","context":"c","why_it_matters":"w"}`,
	}}})
	return m, sent
}

func pressKey(m *chatModel, code rune) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: code}))
	return cmd
}

func wantOnScreen(t *testing.T, m *chatModel, want string) {
	t.Helper()
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, want) {
		t.Fatalf("screen lacks %q:\n%s", want, view)
	}
}

func TestLearnFromExperienceOffersLearnAndGuidance(t *testing.T) {
	m, sent := learningApprovalModel(t)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Learn   Guidance") || strings.Contains(view, "Deny") || strings.Contains(view, "Approve") {
		t.Fatalf("wrong answers offered:\n%s", view)
	}

	cmd := pressKey(m, tea.KeyEnter)
	if cmd == nil {
		t.Fatal("learn was not sent")
	}
	cmd()
	if len(*sent) != 1 || (*sent)[0].Decision != contracts.ApprovalApprove {
		t.Fatalf("learn sent %+v", *sent)
	}
}

func TestGuidanceKeepsBothAnswersInTheCard(t *testing.T) {
	m, sent := learningApprovalModel(t)
	answerApproval(m, 5)
	wantOnScreen(t, m, "0/150")
	wantOnScreen(t, m, "0/250")

	if cmd := pressKey(m, tea.KeyEnter); m.guidance.focus != 0 || len(*sent) != 0 {
		t.Fatalf("the required question was skipped: %v", cmd)
	}
	_, _ = m.Update(tea.PasteMsg{Content: strings.Repeat("é", 200)})
	_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}))
	wantOnScreen(t, m, "150/150")
	if got := m.guidance.answer(0); got != strings.Repeat("é", 150) {
		t.Fatalf("typing went past the limit: %d characters", len([]rune(got)))
	}

	pressKey(m, tea.KeyTab)
	_, _ = m.Update(tea.PasteMsg{Content: strings.Repeat("b", 300)})
	pressKey(m, tea.KeyEscape)
	wantOnScreen(t, m, "Learn   Guidance")
	pressKey(m, tea.KeyEnter)
	wantOnScreen(t, m, "150/150")
	wantOnScreen(t, m, "250/250")

	cmd := pressKey(m, tea.KeyEnter)
	if cmd == nil {
		t.Fatal("guidance was not sent")
	}
	cmd()
	if len(*sent) != 1 || (*sent)[0].Guidance == nil {
		t.Fatalf("sent %+v", *sent)
	}
	guidance := (*sent)[0].Guidance
	if (*sent)[0].Decision != contracts.ApprovalDenyWithReason || guidance.Wrong != strings.Repeat("é", 150) || guidance.Instead != strings.Repeat("b", 250) {
		t.Fatalf("guidance sent %+v", guidance)
	}
	if m.composer.Value() != "queued prompt" {
		t.Fatalf("the draft was lost: %q", m.composer.Value())
	}
}

func TestLearningCardFitsSmallTerminals(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 110, Height: 40}, {Width: 60, Height: 24}, {Width: 80, Height: 16}} {
		m, _ := learningApprovalModel(t)
		m.approval.ToolCall.Function.Arguments = `{"kind":"root_cause","observed":"` + strings.Repeat("long report ", 50) + `","context":"c","why_it_matters":"w"}`
		_, _ = m.Update(size)
		answerApproval(m, 1)
		view := ansi.Strip(m.View().Content)
		if rows := strings.Count(view, "\n") + 1; rows != size.Height {
			t.Fatalf("%dx%d drew %d rows", size.Width, size.Height, rows)
		}
		for _, want := range []string{"Guide the agent", "What is wrong?", "What should it understand instead?", "esc back", "╰"} {
			if !strings.Contains(view, want) {
				t.Fatalf("%dx%d lacks %q:\n%s", size.Width, size.Height, want, view)
			}
		}
	}
}
