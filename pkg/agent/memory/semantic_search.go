package memory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/store"
	potion "github.com/trengrj/go-potion"
)

const (
	modelHome       = "semantic_search"
	modelKind       = potion.BLINK8M
	modelRepo       = "minishlab/blink-8M"
	modelCommit     = "ba7762055430a762ddaa820f27ce1595a8832783"
	modelSHA256     = "9fb42e7cbc2991e70d8b0e617d5cd51a6f8acbef733a1c7ef86b458917ea870c"
	tokenizerSHA256 = "37cd76732f3877bd1863b9dbc209984ebd70f8361e4e322f8d06426848e0ced1"

	maxModelHeader       = 1 << 20
	modelDownloadTimeout = 10 * time.Minute
)

type modelFile struct {
	name     string
	sha256   string
	checksum func(io.Reader) (string, error)
}

var modelFiles = []modelFile{
	{name: "model.safetensors", sha256: modelSHA256, checksum: safetensorsChecksum},
	{name: "tokenizer.json", sha256: tokenizerSHA256, checksum: fileChecksum},
}

type SemanticSearch struct {
	store  *store.MemoryStore
	logger *slog.Logger
	ready  atomic.Bool
}

func NewSemanticSearch(memoryStore *store.MemoryStore, logger *slog.Logger) *SemanticSearch {
	return &SemanticSearch{store: memoryStore, logger: logger}
}

func (m *SemanticSearch) Prepare(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, modelDownloadTimeout)
	defer cancel()

	root, err := store.Root()
	if err != nil {
		return err
	}
	home := filepath.Join(root, modelHome)

	// go-potion takes its model folder only from this variable.
	if err := os.Setenv("GO_POTION_HOME", home); err != nil {
		return err
	}

	dir := filepath.Join(home, string(modelKind))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	for _, file := range modelFiles {
		path := filepath.Join(dir, file.name)
		reason := file.verify(path)
		if reason == nil {
			continue
		}
		m.logger.Info("downloading semantic search model", "repo", modelRepo, "commit", modelCommit, "file", file.name, "reason", reason)
		if err := file.download(ctx, path); err != nil {
			return fmt.Errorf("download %s of %s: %w", file.name, modelRepo, err)
		}
	}

	m.ready.Store(true)
	return nil
}

func (m *SemanticSearch) isReady() bool {
	return m != nil && m.ready.Load()
}

func (m *SemanticSearch) memories(q Query) ([]Hit, error) {
	var hits []Hit
	var texts []string

	for _, meta := range slices.Collect(m.store.Memories()) {
		if !q.reaches(meta.ProjectID) {
			continue
		}

		memory, err := m.store.RetrieveMemory(meta.ID)
		if err != nil {
			return nil, err
		}

		hits = append(hits, Hit{Memory: meta, OtherProject: q.otherProject(meta.ProjectID)})
		texts = append(texts, strings.Join(
			[]string{
				memory.Title,
				memory.Description,
				memory.Condition,
				strings.Join(memory.Triggers, ", "),
				memory.Body,
			},
			". "),
		)
	}

	scores, err := similarities(q.Text, texts)
	if err != nil {
		return nil, err
	}

	for i := range hits {
		hits[i].Score = scores[i]
		if hits[i].OtherProject {
			hits[i].Score *= crossProjectPenalty
		}
	}

	sortHits(hits, Hit.rank)

	hits = slices.DeleteFunc(hits, func(h Hit) bool { return h.Score <= 0 })

	return hits[:min(q.Limit, len(hits))], nil
}

func (m *SemanticSearch) experiences(text string, limit int) ([]ExperienceHit, error) {
	var hits []ExperienceHit
	var texts []string

	for _, meta := range slices.Collect(m.store.Experiences()) {
		experience, err := m.store.RetrieveExperience(meta.ID)
		if err != nil {
			return nil, err
		}

		hits = append(hits, ExperienceHit{ID: meta.ID})
		texts = append(texts, strings.Join(
			[]string{
				experience.Summary,
				strings.Join(experience.Keywords, ", "),
				experience.WhatHappened,
				experience.WhyItMatters,
			},
			" "),
		)
	}

	scores, err := similarities(text, texts)
	if err != nil {
		return nil, err
	}

	for i := range hits {
		hits[i].Score = scores[i]
	}

	sortHits(hits, ExperienceHit.rank)

	hits = slices.DeleteFunc(hits, func(h ExperienceHit) bool { return h.Score <= 0 })

	return hits[:min(limit, len(hits))], nil
}

func similarities(query string, texts []string) ([]float64, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	offline, cancel := context.WithCancel(context.Background())
	cancel()

	model, err := potion.New(offline, modelKind)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", modelRepo, err)
	}

	defer model.Close()

	queryVector, err := model.Encode(query)
	if err != nil {
		return nil, err
	}

	vectors, err := model.EncodeMany(texts)
	if err != nil {
		return nil, err
	}

	scores := make([]float64, len(vectors))

	// Matrix Multi (Dot product to get direction)

	for i, vector := range vectors {
		for j, value := range vector {
			scores[i] += float64(value) * float64(queryVector[j])
		}
	}

	return scores, nil
}

func (f modelFile) verify(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}

	defer file.Close()

	got, err := f.checksum(file)
	if err != nil {
		return err
	}

	if got != f.sha256 {
		return fmt.Errorf("sha256 is %s, want %s", got, f.sha256)
	}

	return nil
}

func (f modelFile) download(ctx context.Context, path string) error {
	url := fmt.Sprintf("https://huggingface.co/%s/resolve/%s/%s", modelRepo, modelCommit, f.name)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}

	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", response.Status)
	}

	temp, err := os.CreateTemp(filepath.Dir(path), ".infai-*")
	if err != nil {
		return err
	}

	defer os.Remove(temp.Name())

	_, copyErr := io.Copy(temp, response.Body)
	if err := errors.Join(copyErr, temp.Close()); err != nil {
		return err
	}

	if err := f.verify(temp.Name()); err != nil {
		return err
	}

	return os.Rename(temp.Name(), path)
}

func fileChecksum(r io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, r); err != nil {
		return "", err
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

// § go-potion alignSafetensors pads the header with spaces in place on first
// load, so the published checksum is taken over the header's original padding.
func safetensorsChecksum(r io.Reader) (string, error) {
	var size uint64
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return "", err
	}

	if size > maxModelHeader {
		return "", fmt.Errorf("safetensors header of %d bytes", size)
	}

	header := make([]byte, size)
	if _, err := io.ReadFull(r, header); err != nil {
		return "", err
	}

	header = bytes.TrimRight(header, " ")
	for len(header)%8 != 0 {
		header = append(header, ' ')
	}

	original := binary.LittleEndian.AppendUint64(nil, uint64(len(header)))

	return fileChecksum(
		io.MultiReader(
			bytes.NewReader(original),
			bytes.NewReader(header),
			r,
		),
	)
}
