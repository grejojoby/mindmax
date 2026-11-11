package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const maxStateBytes = 32 << 20
const maxNotes = 100

type note struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Content   json.RawMessage `json:"content"`
	Revision  int             `json:"revision"`
	UpdatedAt string          `json:"updatedAt"`
}

type saveRequest struct {
	Title            string          `json:"title"`
	Content          json.RawMessage `json:"content"`
	ExpectedRevision *int            `json:"expectedRevision"`
	MutationID       string          `json:"mutationId"`
}

type mutation struct {
	Hash     string `json:"hash"`
	Response note   `json:"response"`
}

type diskState struct {
	Version   int                 `json:"version"`
	Notes     map[string]note     `json:"notes"`
	Mutations map[string]mutation `json:"mutations"`
}

type store struct {
	mu    sync.Mutex
	path  string
	state diskState
}

type saveError struct {
	code    string
	status  int
	current *note
}

func (e *saveError) Error() string { return e.code }

func openStore(path string) (*store, error) {
	s := &store{path: path, state: diskState{Version: 1, Notes: map[string]note{}, Mutations: map[string]mutation{}}}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxStateBytes {
		return nil, errors.New("state must be a regular file within the prototype size limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &s.state); err != nil {
		return nil, fmt.Errorf("invalid state: %w", err)
	}
	if s.state.Version != 1 || s.state.Notes == nil || s.state.Mutations == nil || len(s.state.Notes) > maxNotes {
		return nil, errors.New("unsupported state format")
	}
	for id, n := range s.state.Notes {
		if !validID(id) || n.ID != id || n.Revision < 1 || !validDocument(n.Content) {
			return nil, errors.New("invalid saved note")
		}
	}
	return s, nil
}

func (s *store) list() []note {
	s.mu.Lock()
	defer s.mu.Unlock()
	notes := make([]note, 0, len(s.state.Notes))
	for _, n := range s.state.Notes {
		notes = append(notes, n)
	}
	sort.Slice(notes, func(i, j int) bool {
		if notes[i].UpdatedAt == notes[j].UpdatedAt {
			return notes[i].ID < notes[j].ID
		}
		return notes[i].UpdatedAt > notes[j].UpdatedAt
	})
	return notes
}

func (s *store) get(id string) (note, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.state.Notes[id]
	return n, ok
}

func (s *store) save(id string, req saveRequest) (note, *saveError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	encoded, _ := json.Marshal(struct {
		ID      string
		Request saveRequest
	}{id, req})
	sum := sha256.Sum256(encoded)
	hash := hex.EncodeToString(sum[:])
	if previous, ok := s.state.Mutations[req.MutationID]; ok {
		if previous.Hash != hash {
			return note{}, &saveError{code: "mutation_id_reused", status: 409}
		}
		// Re-persist before acknowledging a retry, including a prior uncertain fsync.
		if _, err := s.persist(s.state); err != nil {
			return note{}, &saveError{code: "storage_unavailable", status: 507}
		}
		return previous.Response, nil
	}
	current, exists := s.state.Notes[id]
	if *req.ExpectedRevision != current.Revision {
		var conflict *note
		if exists {
			copy := current
			conflict = &copy
		}
		return note{}, &saveError{code: "revision_conflict", status: 409, current: conflict}
	}
	if !exists && len(s.state.Notes) >= maxNotes {
		return note{}, &saveError{code: "prototype_note_limit", status: 507}
	}
	saved := note{ID: id, Title: req.Title, Content: req.Content, Revision: current.Revision + 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	next := diskState{Version: 1, Notes: maps.Clone(s.state.Notes), Mutations: maps.Clone(s.state.Mutations)}
	next.Notes[id] = saved
	next.Mutations[req.MutationID] = mutation{Hash: hash, Response: saved}
	renamed, err := s.persist(next)
	if renamed {
		s.state = next
	}
	if err != nil {
		return note{}, &saveError{code: "storage_unavailable", status: 507}
	}
	return saved, nil
}

// The note and its replay record share one atomic file replacement. This is a
// bounded local experiment, not the PostgreSQL storage planned for the product.
func (s *store) persist(next diskState) (renamed bool, err error) {
	data, err := json.Marshal(next)
	if err != nil {
		return false, err
	}
	if len(data) > maxStateBytes {
		return false, errors.New("prototype storage limit")
	}
	parent, err := os.Open(filepath.Dir(s.path))
	if err != nil {
		return false, err
	}
	defer parent.Close()
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".mindmax-state-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(temp.Name())
	if _, err = temp.Write(data); err != nil {
		temp.Close()
		return false, err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return false, err
	}
	if err = temp.Close(); err != nil {
		return false, err
	}
	if err = os.Rename(temp.Name(), s.path); err != nil {
		return false, err
	}
	return true, parent.Sync()
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("size limit exceeded")
	}
	return data, nil
}
