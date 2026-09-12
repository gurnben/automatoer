package state

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManagerLoadCreatesZeroState(t *testing.T) {
	t.Parallel()
	m := NewManager(t.TempDir())
	q := m.Load("sess-1")
	assert.Zero(t, q.ConsecutiveDenials)
	assert.Zero(t, q.TotalDenials)
}

func TestManagerRecordDenialIncrements(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := NewManager(dir)

	m.RecordDenial("sess-1")
	q := m.Load("sess-1")
	assert.Equal(t, 1, q.ConsecutiveDenials)
	assert.Equal(t, 1, q.TotalDenials)

	m.RecordDenial("sess-1")
	q = m.Load("sess-1")
	assert.Equal(t, 2, q.ConsecutiveDenials)
	assert.Equal(t, 2, q.TotalDenials)
}

func TestManagerRecordAllowResetsConsecutive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := NewManager(dir)

	m.RecordDenial("sess-1")
	m.RecordDenial("sess-1")
	m.RecordAllow("sess-1")

	q := m.Load("sess-1")
	assert.Zero(t, q.ConsecutiveDenials, "consecutive should reset on allow")
	assert.Equal(t, 2, q.TotalDenials, "total should not reset on allow")
}

func TestManagerPersistsAcrossInstances(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	m1 := NewManager(dir)
	m1.RecordDenial("sess-1")
	m1.RecordDenial("sess-1")

	m2 := NewManager(dir)
	q := m2.Load("sess-1")
	assert.Equal(t, 2, q.ConsecutiveDenials)
	assert.Equal(t, 2, q.TotalDenials)
}

func TestManagerEmptySessionIDIsNoop(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := NewManager(dir)

	m.RecordDenial("")
	m.RecordAllow("")
	q := m.Load("")
	assert.Zero(t, q.ConsecutiveDenials)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "no state file should be written for empty session ID")
}

func TestManagerCorruptFileReturnsZero(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sess-bad.json"), []byte("not json"), 0o644))

	m := NewManager(dir)
	q := m.Load("sess-bad")
	assert.Zero(t, q.ConsecutiveDenials)
}
