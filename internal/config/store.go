package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Store manages thread-safe loading and atomic persistence of AppConfig.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  AppConfig
}

// NewStore opens or initializes a config store at dir/config.json.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		path: filepath.Join(dir, "config.json"),
		cfg:  DefaultConfig(),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.saveLocked()
		}
		return err
	}
	var loaded AppConfig
	if err := json.Unmarshal(data, &loaded); err != nil {
		return err
	}
	if err := loaded.Normalize(); err != nil {
		return err
	}
	s.cfg = loaded
	return nil
}

// Get returns a deep copy of the current config.
func (s *Store) Get() AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Save validates, normalizes, and persists a new config atomically.
func (s *Store) Save(next AppConfig) (AppConfig, error) {
	if err := next.Normalize(); err != nil {
		return AppConfig{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cloneConfig(next)
	if err := s.saveLocked(); err != nil {
		return AppConfig{}, err
	}
	return cloneConfig(s.cfg), nil
}

// Path returns the config file path on disk.
func (s *Store) Path() string {
	return s.path
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func cloneConfig(c AppConfig) AppConfig {
	data, _ := json.Marshal(c)
	var out AppConfig
	_ = json.Unmarshal(data, &out)
	return out
}
