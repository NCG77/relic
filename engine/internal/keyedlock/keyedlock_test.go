package keyedlock

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocker_SerializesIdenticalKeys(t *testing.T) {
	t.Parallel()

	var locker Locker
	const workers = 8
	const iters = 25

	var (
		active    atomic.Int32
		maxActive atomic.Int32
		counter   int
		wg        sync.WaitGroup
	)

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iters {
				unlock := locker.Lock("same-key")
				cur := active.Add(1)
				for {
					prev := maxActive.Load()
					if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
						break
					}
				}
				counter++
				active.Add(-1)
				unlock()
			}
		}()
	}

	wg.Wait()

	if maxActive.Load() != 1 {
		t.Fatalf("max concurrent holders for identical key = %d, want 1", maxActive.Load())
	}
	if counter != workers*iters {
		t.Fatalf("counter = %d, want %d", counter, workers*iters)
	}
	if got := locker.Len(); got != 0 {
		t.Fatalf("locker.Len() = %d after unlock, want 0", got)
	}
}

func TestLocker_AllowsParallelDistinctKeys(t *testing.T) {
	t.Parallel()

	var locker Locker
	enteredA := make(chan struct{})
	enteredB := make(chan struct{})
	release := make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		unlock := locker.Lock("key-a")
		defer unlock()
		close(enteredA)
		<-release
	}()

	go func() {
		defer wg.Done()
		unlock := locker.Lock("key-b")
		defer unlock()
		close(enteredB)
		<-release
	}()

	deadline := time.After(2 * time.Second)
	for _, ch := range []chan struct{}{enteredA, enteredB} {
		select {
		case <-ch:
		case <-deadline:
			close(release)
			wg.Wait()
			t.Fatal("distinct keys failed to execute concurrently")
		}
	}

	if got := locker.Len(); got != 2 {
		close(release)
		wg.Wait()
		t.Fatalf("locker.Len() while both keys held = %d, want 2", got)
	}

	close(release)
	wg.Wait()

	if got := locker.Len(); got != 0 {
		t.Fatalf("locker.Len() after unlock = %d, want 0", got)
	}
}

func TestLocker_CleanupAndIdempotentUnlock(t *testing.T) {
	t.Parallel()

	var locker Locker
	unlock := locker.Lock("ephemeral")
	if got := locker.Len(); got != 1 {
		t.Fatalf("locker.Len() while locked = %d, want 1", got)
	}

	unlock()
	unlock() // calling unlock twice must be a safe no-op

	if got := locker.Len(); got != 0 {
		t.Fatalf("locker.Len() after unlock = %d, want 0", got)
	}
}

func TestLocker_LockPathCanonicalizesSymlinks(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if gotReal, gotLink := CanonicalPath(realDir), CanonicalPath(linkDir); gotReal != gotLink {
		t.Fatalf("CanonicalPath mismatch: real=%q link=%q", gotReal, gotLink)
	}

	// Non-existent nested child under symlink must normalize to the same path as under realDir.
	missingReal := filepath.Join(realDir, "nested", "future")
	missingLink := filepath.Join(linkDir, "nested", "future")
	if gotReal, gotLink := CanonicalPath(missingReal), CanonicalPath(missingLink); gotReal != gotLink {
		t.Fatalf("CanonicalPath mismatch for missing child: real=%q link=%q", gotReal, gotLink)
	}

	var locker Locker
	unlock := locker.LockPath(realDir)

	acquired := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		u := locker.LockPath(linkDir)
		close(acquired)
		u()
	}()

	select {
	case <-acquired:
		t.Fatal("symlink path acquired lock while real path still held it")
	case <-time.After(50 * time.Millisecond):
	}

	unlock()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("symlink path did not acquire lock after real path unlocked")
	}

	if got := locker.Len(); got != 0 {
		t.Fatalf("locker.Len() = %d after unlock, want 0", got)
	}
}
