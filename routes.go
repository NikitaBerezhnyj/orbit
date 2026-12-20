package orbit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/openapi"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
)

// ValidationError maps field names to what is wrong with their input. A Route that returns one answers 400.
type ValidationError = schema.ValidationError

var (
	// ErrForbidden makes a Route answer 403.
	ErrForbidden = errors.New("orbit: forbidden")
	// ErrUnauthorized makes a Route answer 401.
	ErrUnauthorized = errors.New("orbit: unauthorized")
)

const (
	maxRouteBody  = 1 << 20
	maxUploadBody = 32 << 20
)

type routeConfig struct {
	summary string
	auth    bool
}

// RouteOption configures a Route.
type RouteOption func(*routeConfig)

// Summary sets the one-line description of a route in the specification.
func Summary(text string) RouteOption { return func(c *routeConfig) { c.summary = text } }

// RequireAuth makes a route answer 401 to anonymous callers and marks it as secured in the specification.
func RequireAuth() RouteOption { return func(c *routeConfig) { c.auth = true } }

type rawBody interface{ setBody([]byte) error }

// Raw as a field of a Route's In holds the whole request body: the unread bytes, for signature
// checks, and the body decoded as JSON into Value.
type Raw[T any] struct {
	Bytes []byte
	Value T
}

func (r *Raw[T]) setBody(b []byte) error {
	r.Bytes = b
	return json.Unmarshal(b, &r.Value)
}

type redirectError string

func (r redirectError) Error() string { return "orbit: redirect to " + string(r) }

// Redirect, returned as the error of a Route, answers 302 with the given location.
func Redirect(url string) error { return redirectError(url) }

type source int

const (
	fromJSON source = iota
	fromPath
	fromQuery
	fromHeader
	fromBody
	fromForm
)

// Upload as a field of a Route's In, tagged `form:"name"`, is a file part of a multipart request.
// Other fields tagged `form` are its text parts.
type Upload struct {
	Name string
	Size int64
	Type string

	header *multipart.FileHeader
}

// Open opens the uploaded file; it fails when the request had no such part.
func (u Upload) Open() (multipart.File, error) {
	if u.header == nil {
		return nil, errors.New("orbit: no file uploaded")
	}
	return u.header.Open()
}

// Download as the Out of a Route sends Reader as the response body, as an attachment named Name.
// A Reader that is an io.Closer is closed after the response.
type Download struct {
	Name        string
	ContentType string
	Reader      io.Reader
}

func (d Download) write(w http.ResponseWriter) error {
	if d.Reader == nil {
		return errors.New("download has no reader")
	}
	if c, ok := d.Reader.(io.Closer); ok {
		defer c.Close()
	}
	ct := d.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	var params map[string]string
	if d.Name != "" {
		params = map[string]string{"filename": d.Name}
	}
	disposition := mime.FormatMediaType("attachment", params)
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	io.Copy(w, d.Reader)
	return nil
}

type inField struct {
	index int
	src   source
	name  string
}

// Route registers a typed handler for a net/http method pattern such as "POST /api/posts/{id}/publish".
// Registration problems are reported by App.Start.
func Route[In, Out any](a *App, pattern string, fn func(*Ctx, In) (Out, error), opts ...RouteOption) {
	var cfg routeConfig
	for _, o := range opts {
		o(&cfg)
	}
	fields, err := inFields(reflect.TypeFor[In](), pattern)
	if err != nil {
		a.routeErrs = append(a.routeErrs, fmt.Errorf("orbit: route %q: %w", pattern, err))
		return
	}
	hasJSON := false
	for _, f := range fields {
		hasJSON = hasJSON || f.src == fromJSON
	}
	download := reflect.TypeFor[Out]() == reflect.TypeFor[Download]()
	h := func(w http.ResponseWriter, r *http.Request) {
		c := CtxFrom(r)
		if cfg.auth && (c == nil || c.User == nil) {
			routeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var in In
		if err := fillIn(reflect.ValueOf(&in).Elem(), fields, hasJSON, w, r); err != nil {
			routeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		out, err := fn(c, in)
		if err != nil {
			writeRouteError(w, r, err)
			return
		}
		if download {
			if err := any(out).(Download).write(w); err != nil {
				log.Printf("orbit: route %q: %v", pattern, err)
				routeError(w, http.StatusInternalServerError, "internal error")
			}
			return
		}
		body, err := json.Marshal(out)
		if err != nil {
			log.Printf("orbit: route %q: %v", pattern, err)
			routeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}
	if err := a.handle(pattern, http.HandlerFunc(h)); err != nil {
		a.routeErrs = append(a.routeErrs, fmt.Errorf("orbit: route %q: %w", pattern, err))
		return
	}
	a.routes = append(a.routes, routeSpec(pattern, cfg, fields, reflect.TypeFor[In](), reflect.TypeFor[Out](), download))
}

func rawValueType(t reflect.Type) reflect.Type {
	f, _ := t.FieldByName("Value")
	return f.Type
}

func splitPattern(pattern string) (method, path string) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return "", pattern
	}
	return method, strings.TrimSpace(path)
}

func routeSpec(pattern string, cfg routeConfig, fields []inField, in, out reflect.Type, download bool) openapi.Route {
	method, path := splitPattern(pattern)
	r := openapi.Route{Method: method, Path: path, Summary: cfg.summary, Auth: cfg.auth}
	for _, f := range fields {
		switch f.src {
		case fromForm:
			if r.Request == nil {
				r.Request = &openapi.Body{ContentType: "multipart/form-data", Form: []openapi.FormField{}}
			}
			ft := in.Field(f.index).Type
			r.Request.Form = append(r.Request.Form, openapi.FormField{Name: f.name, Type: ft, File: ft == reflect.TypeFor[Upload]()})
		case fromBody:
			r.Request = &openapi.Body{ContentType: "application/json", Type: rawValueType(in.Field(f.index).Type)}
		case fromJSON:
			if r.Request == nil {
				r.Request = &openapi.Body{ContentType: "application/json", Type: in, Tagged: true}
			}
		default:
			where := [...]string{fromPath: "path", fromQuery: "query", fromHeader: "header"}[f.src]
			r.Params = append(r.Params, openapi.Param{Name: f.name, In: where, Type: in.Field(f.index).Type})
		}
	}
	r.Responses = map[int]openapi.Body{http.StatusOK: {ContentType: "application/json", Type: out}, http.StatusFound: {}}
	if download {
		r.Responses[http.StatusOK] = openapi.Body{ContentType: "application/octet-stream", Binary: true}
	}
	errBody := openapi.Body{ContentType: "application/json", Type: reflect.TypeFor[map[string]string]()}
	if r.Request != nil || len(r.Params) > 0 {
		r.Responses[http.StatusBadRequest] = errBody
	}
	if cfg.auth {
		r.Responses[http.StatusUnauthorized] = errBody
	}
	return r
}

func (a *App) handle(pattern string, h http.Handler) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	a.mux.Handle(pattern, h)
	return nil
}

func inFields(t reflect.Type, pattern string) ([]inField, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("input type %s must be a struct", t)
	}
	var fields []inField
	paths := map[string]bool{}
	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		if reflect.PointerTo(sf.Type).Implements(reflect.TypeFor[rawBody]()) {
			fields = append(fields, inField{index: i, src: fromBody})
			continue
		}
		formName, _, _ := strings.Cut(sf.Tag.Get("form"), ",")
		if sf.Type == reflect.TypeFor[Upload]() {
			if formName == "" || formName == "-" {
				return nil, fmt.Errorf("field %s: Upload needs a `form` tag", sf.Name)
			}
			fields = append(fields, inField{i, fromForm, formName})
			continue
		}
		if formName != "" && formName != "-" {
			if !scalarKind(sf.Type) {
				return nil, fmt.Errorf("field %s: form tags need a string, number, bool or Upload", sf.Name)
			}
			fields = append(fields, inField{i, fromForm, formName})
			continue
		}
		for _, s := range []struct {
			tag string
			src source
		}{{"json", fromJSON}, {"path", fromPath}, {"query", fromQuery}, {"header", fromHeader}} {
			name, _, _ := strings.Cut(sf.Tag.Get(s.tag), ",")
			if name == "" || name == "-" {
				continue
			}
			if s.src != fromJSON && !scalarKind(sf.Type) {
				return nil, fmt.Errorf("field %s: %s tags need a string, number or bool", sf.Name, s.tag)
			}
			if s.src == fromPath {
				paths[name] = true
			}
			fields = append(fields, inField{i, s.src, name})
			break
		}
	}
	var hasForm, hasBody bool
	for _, f := range fields {
		hasForm = hasForm || f.src == fromForm
		hasBody = hasBody || f.src == fromJSON || f.src == fromBody
	}
	if hasForm && hasBody {
		return nil, fmt.Errorf("%s mixes `form` fields with a JSON body", t)
	}
	params := pathParams(pattern)
	for _, p := range params {
		if !paths[p] {
			return nil, fmt.Errorf("path parameter {%s} has no `path:%q` field in %s", p, p, t)
		}
	}
	for p := range paths {
		if !slices.Contains(params, p) {
			return nil, fmt.Errorf("field with `path:%q` has no {%s} in the pattern", p, p)
		}
	}
	return fields, nil
}

func pathParams(pattern string) []string {
	var out []string
	for rest := pattern; ; {
		_, after, ok := strings.Cut(rest, "{")
		if !ok {
			return out
		}
		name, rest2, ok := strings.Cut(after, "}")
		if !ok {
			return out
		}
		rest = rest2
		if name = strings.TrimSuffix(name, "..."); name != "$" && name != "" {
			out = append(out, name)
		}
	}
}

func scalarKind(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func fillIn(in reflect.Value, fields []inField, hasJSON bool, w http.ResponseWriter, r *http.Request) error {
	if anyForm(fields) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
		if err := r.ParseMultipartForm(maxRouteBody); err != nil {
			return errors.New("invalid multipart body")
		}
	}
	var body []byte
	needBody := hasJSON
	for _, f := range fields {
		needBody = needBody || f.src == fromBody
	}
	if needBody {
		var err error
		if body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxRouteBody)); err != nil {
			return errors.New("invalid body")
		}
	}
	var obj map[string]json.RawMessage
	if hasJSON {
		if len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, &obj); err != nil {
				return errors.New("invalid JSON body")
			}
		}
	}
	query := r.URL.Query()
	for _, f := range fields {
		fv := in.Field(f.index)
		switch f.src {
		case fromBody:
			if err := fv.Addr().Interface().(rawBody).setBody(body); err != nil {
				return errors.New("invalid JSON body")
			}
		case fromForm:
			if err := setForm(fv, f.name, r.MultipartForm); err != nil {
				return err
			}
		case fromJSON:
			if raw, ok := obj[f.name]; ok {
				if err := json.Unmarshal(raw, fv.Addr().Interface()); err != nil {
					return fmt.Errorf("invalid value for %s", f.name)
				}
			}
		default:
			var vals []string
			switch f.src {
			case fromPath:
				vals = []string{r.PathValue(f.name)}
			case fromQuery:
				vals = query[f.name]
			case fromHeader:
				vals = r.Header.Values(f.name)
			}
			if len(vals) == 0 {
				continue
			}
			if err := setScalar(fv, vals[0]); err != nil {
				return fmt.Errorf("invalid value for %s", f.name)
			}
		}
	}
	return nil
}

func anyForm(fields []inField) bool {
	for _, f := range fields {
		if f.src == fromForm {
			return true
		}
	}
	return false
}

func setForm(fv reflect.Value, name string, form *multipart.Form) error {
	if fv.Type() == reflect.TypeFor[Upload]() {
		if hs := form.File[name]; len(hs) > 0 {
			h := hs[0]
			u := Upload{Name: h.Filename, Size: h.Size, header: h}
			if f, err := h.Open(); err == nil {
				buf := make([]byte, 512)
				n, _ := io.ReadFull(f, buf)
				f.Close()
				u.Type = http.DetectContentType(buf[:n])
			}
			fv.Set(reflect.ValueOf(u))
		}
		return nil
	}
	if vals := form.Value[name]; len(vals) > 0 {
		if err := setScalar(fv, vals[0]); err != nil {
			return fmt.Errorf("invalid value for %s", name)
		}
	}
	return nil
}

func setScalar(v reflect.Value, s string) error {
	if v.Kind() == reflect.Pointer {
		v.Set(reflect.New(v.Type().Elem()))
		v = v.Elem()
	}
	var err error
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		var b bool
		if b, err = strconv.ParseBool(s); err == nil {
			v.SetBool(b)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		var n int64
		if n, err = strconv.ParseInt(s, 10, v.Type().Bits()); err == nil {
			v.SetInt(n)
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		var n uint64
		if n, err = strconv.ParseUint(s, 10, v.Type().Bits()); err == nil {
			v.SetUint(n)
		}
	default:
		var f float64
		if f, err = strconv.ParseFloat(s, v.Type().Bits()); err == nil {
			v.SetFloat(f)
		}
	}
	return err
}

func writeRouteError(w http.ResponseWriter, r *http.Request, err error) {
	var redirect redirectError
	var ve ValidationError
	switch {
	case errors.As(err, &redirect):
		http.Redirect(w, r, string(redirect), http.StatusFound)
	case errors.Is(err, ErrNotFound):
		routeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, ErrForbidden):
		routeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, ErrUnauthorized):
		routeError(w, http.StatusUnauthorized, "unauthorized")
	case errors.As(err, &ve):
		routeError(w, http.StatusBadRequest, ve.Error())
	default:
		log.Printf("orbit: %s %s: %v", r.Method, r.URL.Path, err)
		routeError(w, http.StatusInternalServerError, "internal error")
	}
}

func routeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
