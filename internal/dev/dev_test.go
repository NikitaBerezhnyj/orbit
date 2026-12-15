package dev

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeProc struct {
	mu      sync.Mutex
	stopped bool
}

func (p *fakeProc) Stop() { p.mu.Lock(); p.stopped = true; p.mu.Unlock() }
func (p *fakeProc) isStopped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopped
}

type harness struct {
	dir    string
	mu     sync.Mutex
	builds int
	failed bool
	procs  []*fakeProc
	log    bytes.Buffer
	notify chan struct{}
}

func (h *harness) state() (builds int, procs []*fakeProc) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.builds, append([]*fakeProc(nil), h.procs...)
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{dir: t.TempDir(), notify: make(chan struct{}, 32)}
	d := &Dev{
		Dir:      h.dir,
		Debounce: 50 * time.Millisecond,
		Log:      &syncWriter{h: h},
		Build: func(context.Context) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.builds++
			if h.failed {
				return errors.New("main.go:1: syntax error")
			}
			return nil
		},
		Start: func(context.Context) (Process, error) {
			p := &fakeProc{}
			h.mu.Lock()
			h.procs = append(h.procs, p)
			h.mu.Unlock()
			return p, nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	h.waitFor(t, func() bool { b, _ := h.state(); return b == 1 })
	return h
}

type syncWriter struct{ h *harness }

func (w *syncWriter) Write(b []byte) (int, error) {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	return w.h.log.Write(b)
}

func (h *harness) waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *harness) write(t *testing.T, rel, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChangeTriggersOneRebuildAfterDebounce(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 5; i++ {
		h.write(t, "main.go", "package main // "+string(rune('a'+i)))
		time.Sleep(10 * time.Millisecond)
	}
	h.waitFor(t, func() bool { b, _ := h.state(); return b == 2 })
	time.Sleep(300 * time.Millisecond)
	builds, procs := h.state()
	if builds != 2 || len(procs) != 2 {
		t.Fatalf("builds=%d procs=%d, want 2 and 2", builds, len(procs))
	}
	if !procs[0].isStopped() || procs[1].isStopped() {
		t.Fatal("old process must be stopped and the new one running")
	}
}

func TestIrrelevantFilesAreIgnored(t *testing.T) {
	h := newHarness(t)
	h.write(t, "notes.txt", "x")
	time.Sleep(300 * time.Millisecond)
	if b, _ := h.state(); b != 1 {
		t.Fatalf("builds=%d, want 1", b)
	}
}

func TestFailingBuildKeepsOldProcess(t *testing.T) {
	h := newHarness(t)
	h.mu.Lock()
	h.failed = true
	h.mu.Unlock()
	h.write(t, "main.go", "broken")
	h.waitFor(t, func() bool { b, _ := h.state(); return b == 2 })
	time.Sleep(100 * time.Millisecond)
	_, procs := h.state()
	if len(procs) != 1 || procs[0].isStopped() {
		t.Fatal("previous process must keep running after a failed build")
	}
	h.mu.Lock()
	out := h.log.String()
	h.mu.Unlock()
	if !bytes.Contains([]byte(out), []byte("syntax error")) {
		t.Fatalf("compiler output missing from log: %q", out)
	}
}

func TestNewSubdirectoryIsWatched(t *testing.T) {
	h := newHarness(t)
	if err := os.Mkdir(filepath.Join(h.dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	h.write(t, filepath.Join("pkg", "a.go"), "package pkg")
	h.waitFor(t, func() bool { b, _ := h.state(); return b >= 2 })
}

func TestIgnoredDirectoriesAreNotWatched(t *testing.T) {
	h := newHarness(t)
	for _, d := range []string{".orbit", "node_modules"} {
		os.Mkdir(filepath.Join(h.dir, d), 0o755)
	}
	time.Sleep(200 * time.Millisecond)
	h.write(t, filepath.Join(".orbit", "a.go"), "package x")
	h.write(t, filepath.Join("node_modules", "a.go"), "package x")
	time.Sleep(300 * time.Millisecond)
	if b, _ := h.state(); b != 1 {
		t.Fatalf("builds=%d, want 1", b)
	}
}
