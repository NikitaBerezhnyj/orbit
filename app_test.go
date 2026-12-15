package orbit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestHealth(t *testing.T) {
	app, err := newApp(config{Port: "0", DBPath: ":memory:", JWTSecret: testSecret, Env: "development"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Fatalf("body %s", got)
	}
}

func TestHandle(t *testing.T) {
	app, _ := newApp(config{JWTSecret: testSecret})
	app.HandleFunc("GET /x", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestJWTSecretValidation(t *testing.T) {
	for _, secret := range []string{"", "short"} {
		if _, err := newApp(config{JWTSecret: secret}); err == nil {
			t.Fatalf("secret %q accepted", secret)
		}
	}
}

func TestCollectionPanicsOnInvalidDeclaration(t *testing.T) {
	a, err := newApp(config{Port: "0", DBPath: ":memory:", JWTSecret: strings.Repeat("s", 32)})
	if err != nil {
		t.Fatal(err)
	}
	a.Collection("posts", Fields{"title": String().Required()})
	for name, fn := range map[string]func(){
		"duplicate": func() { a.Collection("posts", Fields{}) },
		"bad name":  func() { a.Collection("Bad", Fields{}) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			fn()
		}()
	}
}
