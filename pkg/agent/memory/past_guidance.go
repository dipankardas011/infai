package memory

import (
	"math"
	"slices"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/ds"
)

const (
	// Values printed by TestPastGuidanceWeights.
	guidanceIntercept     = -8.96
	guidanceCosineWeight  = 14.29
	guidanceKeywordWeight = 16.81

	// Missing a useful guidance is 5 times as bad as showing a useless one.
	minGuidanceProbability = 1.0 / (1 + 5)
)

// PastGuidance returns the user's guidance on similar past reports, Sorted by newest first.
func (m *SemanticSearch) PastGuidance(observed string, learningJournalEntries []store.LearningEntry) ([]contracts.PastGuidance, error) {
	if !m.isReady() {
		return nil, nil
	}

	pastReports := make([]string, len(learningJournalEntries))
	for i, entry := range learningJournalEntries {
		pastReports[i] = entry.Observed
	}

	cosines, err := similarities(observed, pastReports)
	if err != nil {
		return nil, err
	}
	keywords := keywordSimilarities(observed, pastReports)

	var guidance []contracts.PastGuidance
	seenReasons := ds.NewSet[string]()
	guidedSaves := 0

	for i, learningJournalEntry := range slices.Backward(learningJournalEntries) {

		if learningJournalEntry.Outcome == store.LearningSaved &&
			learningJournalEntry.Corrections == 0 &&
			learningJournalEntry.Mode == contracts.GuidedLearning &&
			cosines[i] >= sameTopicSimilarity {
			guidedSaves++
		}
		if guidedSaves >= guidedSavesForTrust {
			break // the agent has already learned from anything older
		}

		if learningJournalEntry.Reason == "" || seenReasons.Exists(learningJournalEntry.Reason) {
			continue
		}

		z := guidanceIntercept + guidanceCosineWeight*cosines[i] + guidanceKeywordWeight*keywords[i]
		probability := 1 / (1 + math.Exp(-z))
		if probability < minGuidanceProbability {
			continue
		}

		seenReasons.Add(learningJournalEntry.Reason)
		guidance = append(guidance, contracts.PastGuidance{Observed: learningJournalEntry.Observed, Reason: learningJournalEntry.Reason})
	}
	return guidance, nil
}

func keywordSimilarities(report string, past []string) []float64 {
	if len(past) == 0 {
		return nil
	}

	pastDocs := make([]doc, len(past))
	reportsWith := map[string]int{} // word -> number of past reports that have it
	totalLength := 0.0

	for i, text := range past {
		pastDocs[i].tf = map[string]float64{}
		pastDocs[i].addText(text, 1)
		totalLength += pastDocs[i].length

		for word := range pastDocs[i].tf {
			reportsWith[word]++
		}
	}

	if totalLength == 0 {
		return make([]float64, len(past))
	}

	averageLength := totalLength / float64(len(past))

	newReportDoc := doc{tf: map[string]float64{}}
	newReportDoc.addText(report, 1)
	reportWords := distinct(tokenize(report))

	pastScores := make([]float64, len(past))
	for i, d := range pastDocs {
		for _, word := range reportWords {
			rarity := inverseFrequency(len(past), reportsWith[word.term])
			pastScores[i] += termScore(rarity, d.tf[word.term], d.length, averageLength)
		}
	}

	// The new report against itself: the most a report can get.
	selfScore := 0.0
	for _, word := range reportWords {
		rarity := inverseFrequency(len(past), reportsWith[word.term])
		selfScore += termScore(rarity, newReportDoc.tf[word.term], newReportDoc.length, averageLength)
	}
	if selfScore == 0 {
		return pastScores
	}

	for i := range pastScores {
		pastScores[i] /= selfScore
	}
	return pastScores
}
