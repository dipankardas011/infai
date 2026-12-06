package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// Relative to the memory root, so a journal does not depend on where it lives.
const (
	memoriesRel    = "objects/memories"
	experiencesRel = "objects/experiences"
	orphanedRel    = "orphaned/experiences"
	mappingsRel    = "mappings"
	jobsRel        = "jobs"

	edgesFileName    = "edges.jsonl"
	usageFileName    = "usage.jsonl"
	learningFileName = "learning.jsonl"
	briefFileName    = "BRIEF.md"
	journalFileName  = "commit.json"
)

func MemoryRoot() (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "memory"), nil
}

func memoryRel(id uuid.UUID) string {
	return filepath.Join(memoriesRel, id.String()+".md")
}

func experienceRel(id uuid.UUID, orphaned bool) string {
	dir := experiencesRel
	if orphaned {
		dir = orphanedRel
	}
	return filepath.Join(dir, id.String()+".md")
}

func scopeFileRel(scope Scope, name string) string {
	return filepath.Join(mappingsRel, string(scope), name)
}

func projectFileRel(id uuid.UUID, name string) string {
	return scopeFileRel(ProjectScope(id), name)
}

func jobRel(id uuid.UUID) string {
	return filepath.Join(jobsRel, id.String())
}

func encodeMemory(m Memory) ([]byte, error) {
	return marshalFrontmatter(m, m.Body)
}

func decodeMemory(data []byte) (Memory, error) {
	var m Memory
	body, err := unmarshalFrontmatter(data, &m)
	m.Body = body
	return m, err
}

func encodeExperience(e Experience) ([]byte, error) {
	return marshalFrontmatter(e, "")
}

func decodeExperience(data []byte) (Experience, error) {
	var e Experience
	_, err := unmarshalFrontmatter(data, &e)
	return e, err
}

func encodeBrief(b Brief) ([]byte, error) {
	return marshalFrontmatter(b, b.Text)
}

func decodeBrief(data []byte) (Brief, error) {
	var b Brief
	body, err := unmarshalFrontmatter(data, &b)
	b.Text = body
	return b, err
}

// The body is trimmed so a file round-trips unchanged.
func marshalFrontmatter(meta any, body string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(meta); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	buf.WriteString("---\n")
	if body = strings.TrimSpace(body); body != "" {
		buf.WriteString(body)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func unmarshalFrontmatter(data []byte, meta any) (string, error) {
	rest, ok := strings.CutPrefix(string(data), "---\n")
	if !ok {
		return "", errors.New("missing frontmatter")
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		head, ok = strings.CutSuffix(rest, "\n---")
		if !ok {
			return "", errors.New("unterminated frontmatter")
		}
	}
	if err := yaml.Unmarshal([]byte(head), meta); err != nil {
		return "", fmt.Errorf("frontmatter: %w", err)
	}
	return strings.TrimSpace(body), nil
}

// Sorted so rewrites diff cleanly.
func encodeEdges(edges []Edge) ([]byte, error) {
	sorted := append([]Edge(nil), edges...)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.From != b.From {
			return a.From.String() < b.From.String()
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.To.String() < b.To.String()
	})
	var buf bytes.Buffer
	for _, e := range sorted {
		line, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func decodeEdges(data []byte) ([]Edge, error) {
	var edges []Edge
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e Edge
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		edges = append(edges, e)
	}
	return edges, sc.Err()
}

// writeFileSynced replaces path's content and fsyncs it, for recovery restores.
func writeFileSynced(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// fsync, so a journaled rename never points at data still in the page cache.
func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = f.Sync()
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func appendJSONLines[T any](path string, items ...T) error {
	var buf bytes.Buffer
	for _, it := range items {
		line, err := json.Marshal(it)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}
