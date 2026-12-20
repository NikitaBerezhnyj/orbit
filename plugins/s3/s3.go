// Package s3 stores Orbit files in an S3-compatible bucket. Requests are signed with AWS Signature V4.
package s3

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
)

// Config selects the bucket. Endpoint defaults to https://s3.<Region>.amazonaws.com.
// PathStyle addresses the bucket as endpoint/bucket/key instead of bucket.endpoint/key;
// MinIO and most self-hosted stores need it.
type Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	PathStyle bool
}

// Plugin is an orbit.Storage backed by S3. Register it with app.Use.
type Plugin struct {
	cfg    Config
	base   *url.URL
	client *http.Client
}

var (
	_ orbit.Plugin  = (*Plugin)(nil)
	_ orbit.Storage = (*Plugin)(nil)
)

func New(cfg Config) *Plugin {
	return &Plugin{cfg: cfg, client: &http.Client{Timeout: 5 * time.Minute}}
}

func (p *Plugin) Install(app *orbit.App) error {
	if p.cfg.Bucket == "" || p.cfg.AccessKey == "" || p.cfg.SecretKey == "" {
		return errors.New("s3: Bucket, AccessKey and SecretKey are required")
	}
	if p.cfg.Region == "" {
		p.cfg.Region = "us-east-1"
	}
	endpoint := p.cfg.Endpoint
	if endpoint == "" {
		endpoint = "https://s3." + p.cfg.Region + ".amazonaws.com"
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("s3: invalid endpoint %q", endpoint)
	}
	p.base = u
	app.Storage(p)
	return nil
}

func (p *Plugin) request(ctx context.Context, method, key string, body io.Reader) (*http.Request, error) {
	if p.base == nil {
		return nil, errors.New("s3: plugin is not installed")
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return nil, fmt.Errorf("s3: invalid key %q", key)
		}
	}
	u := *p.base
	path := "/" + key
	if p.cfg.PathStyle {
		path = "/" + p.cfg.Bucket + path
	} else {
		u.Host = p.cfg.Bucket + "." + u.Host
	}
	u.Path = strings.TrimSuffix(p.base.Path, "/") + path
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	return req, nil
}

func (p *Plugin) do(req *http.Request, payloadHash string) (*http.Response, error) {
	sign(req, payloadHash, p.cfg.AccessKey, p.cfg.SecretKey, p.cfg.Region, time.Now())
	req.URL.RawPath = escape(req.URL.Path, true)
	return p.client.Do(req)
}

func (p *Plugin) Put(ctx context.Context, key string, r io.Reader, contentType string) error {
	body, size, sum, cleanup, err := prepare(r)
	if err != nil {
		return err
	}
	defer cleanup()
	req, err := p.request(ctx, http.MethodPut, key, body)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.GetBody = nil
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := p.do(req, sum)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return check(resp)
}

func (p *Plugin) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	req, err := p.request(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.do(req, emptyHash)
	if err != nil {
		return nil, err
	}
	if err := check(resp); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp.Body, nil
}

// Delete answers success for a key that is already gone: S3 itself does not tell the two apart.
func (p *Plugin) Delete(ctx context.Context, key string) error {
	req, err := p.request(ctx, http.MethodDelete, key, nil)
	if err != nil {
		return err
	}
	resp, err := p.do(req, emptyHash)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return check(resp)
}

// prepare hashes the body in one pass. A seekable reader is rewound; any other is spooled to a temporary file.
func prepare(r io.Reader) (body io.Reader, size int64, sum string, cleanup func(), err error) {
	cleanup = func() {}
	h := sha256.New()
	if rs, ok := r.(io.ReadSeeker); ok {
		start, err := rs.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, 0, "", cleanup, err
		}
		if size, err = io.Copy(h, rs); err != nil {
			return nil, 0, "", cleanup, err
		}
		if _, err = rs.Seek(start, io.SeekStart); err != nil {
			return nil, 0, "", cleanup, err
		}
		return io.NopCloser(rs), size, hex.EncodeToString(h.Sum(nil)), cleanup, nil
	}
	f, err := os.CreateTemp("", "orbit-s3-*")
	if err != nil {
		return nil, 0, "", cleanup, err
	}
	cleanup = func() { f.Close(); os.Remove(f.Name()) }
	if size, err = io.Copy(io.MultiWriter(f, h), r); err != nil {
		cleanup()
		return nil, 0, "", func() {}, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, 0, "", func() {}, err
	}
	return io.NopCloser(f), size, hex.EncodeToString(h.Sum(nil)), cleanup, nil
}

func check(resp *http.Response) error {
	if resp.StatusCode/100 == 2 {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return orbit.ErrFileNotFound
	}
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return fmt.Errorf("s3: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
}
