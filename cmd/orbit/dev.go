package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/dev"
)

type childProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (c *childProcess) Stop() {
	if c.cmd.Process.Signal(os.Interrupt) != nil {
		c.cmd.Process.Kill()
	}
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		c.cmd.Process.Kill()
		<-c.done
	}
}

func devProject(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return errors.New("not in a Go module: run `orbit init <module>` first or cd into your project")
	}
	d := &dev.Dev{
		Dir:      dir,
		Debounce: 300 * time.Millisecond,
		Log:      os.Stderr,
		Build: func(ctx context.Context) error {
			cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath(), ".")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("%s", out)
			}
			return nil
		},
		Start: func(context.Context) (dev.Process, error) {
			cmd := exec.Command("."+string(filepath.Separator)+binPath(), "serve")
			cmd.Dir = dir
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Start(); err != nil {
				return nil, err
			}
			c := &childProcess{cmd: cmd, done: make(chan struct{})}
			go func() { cmd.Wait(); close(c.done) }()
			return c, nil
		},
	}
	return d.Run(ctx)
}
