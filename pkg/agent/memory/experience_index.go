package memory

import (
	"bytes"
	"cmp"
	"iter"
	"slices"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

const (
	keywordWeight = 3
	summaryWeight = 2

	minExperienceCoverage = 0.12
)

// ExperienceIndex finds a stored experience by the words of a new report, for
// experience_loop only. It is BM25 over two fields, summary and keywords; the
// body is never indexed.
//
// Words. A text is lowercased, split on anything that is not a letter or a
// digit, stripped of stopwords and Porter-stemmed (tokenize.go), so "rendered"
// and "renders" are one term.
//
// Weight of term t in experience e (countWords):
//
//	w(t,e) = 3 * occurrences in keywords + 2 * occurrences in summary
//	len(e) = sum of w(t,e) over its terms;  avglen = mean len over all experiences
//
// Rarity of t, with N experiences of which n(t) contain t (computeRarity):
//
//	idf(t) = ln(1 + (N - n(t) + 0.5) / (n(t) + 0.5))
//
// A term no experience has gets idf with n = 0, the highest value.
//
// Search, for the distinct terms q of the report (Search):
//
//	score(e)    = sum over q in e of  idf(q) * w(q,e) * (k1+1) / (w(q,e) + k1*(1 - b + b*len(e)/avglen))
//	coverage(e) = sum of idf(q) over q in e  /  sum of idf(q) over every q
//
// with k1 = 1.2 and b = 0.75 (recall.go). Then:
//
//  1. Search keeps e only if coverage(e) >= 0.12: the report shares enough of its rare
//     words, which the score alone cannot say, as it grows with the corpus;
//  2. bestHits sorts by score, drops every e with score < 0.60 * the best score;
//  3. and returns at most limit, with how many more passed.
//
// Only the experiences holding at least one term of the report are touched.
type ExperienceIndex struct {
	experiences   []indexedExperience
	postings      map[string][]posting
	rarity        map[string]float64
	unknownRarity float64
	averageLength float64
}

type indexedExperience struct {
	id     uuid.UUID
	length float64
}

type posting struct {
	experience int
	weight     int
}

type ExperienceHit struct {
	ID      uuid.UUID
	Score   float64
	Matched []string
}

type ExperienceResult struct {
	Hits []ExperienceHit
	More int
}

func NewExperienceIndex(experiences iter.Seq[store.ExperienceMeta]) *ExperienceIndex {
	index := &ExperienceIndex{postings: map[string][]posting{}}
	var wordsOfEach []map[string]int
	for experience := range experiences {
		index.experiences = append(index.experiences, indexedExperience{id: experience.ID})
		wordsOfEach = append(wordsOfEach, countWords(experience))
	}

	index.rarity, index.unknownRarity = computeRarity(wordsOfEach)

	totalLength := 0.0
	for position, words := range wordsOfEach {
		length := 0
		for word, weight := range words {
			index.postings[word] = append(index.postings[word], posting{experience: position, weight: weight})
			length += weight
		}
		index.experiences[position].length = float64(length)
		totalLength += float64(length)
	}
	index.averageLength = totalLength / float64(max(len(index.experiences), 1))
	return index
}

// countWords is w(t,e) for every term t of the experience.
func countWords(experience store.ExperienceMeta) map[string]int {
	words := map[string]int{}
	add := func(text string, weight int) {
		for _, t := range tokenize(text) {
			words[strings.Clone(t.term)] += weight
		}
	}
	add(strings.Join(experience.Keywords, " "), keywordWeight)
	add(experience.Summary, summaryWeight)
	return words
}

// computeRarity is idf(t) for every term, and the idf of a term no experience has.
func computeRarity(wordsOfEach []map[string]int) (map[string]float64, float64) {
	experiencesWith := map[string]int{}
	for _, words := range wordsOfEach {
		for word := range words {
			experiencesWith[word]++
		}
	}
	rarity := make(map[string]float64, len(experiencesWith))
	for word, count := range experiencesWith {
		rarity[word] = inverseFrequency(len(wordsOfEach), count)
	}
	return rarity, inverseFrequency(len(wordsOfEach), 0)
}

// Search scores and gates every experience sharing a term with text.
func (index *ExperienceIndex) Search(text string, limit int) ExperienceResult {
	type candidate struct {
		score         float64
		coveredRarity float64
		matched       []string
	}
	candidates := map[int]*candidate{}
	queryRarity := 0.0
	for _, t := range distinct(tokenize(text)) {
		rarity, known := index.rarity[t.term]
		if !known {
			queryRarity += index.unknownRarity
			continue
		}
		queryRarity += rarity
		for _, p := range index.postings[t.term] {
			c := candidates[p.experience]
			if c == nil {
				c = &candidate{}
				candidates[p.experience] = c
			}
			c.score += termScore(rarity, float64(p.weight), index.experiences[p.experience].length, index.averageLength)
			c.coveredRarity += rarity
			c.matched = append(c.matched, t.word)
		}
	}

	var hits []ExperienceHit
	for position, c := range candidates {
		if c.coveredRarity/queryRarity < minExperienceCoverage {
			continue
		}
		experience := index.experiences[position]
		hits = append(hits, ExperienceHit{ID: experience.id, Score: c.score, Matched: c.matched})
	}
	return bestHits(hits, limit)
}

// bestHits ranks, cuts below ratioToTop of the best, and keeps limit.
func bestHits(hits []ExperienceHit, limit int) ExperienceResult {
	if len(hits) == 0 {
		return ExperienceResult{}
	}
	slices.SortFunc(hits, func(a, b ExperienceHit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	floor := ratioToTop * hits[0].Score
	if cut := slices.IndexFunc(hits, func(h ExperienceHit) bool { return h.Score < floor }); cut >= 0 {
		hits = hits[:cut]
	}
	if len(hits) <= limit {
		return ExperienceResult{Hits: hits}
	}
	return ExperienceResult{Hits: hits[:limit], More: len(hits) - limit}
}
