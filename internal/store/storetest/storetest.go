// Package storetest runs a test against every database that is available.
package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Each runs fn on an in-memory SQLite store and, when ORBIT_TEST_PG_URL is set,
// on PostgreSQL in a throwaway schema. With ORBIT_REQUIRE_PG=1 a missing
// PostgreSQL fails the test instead of skipping it.
func Each(t *testing.T, fn func(t *testing.T, s *store.Store)) {
	t.Helper()
	EachURL(t, func(t *testing.T, dbURL string) {
		s, err := store.Open(dbURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		fn(t, s)
	})
}

// EachURL is Each for tests that open the database themselves from a DB_URL.
func EachURL(t *testing.T, fn func(t *testing.T, dbURL string)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { fn(t, "sqlite::memory:") })
	t.Run("postgres", func(t *testing.T) {
		base := os.Getenv("ORBIT_TEST_PG_URL")
		if base == "" {
			if os.Getenv("ORBIT_REQUIRE_PG") == "1" {
				t.Fatal("ORBIT_REQUIRE_PG=1 but ORBIT_TEST_PG_URL is not set")
			}
			t.Skip("ORBIT_TEST_PG_URL is not set")
		}
		fn(t, postgresURL(t, base))
	})
}

func postgresURL(t *testing.T, base string) string {
	t.Helper()
	admin, err := store.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 6)
	rand.Read(suffix)
	schema := "orbit_test_" + hex.EncodeToString(suffix)
	ctx := context.Background()
	if err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
