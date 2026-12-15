package store_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

var ctx = context.Background()

func each(t *testing.T, fn func(t *testing.T, s *Store)) {
	t.Helper()
	storetest.Each(t, func(t *testing.T, s *Store) {
		d := s.Dialect()
		err := s.Exec(ctx, `CREATE TABLE posts (id TEXT PRIMARY KEY, title TEXT, views `+d.TypeSQL(Integer)+`, score `+d.TypeSQL(Real)+`, published `+d.TypeSQL(Bool)+`, created_at TEXT)`)
		if err != nil {
			t.Fatal(err)
		}
		for i, title := range []string{"a", "b", "c", "d", "e"} {
			err := s.Insert(ctx, "posts", Record{"id": title, "title": title, "views": int64(i * 10), "score": float64(i) / 2, "published": i%2 == 0})
			if err != nil {
				t.Fatal(err)
			}
		}
		fn(t, s)
	})
}

func ids(t *testing.T, s *Store, q Query) []string {
	t.Helper()
	recs, err := s.Select(ctx, "posts", q)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range recs {
		out = append(out, r.String("id"))
	}
	return out
}

func TestOperators(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		tests := []struct {
			name string
			f    Filter
			want []string
		}{
			{"nil", nil, []string{"a", "b", "c", "d", "e"}},
			{"all", All(), []string{"a", "b", "c", "d", "e"}},
			{"none", None(), nil},
			{"eq", Eq("title", "b"), []string{"b"}},
			{"ne", Ne("title", "b"), []string{"a", "c", "d", "e"}},
			{"gt", Gt("views", 20), []string{"d", "e"}},
			{"gte", Gte("views", 20), []string{"c", "d", "e"}},
			{"lt", Lt("views", 20), []string{"a", "b"}},
			{"lte", Lte("views", 20), []string{"a", "b", "c"}},
			{"in", In("title", "a", "e", "zzz"), []string{"a", "e"}},
			{"in empty", In("title"), nil},
			{"and", And(Gt("views", 0), Lt("views", 40)), []string{"b", "c", "d"}},
			{"and empty", And(), []string{"a", "b", "c", "d", "e"}},
			{"or", Or(Eq("title", "a"), Eq("title", "e")), []string{"a", "e"}},
			{"or empty", Or(), nil},
			{"nested", And(Or(Eq("title", "a"), Eq("title", "b"), Eq("title", "c")), Eq("published", true)), []string{"a", "c"}},
			{"deep", Or(And(Eq("title", "a"), Or(None(), All())), And(Gt("views", 20), Ne("title", "e"))), []string{"a", "d"}},
			{"bool", Eq("published", true), []string{"a", "c", "e"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if got := ids(t, s, Query{Filter: tt.f}); !slices.Equal(got, tt.want) {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			})
		}
	})
}

func TestNullComparison(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		if err := s.Insert(ctx, "posts", Record{"id": "n"}); err != nil {
			t.Fatal(err)
		}
		if got := ids(t, s, Query{Filter: Eq("title", nil)}); !slices.Equal(got, []string{"n"}) {
			t.Fatalf("got %v", got)
		}
		if got := ids(t, s, Query{Filter: Ne("title", nil)}); len(got) != 5 {
			t.Fatalf("got %v", got)
		}
	})
}

func TestSortAndPagination(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		cases := []struct {
			name string
			q    Query
			want []string
		}{
			{"asc", Query{Sort: []string{"views"}}, []string{"a", "b", "c", "d", "e"}},
			{"desc", Query{Sort: []string{"-views"}}, []string{"e", "d", "c", "b", "a"}},
			{"multi", Query{Sort: []string{"published", "-views"}}, []string{"d", "b", "e", "c", "a"}},
			{"limit", Query{Sort: []string{"views"}, Limit: 2}, []string{"a", "b"}},
			{"offset", Query{Sort: []string{"views"}, Limit: 2, Offset: 2}, []string{"c", "d"}},
			{"offset only", Query{Sort: []string{"views"}, Offset: 3}, []string{"d", "e"}},
			{"past end", Query{Sort: []string{"views"}, Limit: 2, Offset: 9}, nil},
			{"filter+page", Query{Filter: Eq("published", true), Sort: []string{"-views"}, Limit: 2, Offset: 1}, []string{"c", "a"}},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				if got := ids(t, s, tt.q); !slices.Equal(got, tt.want) {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			})
		}
	})
}

func TestUpdateDeleteCount(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		n, err := s.Update(ctx, "posts", Gte("views", 20), Record{"title": "x", "published": false})
		if err != nil || n != 3 {
			t.Fatalf("update: n=%d err=%v", n, err)
		}
		if c, _ := s.Count(ctx, "posts", Eq("title", "x")); c != 3 {
			t.Fatalf("count = %d", c)
		}
		n, err = s.Delete(ctx, "posts", Eq("title", "x"))
		if err != nil || n != 3 {
			t.Fatalf("delete: n=%d err=%v", n, err)
		}
		if c, _ := s.Count(ctx, "posts", nil); c != 2 {
			t.Fatalf("count = %d", c)
		}
		if _, err := s.Update(ctx, "posts", All(), Record{}); err == nil {
			t.Fatal("empty update must fail")
		}
	})
}

func TestRecordGetters(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		if _, err := s.Update(ctx, "posts", Eq("id", "a"), Record{"created_at": when.Format(time.RFC3339Nano)}); err != nil {
			t.Fatal(err)
		}
		recs, err := s.Select(ctx, "posts", Query{Filter: Eq("id", "a")})
		if err != nil || len(recs) != 1 {
			t.Fatal(err, recs)
		}
		r := recs[0]
		if r.String("title") != "a" || r.Int("views") != 0 || r.Float("score") != 0 || !r.Bool("published") || !r.Time("created_at").Equal(when) {
			t.Fatalf("bad getters: %v", r)
		}
		if r.String("missing") != "" || r.Int("missing") != 0 || r.Bool("missing") || !r.Time("missing").IsZero() {
			t.Fatal("missing keys must give zero values")
		}
	})
}

func TestInjection(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		const evil = `title" OR 1=1 --`
		if _, err := s.Select(ctx, "posts", Query{Filter: Eq(evil, "a")}); err == nil {
			t.Fatal("field name injection accepted")
		}
		if _, err := s.Select(ctx, "posts", Query{Sort: []string{evil}}); err == nil {
			t.Fatal("sort injection accepted")
		}
		if _, err := s.Select(ctx, "posts; DROP TABLE posts", Query{}); err == nil {
			t.Fatal("table injection accepted")
		}
		if err := s.Insert(ctx, "posts", Record{evil: "x"}); err == nil {
			t.Fatal("insert column injection accepted")
		}
		if _, err := s.Count(ctx, "posts", And(Eq("title", "a"), Or(In(evil, 1)))); err == nil {
			t.Fatal("nested injection accepted")
		}

		for _, v := range []string{`' OR '1'='1`, `a'; DROP TABLE posts; --`} {
			if got := ids(t, s, Query{Filter: Eq("title", v)}); got != nil {
				t.Fatalf("value %q matched %v", v, got)
			}
		}
		if got := ids(t, s, Query{Filter: In("title", `a' OR '1'='1`)}); got != nil {
			t.Fatalf("got %v", got)
		}
		if c, err := s.Count(ctx, "posts", nil); err != nil || c != 5 {
			t.Fatalf("table damaged: %d %v", c, err)
		}
	})
}

func TestOpenFileSettings(t *testing.T) {
	s, err := Open("sqlite:" + filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var mode string
	var fk, busy int
	s.Raw().QueryRow("PRAGMA journal_mode").Scan(&mode)
	s.Raw().QueryRow("PRAGMA foreign_keys").Scan(&fk)
	s.Raw().QueryRow("PRAGMA busy_timeout").Scan(&busy)
	if mode != "wal" || fk != 1 || busy != 5000 {
		t.Fatalf("mode=%s fk=%d busy=%d", mode, fk, busy)
	}
}

func TestOpenURL(t *testing.T) {
	for _, tc := range []struct {
		url     string
		wantErr string
	}{
		{"sqlite::memory:", ""},
		{"sqlite:" + filepath.Join(t.TempDir(), "x.db"), ""},
		{"sqlite:", "needs a path"},
		{"", "unsupported DB_URL"},
		{"./orbit.db", "unsupported DB_URL"},
		{":memory:", "unsupported DB_URL"},
		{"mysql://u:secret@h/db", "sqlite:<path>"},
		{"postgres://u:secret@127.0.0.1:1/db?connect_timeout=2", "failed to connect"},
		{"postgresql://u:secret@127.0.0.1:1/db?connect_timeout=2", "failed to connect"},
	} {
		s, err := Open(tc.url)
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("Open(%q): %v", tc.url, err)
				continue
			}
			s.Close()
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "secret") {
			t.Errorf("Open(%q) error = %v, want %q", tc.url, err, tc.wantErr)
		}
	}
}

func TestClassify(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *Store) {
		for _, q := range []string{
			`CREATE TABLE parents (id TEXT PRIMARY KEY, code TEXT UNIQUE)`,
			`CREATE TABLE children (id TEXT PRIMARY KEY, parent_id TEXT REFERENCES parents(id))`,
		} {
			if err := s.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Insert(ctx, "parents", Record{"id": "p", "code": "x"}); err != nil {
			t.Fatal(err)
		}
		if err := s.Insert(ctx, "parents", Record{"id": "q", "code": "x"}); s.Classify(err) != ErrUnique {
			t.Errorf("duplicate: kind %v, err %v", s.Classify(err), err)
		}
		if err := s.Insert(ctx, "children", Record{"id": "c", "parent_id": "nope"}); s.Classify(err) != ErrForeignKey {
			t.Errorf("dangling reference: kind %v, err %v", s.Classify(err), err)
		}
		if err := s.Exec(ctx, "SELECT * FROM missing"); err == nil || s.Classify(err) != ErrOther {
			t.Errorf("other: kind %v, err %v", s.Classify(err), err)
		}
	})
}

func TestRebindSkipsQuotedText(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *Store) {
		if err := s.Exec(ctx, `CREATE TABLE notes (id TEXT PRIMARY KEY, "why?" TEXT)`); err != nil {
			t.Fatal(err)
		}
		if err := s.Insert(ctx, "notes", Record{"id": "a", "why?": "x"}); err == nil {
			t.Fatal("invalid identifier accepted")
		}
		if err := s.Exec(ctx, `INSERT INTO notes (id, "why?") VALUES (?, 'what? it''s ?')`, "a"); err != nil {
			t.Fatal(err)
		}
		rows, err := s.Rows(ctx, `SELECT "why?" FROM notes WHERE id = ? AND 'x?' = 'x?'`, "a")
		if err != nil || len(rows) != 1 || rows[0].String("why?") != "what? it's ?" {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
	})
}

func TestRecordGettersAcceptDriverTypes(t *testing.T) {
	r := Record{"i": int32(3), "f": float32(1.5), "b": int32(1), "t": true}
	if r.Int("i") != 3 || r.Float("f") != 1.5 || !r.Bool("b") || !r.Bool("t") || r.Float("i") != 3 {
		t.Fatalf("bad getters: %v", r)
	}
}
