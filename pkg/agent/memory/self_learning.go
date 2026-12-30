package memory

import (
	"math/rand/v2"
	"slices"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
)

const (
	sameTopicSimilarity = 0.50
	guidedSavesForTrust = 16
	maxSelfLearningRun  = 10

	// § Dodge's CSP-1 continuous sampling plan, 1943.
	guidedCheckRate = 0.20 // 1/5 is the chances.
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
	return trustedToSelfLearn(entries, scores) && rand.Float64() >= guidedCheckRate, nil
}

func trustedToSelfLearn(entries []store.LearningEntry, scores []float64) bool {
	guidedSaves, selfLearningRun := 0, 0
	for i, entry := range slices.Backward(entries) {
		if scores[i] < sameTopicSimilarity {
			continue
		}

		if entry.Outcome != store.LearningSaved || entry.Corrections != 0 {
			break
		}

		switch entry.Mode {
		case contracts.GuidedLearning:
			guidedSaves++
		case contracts.SelfLearning:
			// A countdown can run out with nobody looking, so these saves earn no trust.
			if guidedSaves == 0 {
				selfLearningRun++
			}
		}
	}

	return guidedSaves >= guidedSavesForTrust && selfLearningRun < maxSelfLearningRun
}
