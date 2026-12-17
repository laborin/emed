package recovery

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/laborin/emed/internal/logging"
)

// Store writes the copies of this emed process. Put and Remove return at once
// and a background goroutine does the work, so a slow disk never blocks the UI.
type Store struct {
	root string

	mu      sync.Mutex
	idle    *sync.Cond
	pending map[int]*Document // nil means remove the copy
	failed  map[int]error
	running bool
	closed  bool

	// Used only by the background goroutine, or while it is not running.
	inst *instance
}

// NewStore creates a store under root. Nothing is written until the first Put.
func NewStore(root string) *Store {
	s := &Store{
		root:    root,
		pending: make(map[int]*Document),
		failed:  make(map[int]error),
	}
	s.idle = sync.NewCond(&s.mu)
	return s
}

// Put saves or replaces the copy with the given id.
func (s *Store) Put(id int, doc Document) {
	s.enqueue(id, &doc)
}

// Remove deletes the copy with the given id.
func (s *Store) Remove(id int) {
	s.enqueue(id, nil)
}

// Flush waits for the queued work and returns the errors of the copies that
// are not on disk.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked()
}

// Close writes the queued work and releases the directory. The copies stay on
// disk to be offered the next time.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	err := s.flushLocked()
	return errors.Join(err, s.closeLocked())
}

// Discard removes every copy and closes the store.
func (s *Store) Discard() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.pending = make(map[int]*Document)
	_ = s.flushLocked() // only write errors, and those copies are going away

	var err error
	if s.inst != nil {
		var docs []string
		docs, err = s.inst.documents()
		for _, path := range docs {
			err = errors.Join(err, os.Remove(path))
		}
	}
	return errors.Join(err, s.closeLocked())
}

func (s *Store) enqueue(id int, doc *Document) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.pending[id] = doc
	if !s.running {
		s.running = true
		go s.run()
	}
}

func (s *Store) run() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.pending) > 0 {
		batch := s.pending
		s.pending = make(map[int]*Document)

		for id, doc := range batch {
			s.mu.Unlock()
			err := s.apply(id, doc)
			s.mu.Lock()
			if err != nil {
				logging.Error("Failed to update the recovery copy of a document: %v", err)
				s.failed[id] = err
			} else {
				delete(s.failed, id)
			}
		}
	}
	s.running = false
	s.idle.Broadcast()
}

func (s *Store) apply(id int, doc *Document) error {
	if s.inst == nil {
		if doc == nil {
			return nil
		}
		inst, err := createInstance(s.root)
		if err != nil {
			return err
		}
		s.inst = inst
	}

	path := filepath.Join(s.inst.dir, strconv.Itoa(id)+documentExt)
	if doc == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeDocument(path, *doc)
}

func (s *Store) flushLocked() error {
	for s.running {
		s.idle.Wait()
	}
	var errs []error
	for _, err := range s.failed {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Store) closeLocked() error {
	s.closed = true
	if s.inst == nil {
		return nil
	}
	err := s.inst.release()
	s.inst = nil
	return err
}
