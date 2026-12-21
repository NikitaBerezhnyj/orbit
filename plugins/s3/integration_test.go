package s3

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
)

func s3Config(t *testing.T) Config {
	t.Helper()
	endpoint := os.Getenv("ORBIT_TEST_S3_ENDPOINT")
	access := os.Getenv("ORBIT_TEST_S3_ACCESS_KEY")
	secret := os.Getenv("ORBIT_TEST_S3_SECRET_KEY")
	if endpoint == "" || access == "" || secret == "" {
		if os.Getenv("ORBIT_REQUIRE_S3") == "1" {
			t.Fatal("ORBIT_TEST_S3_ENDPOINT, ORBIT_TEST_S3_ACCESS_KEY and ORBIT_TEST_S3_SECRET_KEY are required")
		}
		t.Skip("ORBIT_TEST_S3_* is not set")
	}
	cfg := Config{Endpoint: endpoint, Bucket: "orbit-test", AccessKey: access, SecretKey: secret, PathStyle: true}
	req, err := http.NewRequest(http.MethodPut, strings.TrimSuffix(endpoint, "/")+"/"+cfg.Bucket, nil)
	if err != nil {
		t.Fatal(err)
	}
	sign(req, emptyHash, access, secret, "us-east-1", time.Now())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusConflict {
		t.Fatalf("create bucket: %s", resp.Status)
	}
	return cfg
}

func TestS3FileField(t *testing.T) {
	cfg := s3Config(t)
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("DB_URL", "sqlite::memory:")
	app, err := orbit.New()
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	app.Use(New(cfg))
	app.Collection("docs", orbit.Fields{"file": orbit.File()})
	app.CreateRule("docs", func(*orbit.Ctx) bool { return true })
	app.ReadRule("docs", func(*orbit.Ctx) orbit.Filter { return orbit.Allow() })
	app.DeleteRule("docs", func(*orbit.Ctx) orbit.Filter { return orbit.Allow() })
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	serve := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		return rec
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	w, _ := mw.CreateFormFile("file", "hello world.txt")
	w.Write([]byte("hello minio"))
	mw.Close()
	req := httptest.NewRequest("POST", "/api/collections/docs/records", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := serve(req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var created map[string]any
	json.Unmarshal(rec.Body.Bytes(), &created)
	id, _ := created["id"].(string)
	prefix := "docs/" + id + "/"
	if got := listKeys(t, cfg, prefix); !strings.Contains(got, "<Key>"+prefix) {
		t.Fatalf("object missing from the bucket: %s", got)
	}

	rec = serve(httptest.NewRequest("GET", "/api/files/docs/"+id+"/file", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "hello minio" {
		t.Fatalf("read: %d %q", rec.Code, rec.Body)
	}

	if rec = serve(httptest.NewRequest("DELETE", "/api/collections/docs/records/"+id, nil)); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if got := listKeys(t, cfg, prefix); strings.Contains(got, "<Key>") {
		t.Fatalf("object still in the bucket after delete: %s", got)
	}
}

func listKeys(t *testing.T, cfg Config, prefix string) string {
	t.Helper()
	u := strings.TrimSuffix(cfg.Endpoint, "/") + "/" + cfg.Bucket + "?list-type=2&prefix=" + url.QueryEscape(prefix)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	sign(req, emptyHash, cfg.AccessKey, cfg.SecretKey, "us-east-1", time.Now())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %s %s", resp.Status, b)
	}
	return string(b)
}
