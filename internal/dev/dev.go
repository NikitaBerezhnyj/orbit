// Package dev watches a Project and keeps a freshly built process running.
package dev

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Process is a running Project; Stop shuts it down gracefully and waits.
type Process interface{ Stop() }

type Dev struct {
	Dir      string
	Debounce time.Duration
	// Build compiles the Project; the returned error text is printed as the compiler output.
	Build func(ctx context.Context) error
	Start func(ctx context.Context) (Process, error)
	Log   io.Writer
}

func (d *Dev) logf(format string, args ...any) {
	fmt.Fprintf(d.Log, "orbit: "+format+"\n", args...)
}

// Run builds and starts the Project, then rebuilds on change until ctx is cancelled.
func (d *Dev) Run(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	if err := d.watchTree(w, d.Dir); err != nil {
		return err
	}

	var proc Process
	defer func() {
		if proc != nil {
			proc.Stop()
		}
	}()
	rebuild := func(reason string) {
		d.logf("%s, rebuilding", reason)
		if err := d.Build(ctx); err != nil {
			fmt.Fprintln(d.Log, err)
			if proc != nil {
				d.logf("build failed, keeping the previous process running")
			} else {
				d.logf("build failed, waiting for changes")
			}
			return
		}
		if proc != nil {
			proc.Stop()
			proc = nil
		}
		p, err := d.Start(ctx)
		if err != nil {
			d.logf("start failed: %v", err)
			return
		}
		proc = p
		d.logf("restarted")
	}

	rebuild("starting")
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	var changed string
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			if ev.Has(fsnotify.Create) {
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() {
					d.watchTree(w, ev.Name)
				}
			}
			if relevant(ev.Name) {
				changed = filepath.Base(ev.Name)
				timer.Reset(d.Debounce)
			}
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			d.logf("watch error: %v", err)
		case <-timer.C:
			rebuild(changed + " changed")
		}
	}
}

// watchTree adds root and its non-ignored subdirectories; a file root is a no-op.
func (d *Dev) watchTree(w *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		if path != d.Dir && ignoredDir(e.Name()) {
			return filepath.SkipDir
		}
		return w.Add(path)
	})
}

func ignoredDir(name string) bool {
	return name == "node_modules" || strings.HasPrefix(name, ".")
}

func relevant(path string) bool {
	switch name := filepath.Base(path); {
	case name == "go.mod" || name == ".env":
		return true
	default:
		return filepath.Ext(name) == ".go" && !strings.HasPrefix(name, ".")
	}
}
