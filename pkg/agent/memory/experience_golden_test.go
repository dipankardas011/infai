package memory

import (
	"testing"

	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

// Incidents that happened again, each reported in different words. The summary
// and keywords are what the loop wrote for the first time; the report is the
// query, as in the experience_loop's first user message. minExperienceCoverage is tuned on
// these.
var repeatedIncidents = []struct {
	name, summary string
	keywords      []string
	report        string
}{
	{
		name:     "shallow render",
		summary:  "User rejected shallow() enzyme tests and asked for a full render asserting the visible rows.",
		keywords: []string{"shallow", "enzyme", "full render", "visible rows", "dom", "component test"},
		report:   "The user again told me not to use shallow() and to check the rendered rows instead. Context: writing tests for the invoice table. Why: a shallow render hides broken rows, so the next session should render fully and look at what is visible.",
	},
	{
		name:     "blocking index",
		summary:  "An index built without CONCURRENTLY locked the orders table and checkout timed out.",
		keywords: []string{"concurrently", "migration", "index", "lock", "postgres", "checkout"},
		report:   "Creating an index blocked writes on the payments table and checkout timed out. Context: a schema migration on postgres. Why it matters: index builds on live tables have to be concurrent or customers cannot pay.",
	},
	{
		name:     "noisy error wrapping",
		summary:  "Every error was wrapped with fmt.Errorf even when nothing was added, repeating failed in logs.",
		keywords: []string{"fmt.Errorf", "error wrapping", "logs", "failed"},
		report:   "Log lines repeated the word failed several times since each layer wrapped the error without adding an id or step. Context: reviewing Go code in the store. Why: a wrap has to say something new.",
	},
	{
		name:     "leaked goroutine",
		summary:  "A polling goroutine outlived its session and the daemon was OOM-killed overnight.",
		keywords: []string{"goroutine leak", "context", "oom", "daemon", "Close"},
		report:   "The daemon was killed by the OOM killer overnight. A polling goroutine had not stopped after its session closed. Context: long running server. Why: every goroutine needs the session context and Close has to wait for it.",
	},
	{
		name:     "refused feature flag",
		summary:  "User refused a feature flag for the new renderer and asked to replace and delete the old one.",
		keywords: []string{"feature flag", "toggle", "replace", "delete old code"},
		report:   "The user refused a toggle for the new parser and asked to delete the old one in the same commit because flags never get removed. Context: swapping an implementation. Why: next time replace directly.",
	},
}

func TestRepeatedIncidentIsFoundByItsReport(t *testing.T) {
	ids := make([]uuid.UUID, len(repeatedIncidents))
	for i := range ids {
		ids[i] = uuid.New()
	}
	ix := NewExperienceIndex(func(yield func(store.ExperienceMeta) bool) {
		for i, in := range repeatedIncidents {
			if !yield(store.ExperienceMeta{ID: ids[i], Summary: in.summary, Keywords: in.keywords}) {
				return
			}
		}
	})

	for i, in := range repeatedIncidents {
		t.Run(in.name, func(t *testing.T) {
			hits := ix.Search(in.report, RecallLimit).Hits
			if len(hits) != 1 || hits[0].ID != ids[i] {
				t.Fatalf("want only %s, got %+v", ids[i], hits)
			}
		})
	}
	t.Run("by a keyword its summary lacks", func(t *testing.T) {
		want := store.ExperienceMeta{ID: uuid.New(), Summary: "The release job failed on a missing signing certificate.",
			Keywords: []string{"cosign", "sigstore"}}
		ix := NewExperienceIndex(func(yield func(store.ExperienceMeta) bool) { yield(want) })
		if hits := ix.Search("sigstore verification", RecallLimit).Hits; len(hits) != 1 || hits[0].ID != want.ID {
			t.Fatalf("want %s, got %+v", want.ID, hits)
		}
	})
	t.Run("nothing like it", func(t *testing.T) {
		report := "The user prefers British spelling in the documentation. Context: editing the website copy. Why: readers are in the UK."
		if hits := ix.Search(report, RecallLimit).Hits; len(hits) != 0 {
			t.Fatalf("want no hits, got %+v", hits)
		}
	})
}
