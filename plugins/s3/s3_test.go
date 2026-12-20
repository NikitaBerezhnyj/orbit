package s3

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/NikitaBerezhnyj/orbit"
)

type fakeS3 struct {
	mu      sync.Mutex
	objects map[string]string
	types   map[string]string
	hosts   []string
	fail    bool
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hosts = append(f.hosts, r.Host)
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AK/") || r.Header.Get("X-Amz-Date") == "" {
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	if f.fail {
		http.Error(w, "<Error><Code>InternalError</Code></Error>", http.StatusInternalServerError)
		return
	}
	switch r.Method {
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		if sum := r.Header.Get("X-Amz-Content-Sha256"); sum != hexSHA256(string(b)) {
			http.Error(w, "bad payload hash", http.StatusBadRequest)
			return
		}
		f.objects[r.URL.Path] = string(b)
		f.types[r.URL.Path] = r.Header.Get("Content-Type")
	case http.MethodGet:
		b, ok := f.objects[r.URL.Path]
		if !ok {
			http.Error(w, "<Error><Code>NoSuchKey</Code></Error>", http.StatusNotFound)
			return
		}
		io.WriteString(w, b)
	case http.MethodDelete:
		delete(f.objects, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}
}

func setup(t *testing.T, pathStyle bool) (*Plugin, *fakeS3) {
	t.Helper()
	fake := &fakeS3{objects: map[string]string{}, types: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	p := New(Config{Endpoint: srv.URL, Bucket: "files", AccessKey: "AK", SecretKey: "SK", PathStyle: pathStyle})
	if err := p.Install(newApp(t)); err != nil {
		t.Fatal(err)
	}
	addr := srv.Listener.Addr().String()
	p.client.Transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	return p, fake
}

func read(t *testing.T, p *Plugin, key string) string {
	t.Helper()
	rc, err := p.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return string(b)
}

type plainReader struct{ r io.Reader }

func (p plainReader) Read(b []byte) (int, error) { return p.r.Read(b) }

func TestPutGetDeletePathStyle(t *testing.T) {
	p, fake := setup(t, true)
	ctx := context.Background()

	if err := p.Put(ctx, "posts/1/my file.txt", strings.NewReader("hello"), "text/plain"); err != nil {
		t.Fatal(err)
	}
	if got := fake.objects["/files/posts/1/my file.txt"]; got != "hello" {
		t.Fatalf("stored %q (objects %v)", got, fake.objects)
	}
	if fake.types["/files/posts/1/my file.txt"] != "text/plain" {
		t.Fatal("content type lost")
	}
	if got := read(t, p, "posts/1/my file.txt"); got != "hello" {
		t.Fatalf("got %q", got)
	}

	if err := p.Put(ctx, "stream.bin", plainReader{strings.NewReader("not seekable")}, ""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, p, "stream.bin"); got != "not seekable" {
		t.Fatalf("got %q", got)
	}

	if err := p.Delete(ctx, "stream.bin"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(ctx, "stream.bin"); !errors.Is(err, orbit.ErrFileNotFound) {
		t.Fatalf("got %v, want ErrFileNotFound", err)
	}
}

func TestVirtualHostedAddressing(t *testing.T) {
	p, fake := setup(t, false)
	if err := p.Put(context.Background(), "a.txt", strings.NewReader("x"), ""); err != nil {
		t.Fatal(err)
	}
	if fake.objects["/a.txt"] != "x" {
		t.Fatalf("objects %v", fake.objects)
	}
	if !strings.HasPrefix(fake.hosts[0], "files.") {
		t.Fatalf("host %q does not start with the bucket", fake.hosts[0])
	}
}

func TestMissingKey(t *testing.T) {
	p, _ := setup(t, true)
	if _, err := p.Get(context.Background(), "nope"); !errors.Is(err, orbit.ErrFileNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestFailedRequest(t *testing.T) {
	p, fake := setup(t, true)
	fake.fail = true
	ctx := context.Background()
	err := p.Put(ctx, "a", strings.NewReader("x"), "")
	if err == nil || errors.Is(err, orbit.ErrFileNotFound) || !strings.Contains(err.Error(), "InternalError") {
		t.Fatalf("Put: %v", err)
	}
	if _, err := p.Get(ctx, "a"); err == nil || errors.Is(err, orbit.ErrFileNotFound) {
		t.Fatalf("Get: %v", err)
	}
	if err := p.Delete(ctx, "a"); err == nil {
		t.Fatal("Delete: want error")
	}
}

func TestInvalidKeyAndConfig(t *testing.T) {
	p, _ := setup(t, true)
	if _, err := p.Get(context.Background(), "../x"); err == nil {
		t.Fatal("want error for ..")
	}
	if err := New(Config{Bucket: "b"}).Install(newApp(t)); err == nil {
		t.Fatal("want error for missing credentials")
	}
}

func newApp(t *testing.T) *orbit.App {
	t.Helper()
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	app, err := orbit.New()
	if err != nil {
		t.Fatal(err)
	}
	return app
}
