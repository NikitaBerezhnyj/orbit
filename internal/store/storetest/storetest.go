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
	t.Run("sqlite", func(t *testing.T) {
		s, err := store.Open("sqlite::memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		fn(t, s)
	})
	t.Run("postgres", func(t *testing.T) {
		base := os.Getenv("ORBIT_TEST_PG_URL")
		if base == "" {
			if os.Getenv("ORBIT_REQUIRE_PG") == "1" {
				t.Fatal("ORBIT_REQUIRE_PG=1 but ORBIT_TEST_PG_URL is not set")
			}
			t.Skip("ORBIT_TEST_PG_URL is not set")
		}
		fn(t, postgres(t, base))
	})
}

func postgres(t *testing.T, base string) *store.Store {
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
	s, err := store.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
