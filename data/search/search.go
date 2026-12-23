// Package search provides a Go-first full-text search abstraction with
// an in-memory engine for local development and testing.
package search

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// Document represents an indexable record.
type Document struct {
	ID     string         `json:"id"`
	Fields map[string]any `json:"fields"`
}

// Hit represents a matched document with a relevance score.
type Hit struct {
	ID     string         `json:"id"`
	Score  float64        `json:"score"`
	Fields map[string]any `json:"fields"`
}

// Results holds search hits and total count.
type Results struct {
	Hits  []Hit `json:"hits"`
	Total int   `json:"total"`
}

// Engine defines a pluggable search backend (e.g., Memory, Meilisearch, Elasticsearch).
type Engine interface {
	Index(ctx context.Context, index string, docs ...Document) error
	Delete(ctx context.Context, index string, ids ...string) error
	Flush(ctx context.Context, index string) error
	Search(ctx context.Context, index, query string, limit int) (Results, error)
}

// MemoryEngine is a Go-first in-memory search engine safe for concurrent use.
type MemoryEngine struct {
	mu      sync.RWMutex
	indexes map[string]map[string]Document
}

// NewMemoryEngine creates an empty MemoryEngine.
func NewMemoryEngine() *MemoryEngine {
	return &MemoryEngine{
		indexes: make(map[string]map[string]Document),
	}
}

func (m *MemoryEngine) Index(_ context.Context, index string, docs ...Document) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.indexes == nil {
		m.indexes = make(map[string]map[string]Document)
	}
	if _, ok := m.indexes[index]; !ok {
		m.indexes[index] = make(map[string]Document)
	}
	for _, d := range docs {
		m.indexes[index][d.ID] = d
	}
	return nil
}

func (m *MemoryEngine) Delete(_ context.Context, index string, ids ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if idx, ok := m.indexes[index]; ok {
		for _, id := range ids {
			delete(idx, id)
		}
	}
	return nil
}

func (m *MemoryEngine) Flush(_ context.Context, index string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.indexes, index)
	return nil
}

func (m *MemoryEngine) Search(_ context.Context, index, query string, limit int) (Results, error) {
	m.mu.RLock()
	idx := m.indexes[index]
	docs := make([]Document, 0, len(idx))
	for _, d := range idx {
		docs = append(docs, d)
	}
	m.mu.RUnlock()

	terms := tokenize(query)
	var hits []Hit
	for _, d := range docs {
		score := scoreDoc(d, terms)
		if len(terms) == 0 || score > 0 {
			hits = append(hits, Hit{ID: d.ID, Score: score, Fields: d.Fields})
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score == hits[j].Score {
			return hits[i].ID < hits[j].ID
		}
		return hits[i].Score > hits[j].Score
	})

	total := len(hits)
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return Results{Hits: hits, Total: total}, nil
}

func tokenize(s string) []string {
	parts := strings.Fields(strings.ToLower(s))
	return parts
}

func scoreDoc(d Document, terms []string) float64 {
	if len(terms) == 0 {
		return 1
	}
	var score float64
	for _, v := range d.Fields {
		text := strings.ToLower(stringify(v))
		for _, t := range terms {
			if strings.Contains(text, t) {
				score += 1
			}
		}
	}
	return score
}

func stringify(v any) string {
	switch x := v.(type) {
	case string:
		return x
	default:
		return ""
	}
}
