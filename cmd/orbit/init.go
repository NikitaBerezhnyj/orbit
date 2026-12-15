package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed templates/*
var templates embed.FS

var files = []struct {
	name, tmpl string
	mode       os.FileMode
}{
	{"go.mod", "gomod", 0o644},
	{"main.go", "main.go.tmpl", 0o644},
	{".env", "env", 0o600},
	{".env.example", "env.example", 0o644},
	{".gitignore", "gitignore", 0o644},
	{"Dockerfile", "Dockerfile", 0o644},
	{"docker-compose.yaml", "docker-compose.yaml", 0o644},
}

// scaffold writes a new Project for module into dir, creating dir if needed.
// With tidy it then runs `go mod tidy`.
func scaffold(dir, module string, tidy bool) error {
	if strings.ContainsAny(module, " \t\n\"") || module == "" {
		return fmt.Errorf("invalid module path %q", module)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return fmt.Errorf("%s already contains a go.mod", dir)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	data := map[string]string{"Module": module, "Secret": hex.EncodeToString(secret)}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists", path)
		}
	}
	for _, f := range files {
		t, err := template.ParseFS(templates, "templates/"+f.tmpl)
		if err != nil {
			return err
		}
		var sb strings.Builder
		if err := t.Execute(&sb, data); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(sb.String()), f.mode); err != nil {
			return err
		}
	}
	if !tidy {
		return nil
	}
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.New("project written, but `go mod tidy` failed: " + err.Error())
	}
	return nil
}
