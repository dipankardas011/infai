package memory

import (
	"slices"

	"github.com/dipankardas011/infai/pkg/agent/store"
)

const (
	sameTopicSimilarity                      = 0.50
	selfLearningWindow                       = 20
	selfLearningConsecutiveNoCorrectionRatio = 0.80
)

func (m *SemanticSearch) CanSelfLearn(observed string, entries []store.LearningEntry) (bool, error) {
	if !m.isReady() {
		return false, nil
	}

	texts := make([]string, len(entries))
	for i, entry := range entries {
		texts[i] = entry.Observed
	}

	scores, err := similarities(observed, texts)
	if err != nil {
		return false, err
	}
	return hasConsecutiveNoCorrections(entries, scores), nil
}

func hasConsecutiveNoCorrections(entries []store.LearningEntry, scores []float64) bool {
	streak := 0
	for i, entry := range slices.Backward(entries) {
		if scores[i] < sameTopicSimilarity {
			continue // It skips it.
		}

		if entry.Outcome != store.LearningSaved || entry.Corrections > 0 {
			break // the loop breaks.
		}

		streak++
	}

	return float64(streak)/selfLearningWindow >= selfLearningConsecutiveNoCorrectionRatio
}
