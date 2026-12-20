package orbit

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func multipartRequest(t *testing.T, method, target string, text map[string]string, file, name, content string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range text {
		mw.WriteField(k, v)
	}
	if file != "" {
		fw, err := mw.CreateFormFile(file, name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(fw, content)
	}
	mw.Close()
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestRouteUploadReadsTextAndFileParts(t *testing.T) {
	type in struct {
		ID    string `path:"id"`
		Title string `form:"title"`
		Count int    `form:"count"`
		File  Upload `form:"file"`
		Other Upload `form:"other"`
	}
	type out struct {
		Title, Name, Type, Content string
		ID                         string
		Count                      int
		Size                       int64
		OtherName                  string
	}
	app := routeApp(t)
	Route(app, "POST /x/{id}", func(c *Ctx, in in) (out, error) {
		f, err := in.File.Open()
		if err != nil {
			return out{}, err
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		return out{in.Title, in.File.Name, in.File.Type, string(b), in.ID, in.Count, in.File.Size, in.Other.Name}, nil
	})
	h := serve(t, app)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, multipartRequest(t, "POST", "/x/7", map[string]string{"title": "hello", "count": "3"}, "file", "a.txt", "plain text"))
	want := `{"Title":"hello","Name":"a.txt","Type":"text/plain; charset=utf-8","Content":"plain text","ID":"7","Count":3,"Size":10,"OtherName":""}`
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, multipartRequest(t, "POST", "/x/7", map[string]string{"count": "many"}, "", "", ""))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad text value: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, multipartRequest(t, "POST", "/x/7", nil, "", "", ""))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("no file part: %d", rec.Code)
	}
	if code := call(h, "POST", "/x/7", `{"title":"x"}`, "Content-Type", "application/json").Code; code != http.StatusBadRequest {
		t.Errorf("JSON body to multipart route: %d", code)
	}
}

func TestRouteUploadRegistrationErrors(t *testing.T) {
	type noForm struct {
		File Upload
	}
	type mixed struct {
		File Upload `form:"file"`
		Name string `json:"name"`
	}
	type badForm struct {
		Tags []string `form:"tags"`
	}
	for name, register := range map[string]func(*App){
		"upload without form tag": func(a *App) {
			Route(a, "POST /x", func(*Ctx, noForm) (struct{}, error) { return struct{}{}, nil })
		},
		"json mixed with form": func(a *App) {
			Route(a, "POST /x", func(*Ctx, mixed) (struct{}, error) { return struct{}{}, nil })
		},
		"form on a slice": func(a *App) {
			Route(a, "POST /x", func(*Ctx, badForm) (struct{}, error) { return struct{}{}, nil })
		},
	} {
		app := routeApp(t)
		register(app)
		stop, err := app.Start(context.Background())
		if err == nil {
			stop()
			t.Errorf("%s: Start succeeded", name)
			continue
		}
		if !strings.Contains(err.Error(), "route") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type closeTracker struct {
	io.Reader
	closed bool
}

func (c *closeTracker) Close() error { c.closed = true; return nil }

func TestRouteDownloadSendsHeadersAndClosesReader(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		src := &closeTracker{Reader: strings.NewReader("a,b\n1,2\n")}
		app := routeApp(t)
		Route(app, method+" /export", func(*Ctx, struct{}) (Download, error) {
			return Download{Name: "report \"1\".csv", ContentType: "text/csv", Reader: src}, nil
		})
		h := serve(t, app)
		rec := call(h, method, "/export", "")
		if rec.Code != 200 || rec.Body.String() != "a,b\n1,2\n" {
			t.Errorf("%s: %d %q", method, rec.Code, rec.Body)
		}
		hd := rec.Header()
		if hd.Get("Content-Type") != "text/csv" || hd.Get("X-Content-Type-Options") != "nosniff" ||
			hd.Get("Content-Disposition") != `attachment; filename="report \"1\".csv"` {
			t.Errorf("%s: headers %v", method, hd)
		}
		if !src.closed {
			t.Errorf("%s: reader not closed", method)
		}
	}
}

func TestRouteDownloadErrorAndDefaults(t *testing.T) {
	app := routeApp(t)
	Route(app, "GET /fail", func(*Ctx, struct{}) (Download, error) { return Download{}, ErrNotFound })
	Route(app, "GET /plain", func(*Ctx, struct{}) (Download, error) {
		return Download{Reader: strings.NewReader("x")}, nil
	})
	Route(app, "GET /nil", func(*Ctx, struct{}) (Download, error) { return Download{}, nil })
	h := serve(t, app)
	if code := call(h, "GET", "/fail", "").Code; code != http.StatusNotFound {
		t.Errorf("error: %d", code)
	}
	rec := call(h, "GET", "/plain", "")
	if rec.Header().Get("Content-Type") != "application/octet-stream" || rec.Header().Get("Content-Disposition") != "attachment" {
		t.Errorf("defaults: %v", rec.Header())
	}
	if code := call(h, "GET", "/nil", "").Code; code != http.StatusInternalServerError {
		t.Errorf("nil reader: %d", code)
	}
}
