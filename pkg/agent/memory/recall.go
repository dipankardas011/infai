package memory

import (
	"cmp"
	"maps"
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

// Starting values, calibrated by the golden queries.
const (
	k1 = 1.2
	b  = 0.75
	// Coverage, not the BM25 score, decides inject-or-abstain: it does not drift
	// as the corpus grows.
	minCoverage         = 0.30
	ratioToTop          = 0.60
	crossProjectPenalty = 0.8
	generalizesDecay    = 0.5
	// Share of a memory's field weights the query must hold. No idf, so it does
	// not drift with corpus size. Thin margin (0.27 same vs 0.19 different):
	// recalibrate on real experience_loop reports.
	nearDuplicateShare = 0.25
)

type MemoryIndex struct {
	docs      []doc
	byID      map[uuid.UUID]int
	byProject map[uuid.UUID][]int
	idf       map[string]float64
	avgLength float64
	// A term no memory contains counts against coverage as the rarest would.
	unknownIDF float64
}

type doc struct {
	memory      store.MemoryMeta
	tf          map[string]float64 // field-weighted
	length      float64
	generalizes []uuid.UUID // generalizes targets
}

func NewIndex(memories *store.MemoryStore) *MemoryIndex {
	ix := &MemoryIndex{byID: map[uuid.UUID]int{}, byProject: map[uuid.UUID][]int{}, idf: map[string]float64{}}
	for m := range memories.Memories() {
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
			d.addText(field.text, field.weight)
		}
		for _, edge := range memories.OutgoingLinks(m.ID) {
			if edge.Type == store.EdgeGeneralizes {
				d.generalizes = append(d.generalizes, edge.To)
			}
		}
		ix.byID[m.ID] = len(ix.docs)
		ix.byProject[m.ProjectID] = append(ix.byProject[m.ProjectID], len(ix.docs))
		ix.docs = append(ix.docs, d)
	}
	ix.computeIDF()
	return ix
}

func (d *doc) addText(text string, weight float64) {
	for _, t := range tokenize(text) {
		d.tf[t.term] += weight
		d.length += weight
	}
}

func (ix *MemoryIndex) computeIDF() {
	df := map[string]int{}
	totalLength := 0.0
	for _, d := range ix.docs {
		for term := range d.tf {
			df[term]++
		}
		totalLength += d.length
	}

	ix.avgLength = totalLength / float64(max(len(ix.docs), 1))
	for term, n := range df {
		ix.idf[term] = inverseFrequency(len(ix.docs), n)
	}
	ix.unknownIDF = inverseFrequency(len(ix.docs), 0)
}

// Reach is how a search treats the memories of other projects.
type Reach int

const (
	OwnProject       Reach = iota // this project and shared only
	OwnProjectFirst               // every project, the others at crossProjectPenalty
	EveryProjectSame              // every project alike
)

type Query struct {
	Text    string
	Project uuid.UUID
	Reach   Reach
	Limit   int

	// IgnoreMemoryIDs is honoured by Recall only.
	IgnoreMemoryIDs []uuid.UUID
}

type Hit struct {
	Memory   store.MemoryMeta
	Score    float64
	Coverage float64
	Matched  []string
	// Via is the narrower hit this memory was reached from.
	Via           uuid.UUID
	OtherProject  bool
	NearDuplicate bool
}

func (h Hit) rank() (float64, uuid.UUID) { return h.Score, h.Memory.ID }

type Result struct {
	Hits []Hit
	// More passed the gate beyond Limit.
	More int
}

// Recall, for the query's distinct stemmed terms Q and a memory d.
//
//	tf(t,d)     = Σ over fields f of w_f · count(t in f)    w: title 3, triggers 2, tags 2, description 1, condition 1
//	|d|         = Σ_t tf(t,d)                                avgdl = mean |d| over all N memories
//	idf(t)      = ln(1 + (N − df(t) + 0.5) / (df(t) + 0.5))  df(t) = memories holding t; a t no memory holds: ln(1 + (N + 0.5)/0.5)
//
//	score(d)    = Σ_{t∈Q, tf>0} idf(t) · tf·(k1+1) / (tf + k1·(1 − b + b·|d|/avgdl))   × 0.8 when d is in another project
//	coverage(d) = Σ_{t∈Q, tf>0} idf(t) / Σ_{t∈Q} idf(t)
//
//	kept        : coverage(d) ≥ 0.30 and score(d) ≥ 0.60 · max score
//	generalizes : each kept d that generalizes g adds g with score(g) = 0.5 · score(d)
//	ignored     : dropped only now, so an ignored best match still sets max score and lets no weak one in
//	result      : best first, the first Limit; the rest are counted in More
//	nearDup(d)  : Σ_{t∈Q} tf(t,d) / |d| ≥ 0.25
func (ix *MemoryIndex) Recall(q Query) Result {
	query := distinct(tokenize(q.Text))
	if len(query) == 0 {
		return Result{}
	}

	var hits []Hit
	for _, projectID := range q.partitions(ix) {
		for _, i := range ix.byProject[projectID] {
			d := &ix.docs[i]
			hit := ix.score(d, query)
			if hit.Coverage < minCoverage {
				continue
			}
			if q.otherProject(d.memory.ProjectID) {
				hit.Score *= crossProjectPenalty
				hit.OtherProject = true
			}
			hits = append(hits, hit)
		}
	}
	if len(hits) == 0 {
		return Result{}
	}
	sortHits(hits, Hit.rank)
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
		for _, id := range ix.docs[ix.byID[seed.Memory.ID]].generalizes {
			i, ok := ix.byID[id]
			if !ok || picked.Exists(id) {
				continue
			}
			reached := ix.docs[i].memory
			if !q.reaches(reached.ProjectID) {
				continue
			}
			picked.Add(id)
			hits = append(hits, Hit{
				Memory:       reached,
				Score:        seed.Score * generalizesDecay,
				Via:          seed.Memory.ID,
				OtherProject: q.otherProject(reached.ProjectID)},
			)
		}
	}
	sortHits(hits, Hit.rank)
	hits = slices.DeleteFunc(hits, func(h Hit) bool { return slices.Contains(q.IgnoreMemoryIDs, h.Memory.ID) })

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

func (q Query) otherProject(projectID uuid.UUID) bool {
	if projectID == uuid.Nil || projectID == q.Project {
		return false
	}
	return q.Reach != EveryProjectSame
}

func (q Query) reaches(projectID uuid.UUID) bool {
	return q.Reach != OwnProject || !q.otherProject(projectID)
}

func (q Query) partitions(ix *MemoryIndex) []uuid.UUID {
	var projects []uuid.UUID
	if q.Reach == OwnProject {
		projects = []uuid.UUID{q.Project, uuid.Nil}
	} else {
		projects = slices.Collect(maps.Keys(ix.byProject))
	}

	slices.SortFunc(projects, func(left, right uuid.UUID) int {
		return strings.Compare(left.String(), right.String())
	})
	return slices.Compact(projects)
}

func (ix *MemoryIndex) score(d *doc, query []token) Hit {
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
		hit.Score += termScore(idf, tf, d.length, ix.avgLength)
	}
	hit.Coverage = held / possible
	return hit
}

// inverseFrequency and termScore are the idf and the per-term score above,
// shared with the experience index.
func inverseFrequency(docs, df int) float64 {
	return math.Log(1 + (float64(docs-df)+0.5)/(float64(df)+0.5))
}

func termScore(idf, tf, length, avgLength float64) float64 {
	return idf * tf * (k1 + 1) / (tf + k1*(1-b+b*length/avgLength))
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

func sortHits[T any](hits []T, rank func(T) (float64, uuid.UUID)) {
	slices.SortFunc(hits, func(a, b T) int {
		scoreA, idA := rank(a)
		scoreB, idB := rank(b)
		return cmp.Or(cmp.Compare(scoreB, scoreA), compareUUID(idA, idB))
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
