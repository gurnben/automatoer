// Package state manages per-session denial quotas for automatoer. State
// is persisted as small JSON files under the configured state directory,
// keyed by session ID, so consecutive runs of the hook process share
// counters within a session.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Quotas tracks denial counters for a single session.
type Quotas struct {
	ConsecutiveDenials int `json:"consecutive_denials"`
	TotalDenials       int `json:"total_denials"`
}

// Manager loads and saves quota state for sessions. It is safe for
// concurrent use; file I/O is serialized per session.
type Manager struct {
	dir   string
	mu    sync.Mutex
	cache map[string]*Quotas
}

// NewManager creates a quota manager rooted at dir. The directory is
// created on first write if it does not exist.
func NewManager(dir string) *Manager {
	return &Manager{dir: dir, cache: make(map[string]*Quotas)}
}

// Load returns the current quotas for a session, creating a zero-value
// entry when no state file exists.
func (m *Manager) Load(sessionID string) Quotas {
	if sessionID == "" {
		return Quotas{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if q, ok := m.cache[sessionID]; ok {
		return *q
	}
	q := m.readLocked(sessionID)
	m.cache[sessionID] = q
	return *q
}

// RecordAllow resets the consecutive counter for a session.
func (m *Manager) RecordAllow(sessionID string) {
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.ensureLocked(sessionID)
	q.ConsecutiveDenials = 0
	m.writeLocked(sessionID, q)
}

// RecordDenial increments both counters for a session.
func (m *Manager) RecordDenial(sessionID string) {
	if sessionID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.ensureLocked(sessionID)
	q.ConsecutiveDenials++
	q.TotalDenials++
	m.writeLocked(sessionID, q)
}

func (m *Manager) ensureLocked(sessionID string) *Quotas {
	if q, ok := m.cache[sessionID]; ok {
		return q
	}
	q := m.readLocked(sessionID)
	m.cache[sessionID] = q
	return q
}

func (m *Manager) readLocked(sessionID string) *Quotas {
	path := m.path(sessionID)
	data, err := os.ReadFile(path)
	if err != nil {
		return &Quotas{}
	}
	var q Quotas
	if json.Unmarshal(data, &q) != nil {
		return &Quotas{}
	}
	return &q
}

func (m *Manager) writeLocked(sessionID string, q *Quotas) {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return
	}
	data, err := json.Marshal(q)
	if err != nil {
		return
	}
	_ = os.WriteFile(m.path(sessionID), data, 0o644)
}

func (m *Manager) path(sessionID string) string {
	return filepath.Join(m.dir, sessionID+".json")
}
