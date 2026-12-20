package patches

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dipankardas011/infai/internal/config"
	"github.com/dipankardas011/infai/pkg/agent/store"
)

// Patch and this signature are frozen too: the patch files compiled into a
// release are bound to them.
type Patch struct {
	Version int
	Name    string
	Apply   func(root string) error
}

// Append only: a released version is never renumbered or reused.
var All = []Patch{
	{Version: 1, Name: "session_projects", Apply: m0001},
}

const stateFileName = "patches.json"

type appliedPatch struct {
	Version   int       `json:"version"`
	Name      string    `json:"name"`
	AppliedBy string    `json:"applied_by"`
	At        time.Time `json:"at"`
}

type stateFile struct {
	Applied []appliedPatch `json:"applied"`
}

// Apply runs every patch not yet recorded under root and returns the ones it
// ran. It stops at the first failure, leaving that patch unrecorded.
func Apply(root string) ([]Patch, error) {
	path := filepath.Join(root, stateFileName)
	state, err := readState(path)
	if err != nil {
		return nil, err
	}
	done := map[int]bool{}
	for _, a := range state.Applied {
		done[a.Version] = true
	}

	var ran []Patch
	for _, p := range All {
		if done[p.Version] {
			continue
		}
		if err := p.Apply(root); err != nil {
			return ran, fmt.Errorf("patch %d (%s): %w", p.Version, p.Name, err)
		}
		state.Applied = append(state.Applied, appliedPatch{Version: p.Version, Name: p.Name, AppliedBy: config.Version(), At: time.Now().UTC()})
		if err := writeState(path, state); err != nil {
			return ran, fmt.Errorf("patch %d (%s): record: %w", p.Version, p.Name, err)
		}
		ran = append(ran, p)
	}
	return ran, nil
}

func readState(path string) (stateFile, error) {
	var state stateFile
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("patches: read %s: %w", stateFileName, err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("patches: invalid %s: %w", stateFileName, err)
	}
	return state, nil
}

func writeState(path string, state stateFile) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := store.EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	return store.AtomicWrite(path, append(data, '\n'), 0o600)
}
