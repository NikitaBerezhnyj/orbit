package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// runProject builds the Project in dir and runs the binary with args, wired to the terminal.
// Cancelling ctx interrupts the child.
func runProject(ctx context.Context, dir string, args []string) error {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return errors.New("not in a Go module: run `orbit init <module>` first or cd into your project")
	}
	bin := binPath()
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = dir
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("build failed: %w", err)
	}
	app := exec.CommandContext(ctx, "."+string(filepath.Separator)+bin, args...)
	app.Dir = dir
	app.Stdin, app.Stdout, app.Stderr = os.Stdin, os.Stdout, os.Stderr
	app.Cancel = func() error {
		if err := app.Process.Signal(os.Interrupt); err != nil {
			return app.Process.Kill()
		}
		return nil
	}
	err := app.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &exitError{exit.ExitCode()}
	}
	return err
}

func binPath() string {
	bin := filepath.Join(".orbit", "app")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	return bin
}
