package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, s Storage, key string) string {
	t.Helper()
	r, err := s.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("get %q: %v", key, err)
	}
	defer r.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

func TestLocalPutGetDelete(t *testing.T) {
	ctx := context.Background()
	s := NewLocal(filepath.Join(t.TempDir(), "files"))
	if err := s.Put(ctx, "posts/1/cover.txt", strings.NewReader("hello"), "text/plain"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s, "posts/1/cover.txt"); got != "hello" {
		t.Fatalf("got %q", got)
	}
	if err := s.Put(ctx, "posts/1/cover.txt", strings.NewReader("new"), ""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s, "posts/1/cover.txt"); got != "new" {
		t.Fatalf("overwrite: got %q", got)
	}
	if err := s.Delete(ctx, "posts/1/cover.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "posts/1/cover.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
}

func TestLocalMissingKey(t *testing.T) {
	ctx := context.Background()
	s := NewLocal(t.TempDir())
	if _, err := s.Get(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if err := s.Delete(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete: %v", err)
	}
}

func TestLocalRejectsKeysOutsideDirectory(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	dir := filepath.Join(parent, "files")
	s := NewLocal(dir)
	for _, key := range []string{"", "../escape", "a/../../escape", "/abs", "a//b", "./a", "a/.", "..\\escape", "C:evil", "a\x00b"} {
		if err := s.Put(ctx, key, strings.NewReader("x"), ""); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("put %q: %v", key, err)
		}
		if _, err := s.Get(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("get %q: %v", key, err)
		}
		if err := s.Delete(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("delete %q: %v", key, err)
		}
	}
	if _, err := os.Stat(filepath.Join(parent, "escape")); err == nil {
		t.Fatal("a file was written outside the directory")
	}
}

func TestLocalSymlinkCannotLeave(t *testing.T) {
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644)
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks not available:", err)
	}
	if _, err := NewLocal(dir).Get(context.Background(), "link/secret"); err == nil {
		t.Fatal("read through a symlink out of the directory")
	}
}
