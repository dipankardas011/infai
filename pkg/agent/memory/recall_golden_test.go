package memory

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

// The golden queries calibrate recall's constants (§.agents/design/memory.md 5).
// Memories go through a real store commit and reload, and every query runs on
// a small corpus and on one with 30 unrelated memories: what recall injects
// must not change as the corpus grows.

var (
	projInfai = uuid.MustParse("01900000-0000-7000-8000-000000000001")
	projBlog  = uuid.MustParse("01900000-0000-7000-8000-000000000002")

	avoidInfra = memoryID(1)
	fsFirst    = memoryID(2)
	compaction = memoryID(3)
	blogStatic = memoryID(4)
)

var memoryNames = map[uuid.UUID]string{avoidInfra: "avoid-infra", fsFirst: "fs-first", compaction: "compaction", blogStatic: "blog-static"}

func memoryID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("01910000-0000-7000-8000-%012d", n))
}

func goldenMemories() ([]store.Memory, map[uuid.UUID][]store.Edge) {
	memories := []store.Memory{
		{
			ID: avoidInfra, Scope: store.SharedScope,
			Title:       "Avoid unnecessary infrastructure",
			Description: "Add databases, queues or services only when concrete requirements justify the complexity.",
			Condition:   "when a design adds another component to run",
			Triggers:    []string{"overkill", "complexity", "new dependency", "simple architecture"},
			Tags:        []string{"design-principle"},
		},
		{
			ID: fsFirst, Scope: store.ProjectScope(projInfai),
			Title:       "Filesystem-first memory storage",
			Description: "Prefer plain markdown and jsonl files over a database for the initial infai memory engine; introduce a database when retrieval or concurrency requirements justify it.",
			Condition:   "when choosing storage for the infai memory engine",
			// fts5 and full text search are the wording before a refine: a refine
			// overwrites in place and keeps the old wording in triggers.
			Triggers: []string{"sqlite", "postgres", "database", "relational db", "storage backend", "remember", "fts5", "full text search"},
			Tags:     []string{"storage", "memory"},
		},
		{
			ID: compaction, Scope: store.ProjectScope(projInfai),
			Title:       "Session compaction",
			Description: "Compaction writes a summary checkpoint and preserves the original jsonl events.",
			Condition:   "when a session outgrows the model",
			Triggers:    []string{"context window", "summarize conversation", "overflow", "head", "branch"},
			Tags:        []string{"session"},
		},
		{
			ID: blogStatic, Scope: store.ProjectScope(projBlog),
			Title:       "Static site over a CMS",
			Description: "Prefer a static markdown site generator over a database-backed CMS for the blog.",
			Condition:   "when picking how the blog is built and served",
			Triggers:    []string{"wordpress", "cms", "hugo", "hosting"},
			Tags:        []string{"hosting"},
		},
	}
	links := map[uuid.UUID][]store.Edge{
		fsFirst:    {{From: fsFirst, To: avoidInfra, Type: store.EdgeGeneralizes}},
		blogStatic: {{From: blogStatic, To: avoidInfra, Type: store.EdgeGeneralizes}},
	}
	return memories, links
}

func unrelatedMemories(n int) []store.Memory {
	var memories []store.Memory
	for i := range n {
		memories = append(memories, store.Memory{
			ID: memoryID(100 + i), Scope: store.ProjectScope(projInfai),
			Title:       fmt.Sprintf("TUI layout note %d", i),
			Description: "Rendering, keybindings, theme colours and panel layout for the terminal UI.",
			Condition:   "when changing how the terminal UI looks",
			Triggers:    []string{"render", "theme", "keybinding"},
			Tags:        []string{"tui"},
		})
	}
	return memories
}

func indexFromStore(t *testing.T, memories []store.Memory, links map[uuid.UUID][]store.Edge) *Index {
	t.Helper()
	root := t.TempDir()
	s, err := store.OpenMemoryStore(root)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateJob()
	if err != nil {
		t.Fatal(err)
	}
	evidence := store.Experience{ID: memoryID(999), Scope: store.SharedScope, SessionID: memoryID(998), WhatHappened: "seeded", WhyItMatters: "golden queries"}
	all := map[uuid.UUID][]store.Edge{}
	for _, m := range memories {
		all[m.ID] = append(slices.Clone(links[m.ID]), store.Edge{From: m.ID, To: evidence.ID, Type: store.EdgeEvidencedBy})
	}
	if err := s.Commit(store.ChangeSet{JobID: job, Experience: evidence, Memories: memories, ReplaceLinks: all, SessionScope: store.SharedScope}, nil); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = store.OpenMemoryStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var ix *Index
	s.View(func(st *store.MemoryState) { ix = NewIndex(st) })
	return ix
}

func hitOf(r Result, id uuid.UUID) (Hit, bool) {
	i := slices.IndexFunc(r.Hits, func(h Hit) bool { return h.Memory.ID == id })
	if i < 0 {
		return Hit{}, false
	}
	return r.Hits[i], true
}

func inInfai(text string) Query {
	return Query{Text: text, Project: projInfai, Limit: AutoInjectLimit}
}

func TestGoldenQueries(t *testing.T) {
	cases := []struct {
		name  string
		query Query
		want  []uuid.UUID
		check func(t *testing.T, r Result)
	}{
		{"direct match brings its broader principle", inInfai("should we use sqlite for memory?"), []uuid.UUID{fsFirst, avoidInfra}, func(t *testing.T, r Result) {
			if h, _ := hitOf(r, avoidInfra); h.Via != fsFirst {
				t.Errorf("avoid-infra reached via %v, want fs-first", h.Via)
			}
			if h, _ := hitOf(r, fsFirst); h.NearDuplicate {
				t.Error("a question flagged as a near-duplicate")
			}
		}},
		{"paraphrase through triggers", inInfai("is a relational DB overkill for remembering things?"), []uuid.UUID{fsFirst, avoidInfra}, nil},
		{"old wording kept in triggers", inInfai("should we add fts5 search?"), []uuid.UUID{fsFirst, avoidInfra}, func(t *testing.T, r Result) {
			if h, _ := hitOf(r, fsFirst); !slices.Contains(h.Matched, "fts5") || !slices.Contains(h.Matched, "search") {
				t.Errorf("matched %v, want fts5 and search", h.Matched)
			}
		}},
		{"inflected words stem together", inInfai("we keep storing the memories in databases"), []uuid.UUID{fsFirst, avoidInfra}, nil},
		{"false friend abstains", inInfai("how do I store my passport files safely"), nil, nil},
		{"small talk abstains", inInfai("hello how are you doing today?"), nil, nil},
		{"long chatty prompt", inInfai("Hey there, sorry to bother you, why does the context window keep overflowing when I summarize the conversation?"), []uuid.UUID{compaction}, nil},
		{"other project stays out of auto-injection", inInfai("should the blog move to wordpress?"), nil, nil},
		{"other project on request, labelled", Query{Text: "should the blog move to wordpress?", Project: projInfai, AllProjects: true, Limit: RecallLimit}, []uuid.UUID{blogStatic, avoidInfra}, func(t *testing.T, r Result) {
			if h, _ := hitOf(r, blogStatic); !h.OtherProject {
				t.Error("blog-static not labelled as another project")
			}
			if h, _ := hitOf(r, avoidInfra); h.OtherProject {
				t.Error("a shared memory labelled as another project")
			}
		}},
		{"shared principle across projects", Query{Text: "is a message queue overkill here?", Project: projBlog, Limit: AutoInjectLimit}, []uuid.UUID{avoidInfra}, nil},
		{"session without a project sees shared only", Query{Text: "should we use sqlite for memory?", Limit: AutoInjectLimit}, nil, nil},
		{"restating the memory is a near-duplicate", inInfai("prefer plain markdown and jsonl files over a database for the infai memory engine storage"), []uuid.UUID{fsFirst, avoidInfra}, func(t *testing.T, r Result) {
			if h, _ := hitOf(r, fsFirst); !h.NearDuplicate {
				t.Error("fs-first restated but not a near-duplicate")
			}
			if h, _ := hitOf(r, avoidInfra); h.NearDuplicate {
				t.Error("the broader principle flagged as a near-duplicate")
			}
		}},
		{"paraphrasing the memory is a near-duplicate", inInfai("user said keep memories in jsonl files instead of sqlite; a database is premature for this engine"), []uuid.UUID{fsFirst, avoidInfra}, func(t *testing.T, r Result) {
			if h, _ := hitOf(r, fsFirst); !h.NearDuplicate {
				t.Error("fs-first paraphrased but not a near-duplicate")
			}
		}},
		{"related but different is not a near-duplicate", inInfai("the memory engine is slow when retrieving from files under concurrency"), []uuid.UUID{fsFirst, avoidInfra}, func(t *testing.T, r Result) {
			if h, _ := hitOf(r, fsFirst); h.NearDuplicate {
				t.Error("a different problem flagged as a near-duplicate")
			}
		}},
	}

	memories, links := goldenMemories()
	for _, corpus := range []struct {
		name string
		ix   *Index
	}{
		{"small", indexFromStore(t, memories, links)},
		{"with 30 unrelated", indexFromStore(t, append(slices.Clone(memories), unrelatedMemories(30)...), links)},
	} {
		for _, c := range cases {
			t.Run(corpus.name+"/"+c.name, func(t *testing.T) {
				r := corpus.ix.Recall(c.query)
				var got []string
				for _, h := range r.Hits {
					got = append(got, memoryNames[h.Memory.ID])
				}
				var want []string
				for _, id := range c.want {
					want = append(want, memoryNames[id])
				}
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) || r.More != 0 {
					t.Fatalf("recalled %v (+%d more), want %v", got, r.More, want)
				}
				if c.check != nil {
					c.check(t, r)
				}
			})
		}
	}
}

func TestRecallBudgetEndsInMore(t *testing.T) {
	memories, links := goldenMemories()
	ix := indexFromStore(t, append(memories, unrelatedMemories(30)...), links)
	const query = "tui theme keybinding render"

	r := ix.Recall(inInfai(query))
	if len(r.Hits) != AutoInjectLimit || r.More != 27 {
		t.Fatalf("auto-injection: %d hits +%d more, want 3 +27", len(r.Hits), r.More)
	}
	if r := ix.Recall(Query{Text: query, Project: projInfai, Limit: RecallLimit}); len(r.Hits) != RecallLimit || r.More != 25 {
		t.Fatalf("recall_memories: %d hits +%d more, want 5 +25", len(r.Hits), r.More)
	}
	for range 20 {
		again := ix.Recall(inInfai(query))
		if !slices.EqualFunc(r.Hits, again.Hits, func(a, b Hit) bool { return a.Memory.ID == b.Memory.ID }) {
			t.Fatal("equal scores came back in a different order")
		}
	}
}

func TestRecallAbstainsOnNothingToMatch(t *testing.T) {
	if r := indexFromStore(t, nil, nil).Recall(inInfai("sqlite")); len(r.Hits) != 0 {
		t.Fatal("an empty store recalled something")
	}
	memories, links := goldenMemories()
	if r := indexFromStore(t, memories, links).Recall(inInfai(strings.Repeat("the of and ", 3))); len(r.Hits) != 0 {
		t.Fatal("a stopword-only query recalled something")
	}
}
