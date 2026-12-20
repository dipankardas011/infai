package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"

	"github.com/google/uuid"
)

const (
	memoriesDir     = "objects/memories"
	experiencesDir  = "objects/experiences"
	projectBriefDir = "objects/project_brief"

	edgesFileName   = "edges.jsonl"
	journalFileName = "commit.json"
)

func MemoryRoot() (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "memory"), nil
}

func memoryFile(id uuid.UUID) string {
	return filepath.Join(memoriesDir, id.String()+".json")
}

func experienceFile(id uuid.UUID) string {
	return filepath.Join(experiencesDir, id.String()+".json")
}

func projectBriefFile(projectID uuid.UUID) string {
	return filepath.Join(projectBriefDir, projectID.String()+".json")
}

func encodeMemory(memory Memory) ([]byte, error) { return marshalJSON(memory) }
func decodeMemory(data []byte) (Memory, error)   { return decodeJSON[Memory](data) }

func encodeExperience(experience Experience) ([]byte, error) { return marshalJSON(experience) }
func decodeExperience(data []byte) (Experience, error)       { return decodeJSON[Experience](data) }

func encodeProjectBrief(brief ProjectBrief) ([]byte, error) { return marshalJSON(brief) }
func decodeProjectBrief(data []byte) (ProjectBrief, error)  { return decodeJSON[ProjectBrief](data) }

func marshalJSON[T any](value T) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func decodeJSON[T any](data []byte) (T, error) {
	var value T
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, err
	}

	var trailing json.RawMessage
	switch err := decoder.Decode(&trailing); {
	case errors.Is(err, io.EOF):
		return value, nil
	case err != nil:
		return value, err
	default:
		return value, errors.New("trailing JSON value")
	}
}

func flattenLinks(links map[uuid.UUID]LinkSet) []Edge {
	var edges []Edge
	for from, set := range links {
		for to, edgeType := range set {
			edges = append(edges, Edge{From: from, To: to, Type: edgeType})
		}
	}
	sortEdges(edges)
	return edges
}

func encodeLinks(links map[uuid.UUID]LinkSet) ([]byte, error) {
	var buf bytes.Buffer
	for _, edge := range flattenLinks(links) {
		line, err := json.Marshal(edge)
		if err != nil {
			return nil, err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func decodeLinks(data []byte) (map[uuid.UUID]LinkSet, error) {
	links := map[uuid.UUID]LinkSet{}
	scanner := bufio.NewScanner(bytes.NewReader(data))

	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var edge Edge
		if err := json.Unmarshal(line, &edge); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		if links[edge.From] == nil {
			links[edge.From] = LinkSet{}
		}
		links[edge.From][edge.To] = edge.Type
	}
	return links, scanner.Err()
}

func linksEqual(before, after map[uuid.UUID]LinkSet) bool {
	return slices.Equal(flattenLinks(before), flattenLinks(after))
}

func sortEdges(edges []Edge) {
	sort.Slice(edges, func(i, j int) bool {
		first, second := edges[i], edges[j]
		if first.From != second.From {
			return first.From.String() < second.From.String()
		}
		if first.Type != second.Type {
			return first.Type < second.Type
		}
		return first.To.String() < second.To.String()
	})
}
