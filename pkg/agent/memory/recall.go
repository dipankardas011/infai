package memory

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

const (
	AutoInjectLimit = 3
	RecallLimit     = 5
)

// Starting values, calibrated by the golden queries. §.agents/design/memory.md 5
const (
	k1 = 1.2
	b  = 0.75
	// Coverage, not the BM25 score, decides inject-or-abstain: it does not drift
	// as the corpus grows.
	minCoverage         = 0.30
	ratioToTop          = 0.60
	crossProjectPenalty = 0.8
	broaderDecay        = 0.5
	// Share of a memory's field weights the query must hold. No idf, so it does
	// not drift with corpus size. Thin margin (0.27 same vs 0.19 different):
	// recalibrate on real experience_loop reports.
	nearDuplicateShare = 0.25
)

// Index is a snapshot: rebuild it after a commit.
type Index struct {
	docs      []doc
	byID      map[uuid.UUID]int
	idf       map[string]float64
	avgLength float64
	// A term no memory contains counts against coverage as the rarest would.
	unknownIDF float64
}

type doc struct {
	memory  store.Memory
	tf      map[string]float64 // field-weighted
	length  float64
	broader []uuid.UUID // generalizes targets
}

func NewIndex(st *store.MemoryState) *Index {
	ix := &Index{byID: map[uuid.UUID]int{}, idf: map[string]float64{}}
	df := map[string]int{}
	totalLength := 0.0
	for m := range st.Memories() {
		d := doc{memory: m, tf: map[string]float64{}}
		for _, field := range []struct {
			weight float64
			text   string
		}{
			{3, m.Title},
			{2, strings.Join(m.Triggers, " ")},
			{2, strings.Join(m.Tags, " ")},
			{1, m.Description},
			{1, m.Condition},
		} {
			for _, t := range tokenize(field.text) {
				d.tf[t.term] += field.weight
				d.length += field.weight
			}
		}
		for _, e := range st.LinksFrom(m.ID) {
			if e.Type == store.EdgeGeneralizes {
				d.broader = append(d.broader, e.To)
			}
		}
		for term := range d.tf {
			df[term]++
		}
		totalLength += d.length
		ix.byID[m.ID] = len(ix.docs)
		ix.docs = append(ix.docs, d)
	}

	n := float64(len(ix.docs))
	ix.avgLength = totalLength / max(n, 1)
	for term, d := range df {
		ix.idf[term] = math.Log(1 + (n-float64(d)+0.5)/(float64(d)+0.5))
	}
	ix.unknownIDF = math.Log(1 + (n+0.5)/0.5)
	return ix
}

type Query struct {
	Text        string
	Project     uuid.UUID
	AllProjects bool
	Limit       int
}

type Hit struct {
	Memory   store.Memory
	Score    float64
	Coverage float64
	Matched  []string
	// Via is the hit this broader memory was reached from.
	Via           uuid.UUID
	OtherProject  bool
	NearDuplicate bool
}

type Result struct {
	Hits []Hit
	// More passed the gate beyond Limit.
	More int
}

// Recall, for the query's distinct stemmed terms Q and a memory d. §.agents/design/memory.md 5
//
//	tf(t,d)     = Σ over fields f of w_f · count(t in f)    w: title 3, triggers 2, tags 2, description 1, condition 1
//	|d|         = Σ_t tf(t,d)                                avgdl = mean |d| over all N memories
//	idf(t)      = ln(1 + (N − df(t) + 0.5) / (df(t) + 0.5))  df(t) = memories holding t; a t no memory holds: ln(1 + (N + 0.5)/0.5)
//
//	score(d)    = Σ_{t∈Q, tf>0} idf(t) · tf·(k1+1) / (tf + k1·(1 − b + b·|d|/avgdl))   × 0.8 when d is in another project
//	coverage(d) = Σ_{t∈Q, tf>0} idf(t) / Σ_{t∈Q} idf(t)
//
//	kept        : coverage(d) ≥ 0.30 and score(d) ≥ 0.60 · max score
//	broader     : each kept d that generalizes g adds g with score(g) = 0.5 · score(d)
//	result      : best first, the first Limit; the rest are counted in More
//	nearDup(d)  : Σ_{t∈Q} tf(t,d) / |d| ≥ 0.25
func (ix *Index) Recall(q Query) Result {
	query := distinct(tokenize(q.Text))
	if len(query) == 0 {
		return Result{}
	}

	var hits []Hit
	for i := range ix.docs {
		d := &ix.docs[i]
		visible, other := q.visibility(d.memory.Scope)
		if !visible {
			continue
		}
		hit := ix.score(d, query)
		if hit.Coverage < minCoverage {
			continue
		}
		if other {
			hit.Score *= crossProjectPenalty
			hit.OtherProject = true
		}
		hits = append(hits, hit)
	}
	if len(hits) == 0 {
		return Result{}
	}
	sortHits(hits)
	floor := ratioToTop * hits[0].Score
	if cut := slices.IndexFunc(hits, func(h Hit) bool { return h.Score < floor }); cut >= 0 {
		hits = hits[:cut]
	}

	picked := ds.NewSet[uuid.UUID]()
	for _, h := range hits {
		picked.Add(h.Memory.ID)
	}
	// Best first, so a principle several hits share is reached from the best.
	for _, seed := range slices.Clone(hits) {
		for _, id := range ix.docs[ix.byID[seed.Memory.ID]].broader {
			i, ok := ix.byID[id]
			if !ok || picked.Exists(id) {
				continue
			}
			visible, other := q.visibility(ix.docs[i].memory.Scope)
			if !visible {
				continue
			}
			picked.Add(id)
			hits = append(hits, Hit{Memory: ix.docs[i].memory, Score: seed.Score * broaderDecay, Via: seed.Memory.ID, OtherProject: other})
		}
	}
	sortHits(hits)

	result := Result{Hits: hits}
	if q.Limit > 0 && len(hits) > q.Limit {
		result.Hits, result.More = hits[:q.Limit], len(hits)-q.Limit
	}
	queryTerms := ds.NewSet[string]()
	for _, t := range query {
		queryTerms.Add(t.term)
	}
	for i := range result.Hits {
		result.Hits[i].NearDuplicate = nearDuplicate(&ix.docs[ix.byID[result.Hits[i].Memory.ID]], queryTerms)
	}
	return result
}

func (q Query) visibility(scope store.Scope) (visible, other bool) {
	if scope == store.SharedScope || scope == store.ProjectScope(q.Project) {
		return true, false
	}
	return q.AllProjects, true
}

func (ix *Index) score(d *doc, query []token) Hit {
	hit := Hit{Memory: d.memory}
	var held, possible float64
	for _, t := range query {
		idf, known := ix.idf[t.term]
		if !known {
			idf = ix.unknownIDF
		}
		possible += idf
		tf := d.tf[t.term]
		if tf == 0 {
			continue
		}
		held += idf
		hit.Matched = append(hit.Matched, t.word)
		hit.Score += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*d.length/ix.avgLength))
	}
	hit.Coverage = held / possible
	return hit
}

func nearDuplicate(d *doc, queryTerms *ds.Set[string]) bool {
	held := 0.0
	for term, tf := range d.tf {
		if queryTerms.Exists(term) {
			held += tf
		}
	}
	return d.length > 0 && held/d.length >= nearDuplicateShare
}

func sortHits(hits []Hit) {
	slices.SortStableFunc(hits, func(x, y Hit) int {
		if c := cmp.Compare(y.Score, x.Score); c != 0 {
			return c
		}
		return strings.Compare(x.Memory.ID.String(), y.Memory.ID.String())
	})
}

func distinct(tokens []token) []token {
	seen := ds.NewSet[string]()
	return slices.DeleteFunc(tokens, func(t token) bool {
		if seen.Exists(t.term) {
			return true
		}
		seen.Add(t.term)
		return false
	})
}
