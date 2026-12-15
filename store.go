package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/subledger-sub-contractor-work-order/internal/subledger"
)

// Store keeps the ledger in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the builder
// points -data at, so it can live in the job folder that is already being
// backed up. Writes go to a temporary file in the same directory and are then
// renamed over the old one, so a crash, a full disk or a closed laptop leaves
// the previous good file intact rather than half of a new one.
//
// The file holds what petty contractors were paid and what they are owed. It
// is written with owner-only permissions and it is read by whoever can read
// that file on that machine, and by nobody else: the tool makes no outbound
// network call of any kind.
type Store struct {
	mu     sync.RWMutex
	path   string
	ledger *subledger.Register
}

// OpenStore loads the data file, or starts an empty ledger if there is not one
// yet. It does not create the file until something is saved, so running the
// tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, ledger: subledger.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return s, nil
	}
	loaded := subledger.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		// A ledger that will not parse is never silently replaced with an
		// empty one: that would read as "no contractor is owed anything",
		// which is the most dangerous sentence this tool could print.
		return nil, fmt.Errorf("the data file %s is not valid JSON and this tool will not start on a ledger it cannot read: %w", absolute, err)
	}
	loaded.Normalise()
	s.ledger = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the builder always knows which ledger they are writing to.
func (s *Store) Path() string { return s.path }

// Read runs fn against the ledger under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(r *subledger.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.ledger)
}

// Write runs fn against the ledger under a write lock and saves the file if fn
// succeeds. Nothing is saved if fn fails, and the domain validates every
// append before it touches a line, so a rejected entry leaves memory untouched
// too.
func (s *Store) Write(fn func(r *subledger.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.ledger); err != nil {
		return err
	}
	return s.save()
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.ledger, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the ledger: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
