package prompts

import (
	"fmt"
	"strings"
	"text/template"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

// HeldReportPrefix starts every PastGuidance text; the TUI recognises a held report by it.
const HeldReportPrefix = "Not submitted yet."

// PastGuidance is what the agent reads when its learning report is held.
func PastGuidance(pastGuidance []contracts.PastGuidance, continueToken string) (string, error) {
	tpl, err := template.New("past_guidance").Parse(HeldReportPrefix + ` The user gave guidance on similar reports before, newest first:
{{range .PastGuidance}}
Report: {{.Observed}}
Guidance: {{.Reason}}
{{end}}
If your report breaks guidance that applies, send a corrected new_report.
If it already follows the guidance, or none applies, send continue_token "{{.ContinueToken}}".
Drop the report only if the guidance clearly says this kind is not wanted.`)
	if err != nil {
		return "", fmt.Errorf("parse past guidance template: %w", err)
	}

	var prompt strings.Builder
	if err := tpl.Execute(&prompt, struct {
		PastGuidance  []contracts.PastGuidance
		ContinueToken string
	}{pastGuidance, continueToken}); err != nil {
		return "", fmt.Errorf("render past guidance: %w", err)
	}
	return prompt.String(), nil
}
