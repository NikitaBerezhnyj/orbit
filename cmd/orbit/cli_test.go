package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

func TestInitAndStart(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "app")
	if err := scaffold(dir, "example.com/app", false); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".env", ".env.example", ".gitignore", "Dockerfile", "docker-compose.yaml", "main.go"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yaml"))
	if !strings.Contains(string(compose), "profiles: [postgres]") || !strings.Contains(string(compose), "pg_isready") {
		t.Errorf("compose has no postgres profile: %s", compose)
	}
	example, _ := os.ReadFile(filepath.Join(dir, ".env.example"))
	if !strings.Contains(string(example), "DB_URL=sqlite:") || !strings.Contains(string(example), "DB_URL=postgres://") {
		t.Errorf(".env.example lacks both DB_URL forms: %s", example)
	}
	env, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if !strings.Contains(string(env), "JWT_SECRET=") || strings.Contains(string(env), "JWT_SECRET=\n") {
		t.Fatalf("no generated secret: %s", env)
	}

	mod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	mod = append(mod, "\nrequire github.com/NikitaBerezhnyj/orbit v0.0.0\n\nreplace github.com/NikitaBerezhnyj/orbit => "+filepath.ToSlash(repo)+"\n"...)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), mod, 0o644); err != nil {
		t.Fatal(err)
	}
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = dir
	tidy.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("tidy: %v\n%s", err, out)
	}

	port := freePort(t)
	t.Setenv("PORT", port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runProject(ctx, dir, []string{"serve"}) }()

	deadline := time.Now().Add(2 * time.Minute)
	for {
		resp, err := http.Get("http://127.0.0.1:" + port + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("health: %d", resp.StatusCode)
			}
			break
		}
		select {
		case err := <-done:
			t.Fatalf("project exited early: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not come up")
		}
		time.Sleep(200 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("child did not stop")
	}
}

func TestOutsideModule(t *testing.T) {
	err := runProject(context.Background(), t.TempDir(), []string{"serve"})
	if err == nil || !strings.Contains(err.Error(), "not in a Go module") {
		t.Fatalf("got %v", err)
	}
}

func TestInitRefusesExistingProject(t *testing.T) {
	dir := t.TempDir()
	if err := scaffold(dir, "example.com/a", false); err != nil {
		t.Fatal(err)
	}
	if err := scaffold(dir, "example.com/a", false); err == nil {
		t.Fatal("expected error")
	}
}
