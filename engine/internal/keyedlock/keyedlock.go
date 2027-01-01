package keyedlock

import (
	"path/filepath"
	"sync"
)

type entry struct {
	mu   sync.Mutex
	refs int
}

// Locker provides per-key mutual exclusion using reference-counted mutexes.
// Map entries are deleted when their reference count drops to zero so memory
// remains bounded over long-running processes. The zero value is ready to use.
type Locker struct {
	mu      sync.Mutex
	entries map[string]*entry
}

// Lock acquires the mutex associated with key and returns an idempotent unlock
// function that releases the mutex and cleans up the entry when unreferenced.
func (l *Locker) Lock(key string) func() {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[string]*entry)
	}
	e, ok := l.entries[key]
	if !ok {
		e = &entry{}
		l.entries[key] = e
	}
	e.refs++
	l.mu.Unlock()

	e.mu.Lock()

	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Unlock()

			l.mu.Lock()
			e.refs--
			if e.refs == 0 {
				delete(l.entries, key)
			}
			l.mu.Unlock()
		})
	}
}

// LockPath canonicalizes path and acquires the mutex for the canonical path.
func (l *Locker) LockPath(path string) func() {
	return l.Lock(CanonicalPath(path))
}

// Len returns the number of active or waiting key entries currently tracked.
func (l *Locker) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// CanonicalPath normalizes p with filepath.Clean, filepath.Abs, and
// filepath.EvalSymlinks. For paths that do not yet exist, it resolves the
// nearest existing ancestor so symlinked roots normalize identically.
func CanonicalPath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}

	var suffix []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
		cur = parent
	}
}
