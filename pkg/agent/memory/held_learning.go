package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync/atomic"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

type HeldLearning struct {
	current atomic.Pointer[heldReport]
}

type heldReport struct {
	sha256_8 string // first 8 characters of the report's SHA-256, sent to the agent as continue_token
	report   contracts.LearnFromExperienceArgs
}

func (h *HeldLearning) Hold(report contracts.LearnFromExperienceArgs) (string, error) {
	data, err := json.Marshal(report)
	if err != nil {
		return "", fmt.Errorf("encode held report: %w", err)
	}

	sum := sha256.Sum256(data)
	token := hex.EncodeToString(sum[:])[:8]
	h.current.Store(&heldReport{sha256_8: token, report: report})
	return token, nil
}

func (h *HeldLearning) Take(token string) (contracts.LearnFromExperienceArgs, error) {
	held := h.current.Load()
	if held == nil || held.sha256_8 != token || !h.current.CompareAndSwap(held, nil) {
		return contracts.LearnFromExperienceArgs{}, fmt.Errorf("learn_from_experience: no report is held for continue_token %q; send it as new_report", token)
	}
	return held.report, nil
}

func (h *HeldLearning) Clear() { h.current.Store(nil) }
