package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/raw-material-group-buy-coordinator/internal/groupbuy"
)

// Store keeps the group-buys in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the owner points
// -data at, so it can live in a folder that is already being backed up or on a
// pen drive that goes home at night. Writes go to a temporary file in the same
// directory and are then renamed over the old one, so a crash, a full disk or a
// closed laptop leaves the previous good file intact rather than half of a new
// one.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *groupbuy.Register
}

// OpenStore loads the data file, or starts an empty register if there is not
// one yet. It does not create the file until something is saved, so running
// the tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: groupbuy.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		// An empty file is a cut-off one, not a new register. Opening it as new would hide the loss.
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new register", absolute)
	}
	loaded := &groupbuy.Register{} // zero, so a file without "version" is caught below
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	if loaded.Version != 1 {
		// "{}" or another tool's file parses, but opening it as an empty register would hide the loss.
		return nil, fmt.Errorf("the data file %s is not a version-1 group-buy file: restore your backup copy, or point -data at a new file", absolute)
	}
	if err := checkLoaded(loaded); err != nil {
		return nil, fmt.Errorf("the data file %s %v: restore your backup copy, or point -data at a new file", absolute, err)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the owner always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(r *groupbuy.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against a copy of the register under a write lock, saves the
// copy, and only then makes it the register. If fn or the save fails, memory
// and disk both still hold what they held before.
func (s *Store) Write(fn func(r *groupbuy.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.register)
	if err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next := groupbuy.New()
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the register: %w", err)
	}
	next.Normalise()
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.register = next
	return nil
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save(register *groupbuy.Register) error {
	raw, err := json.MarshalIndent(register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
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

	// The file holds members' names, phone numbers and tax numbers. It is
	// readable by its owner and nobody else.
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

// checkLoaded refuses a buy the interface could never have saved: with no
// price tier, Place the order crashed; a negative pledge or an unknown market
// would be split as if it were real.
func checkLoaded(r *groupbuy.Register) error {
	for _, b := range r.Buys {
		if _, err := groupbuy.ParseMarket(string(b.Market)); err != nil {
			return fmt.Errorf("has group-buy %s with %v", b.ID, err)
		}
		if len(b.Quote.Tiers) == 0 {
			return fmt.Errorf("has group-buy %s with no price tier", b.ID)
		}
		for _, t := range b.Quote.Tiers {
			if t.MinQty <= 0 || t.UnitPrice <= 0 {
				return fmt.Errorf("has group-buy %s with a price tier of zero or less", b.ID)
			}
		}
		for _, p := range b.Pledges {
			if p.Qty <= 0 || (p.Received != nil && *p.Received < 0) {
				return fmt.Errorf("has group-buy %s with a pledge of zero or less (%s)", b.ID, p.Member)
			}
		}
	}
	return nil
}
