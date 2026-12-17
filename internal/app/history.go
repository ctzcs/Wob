package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"wob/internal/ai"
)

// HistoryEntry records one completed translation session.
type HistoryEntry struct {
	ID              string              `json:"id"`
	CreatedAt       string              `json:"createdAt"`
	SourceText      string              `json:"sourceText"`
	SourceLang      string              `json:"sourceLang"`
	EffectiveTarget string              `json:"effectiveTarget"`
	Results         []ai.ProviderResult `json:"results"`
}

// HistoryStore persists recent translations in PathUserData/history.json.
type HistoryStore struct {
	mu      sync.RWMutex
	path    string
	entries []HistoryEntry
}

func NewHistoryStore(dir string) (*HistoryStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	h := &HistoryStore{
		path:    filepath.Join(dir, "history.json"),
		entries: []HistoryEntry{},
	}
	if data, err := os.ReadFile(h.path); err == nil {
		var loaded []HistoryEntry
		if json.Unmarshal(data, &loaded) == nil && loaded != nil {
			h.entries = loaded
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return h, nil
}

func (h *HistoryStore) Add(entry HistoryEntry, maxEntries int) {
	if strings.TrimSpace(entry.SourceText) == "" {
		return
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = time.Now().Format(time.RFC3339)
	}
	if maxEntries <= 0 {
		maxEntries = 200
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	next := make([]HistoryEntry, 0, min(len(h.entries)+1, maxEntries))
	next = append(next, entry)
	for _, item := range h.entries {
		if len(next) >= maxEntries {
			break
		}
		if item.ID == entry.ID {
			continue
		}
		next = append(next, item)
	}
	h.entries = next
	_ = h.saveLocked()
}

func (h *HistoryStore) List(query string, limit int) []HistoryEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	if limit <= 0 {
		limit = 100
	}
	out := make([]HistoryEntry, 0, min(len(h.entries), limit))
	for _, item := range h.entries {
		if q != "" && !matchesHistory(item, q) {
			continue
		}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (h *HistoryStore) Delete(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HistoryEntry, 0, len(h.entries))
	for _, item := range h.entries {
		if item.ID != id {
			out = append(out, item)
		}
	}
	h.entries = out
	return h.saveLocked()
}

func (h *HistoryStore) Clear() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = []HistoryEntry{}
	return h.saveLocked()
}

func (h *HistoryStore) saveLocked() error {
	data, err := json.MarshalIndent(h.entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.path)
}

func matchesHistory(item HistoryEntry, q string) bool {
	if strings.Contains(strings.ToLower(item.SourceText), q) {
		return true
	}
	for _, r := range item.Results {
		if strings.Contains(strings.ToLower(r.Content), q) || strings.Contains(strings.ToLower(r.ProviderName), q) {
			return true
		}
	}
	return false
}
