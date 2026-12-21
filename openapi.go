package orbit

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"

	"github.com/NikitaBerezhnyj/orbit/internal/openapi"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
)

// DocBody is one documented request or response body: its content type and an example value.
// For JSON the Go type of Example gives the schema.
type DocBody struct {
	ContentType string
	Example     any
	Description string
	Headers     map[string]string
}

// DocParam describes a path or query parameter of a raw route; Type defaults to string.
type DocParam struct {
	Name, In, Description string
	Type                  reflect.Type
}

// Doc describes a raw route for the OpenAPI specification. Responses are keyed by status code.
type Doc struct {
	Summary   string
	Auth      bool
	Params    []DocParam
	Request   *DocBody
	Responses map[int]DocBody
}

func (d Doc) route(pattern string) openapi.Route {
	method, path := splitPattern(pattern)
	r := openapi.Route{Method: method, Path: path, Summary: d.Summary, Auth: d.Auth, Responses: map[int]openapi.Body{}}
	for _, p := range d.Params {
		t := p.Type
		if t == nil {
			t = reflect.TypeFor[string]()
		}
		r.Params = append(r.Params, openapi.Param{Name: p.Name, In: p.In, Description: p.Description, Type: t})
	}
	if d.Request != nil {
		r.Request = &openapi.Body{ContentType: d.Request.ContentType, Example: d.Request.Example}
	}
	for status, b := range d.Responses {
		r.Responses[status] = openapi.Body{ContentType: b.ContentType, Example: b.Example, Description: b.Description, Headers: b.Headers}
	}
	return r
}

// OpenAPI turns the generated specification at GET /api/openapi.json and the Swagger UI page at
// GET /api/docs on or off. Without a call they are on only when ENV is development.
func (a *App) OpenAPI(enabled bool) {
	a.openAPI = &enabled
}

func (a *App) openAPIEnabled() bool {
	if a.openAPI != nil {
		return *a.openAPI
	}
	return a.cfg.Env == "development"
}

func (a *App) serveOpenAPI(collections []*schema.Collection) {
	if !a.openAPIEnabled() {
		return
	}
	body, err := json.Marshal(openapi.Build(openapi.Input{Title: "Orbit API", Collections: collections, Routes: a.routes}))
	if err != nil {
		a.routeErrs = append(a.routeErrs, err)
		return
	}
	a.mux.HandleFunc("GET /api/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	a.mux.HandleFunc("GET /api/docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, swaggerPage)
	})
}

const swaggerPage = `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<title>Orbit API</title>
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
<div id="swagger-ui"></div>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
<script>SwaggerUIBundle({url: "/api/openapi.json", dom_id: "#swagger-ui"})</script>
</body>
</html>
`

