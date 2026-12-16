package orbit

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func transferApp(t *testing.T, dbURL string) *App {
	t.Helper()
	app, err := newApp(config{Port: "0", DBURL: dbURL, JWTSecret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	app.Collection("posts", Fields{"title": String().Required(), "author_id": Relation("users").Required(), "parent_id": Relation("posts"), "live": Bool(), "score": Float()})
	app.Collection("comments", Fields{"post_id": Relation("posts").Required(), "n": Int()})
	return app
}

func seed(t *testing.T, dbURL string) {
	t.Helper()
	app := transferApp(t, dbURL)
	if err := app.migrate(nil, nil, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	at := "2024-01-01T00:00:00Z"
	rows := []struct {
		table string
		rec   store.Record
	}{
		{"users", store.Record{"id": "u1", "email": "a@x.io", "password": "h", "role_id": "user", "verified": true, "created_at": at, "updated_at": at}},
		{"posts", store.Record{"id": "p1", "title": "root", "author_id": "u1", "live": true, "created_at": "2024-01-02T00:00:00Z", "updated_at": at}},
		{"posts", store.Record{"id": "p2", "title": "child", "author_id": "u1", "parent_id": "p1", "live": false, "score": 1.5, "created_at": "2024-01-01T00:00:00Z", "updated_at": at}},
		{"comments", store.Record{"id": "c1", "post_id": "p1", "n": 7, "created_at": at, "updated_at": at}},
	}
	for _, r := range rows {
		if err := s.Insert(ctx, r.table, r.rec); err != nil {
			t.Fatal(err)
		}
	}
}

func dump(t *testing.T, dbURL string) map[string][]store.Record {
	t.Helper()
	s, err := store.Open(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	out := map[string][]store.Record{}
	for _, table := range []string{"users", "posts", "comments"} {
		rows, err := s.Select(context.Background(), table, store.Query{Sort: []string{"id"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			r["live"], r["verified"] = r.Bool("live"), r.Bool("verified")
		}
		out[table] = rows
	}
	return out
}

func equalDumps(t *testing.T, a, b map[string][]store.Record) {
	t.Helper()
	for table, rows := range a {
		if len(rows) != len(b[table]) {
			t.Fatalf("%s: %d rows vs %d", table, len(rows), len(b[table]))
		}
		for i, r := range rows {
			for k, v := range r {
				if k == "live" && table != "posts" || k == "verified" && table != "users" {
					continue
				}
				if w := b[table][i][k]; w != v && !(v == nil && w == nil) && !(k == "score" && v == nil) {
					t.Fatalf("%s[%d].%s: %v vs %v", table, i, k, v, w)
				}
			}
		}
	}
}

func TestTransferSQLite(t *testing.T) {
	dir := t.TempDir()
	src, dst := "sqlite:"+dir+"/a.db", "sqlite:"+dir+"/b.db"
	seed(t, src)
	var out bytes.Buffer
	if err := transferApp(t, src).transfer(context.Background(), []string{"--to", dst}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"users: 1", "posts: 2", "comments: 1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
	equalDumps(t, dump(t, src), dump(t, dst))

	err := transferApp(t, src).transfer(context.Background(), []string{"--to", dst}, &out)
	if err == nil || !strings.Contains(err.Error(), "already holds data") {
		t.Fatalf("populated target: %v", err)
	}
}

func TestTransferSameDatabase(t *testing.T) {
	url := "sqlite:" + t.TempDir() + "/a.db"
	err := transferApp(t, url).transfer(context.Background(), []string{"--to", url}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "same database") {
		t.Fatalf("got %v", err)
	}
}

func TestTransferRollsBack(t *testing.T) {
	dir := t.TempDir()
	src, dst := "sqlite:"+dir+"/a.db", "sqlite:"+dir+"/b.db"
	seed(t, src)
	s, err := store.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := s.Raw().Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	conn.ExecContext(context.Background(), "PRAGMA foreign_keys = OFF")
	if _, err := conn.ExecContext(context.Background(), "UPDATE posts SET author_id = 'ghost' WHERE id = 'p2'"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	s.Close()

	if err := transferApp(t, src).transfer(context.Background(), []string{"--to", dst}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected failure")
	}
	d, err := store.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	n, err := d.Count(context.Background(), "users", nil)
	if err != nil || n != 0 {
		t.Fatalf("users after failure: %d, %v", n, err)
	}
}

func TestTransferBetweenDatabases(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, pg string) {
		dir := t.TempDir()
		lite := "sqlite:" + dir + "/a.db"
		if strings.HasPrefix(pg, "sqlite:") {
			t.Skip("covered by TestTransferSQLite")
		}
		seed(t, lite)
		if err := transferApp(t, lite).transfer(context.Background(), []string{"--to", pg}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		equalDumps(t, dump(t, lite), dump(t, pg))
		back := "sqlite:" + dir + "/b.db"
		if err := transferApp(t, pg).transfer(context.Background(), []string{"--to", back}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		equalDumps(t, dump(t, pg), dump(t, back))
	})
}
