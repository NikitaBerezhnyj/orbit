package openapi

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
)

func build(t *testing.T, in Input) object {
	t.Helper()
	b, err := json.Marshal(Build(in))
	if err != nil {
		t.Fatal(err)
	}
	var doc object
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func at(t *testing.T, v any, path ...string) any {
	t.Helper()
	for _, p := range path {
		m, ok := v.(object)
		if !ok {
			t.Fatalf("%v: not an object at %q", path, p)
		}
		if v, ok = m[p]; !ok {
			t.Fatalf("%v: missing %q", path, p)
		}
	}
	return v
}

func collections(t *testing.T) []*schema.Collection {
	t.Helper()
	mk := func(name string, f schema.Fields) *schema.Collection {
		c, err := schema.New(name, f)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	return []*schema.Collection{
		mk("users", schema.Fields{"email": schema.String().Required(), "password": schema.Password().Required()}),
		mk("posts", schema.Fields{
			"title":  schema.String().Required(),
			"views":  schema.Int(),
			"author": schema.Relation("users").Required(),
		}),
	}
}

func TestCollectionPathsAndSchemas(t *testing.T) {
	doc := build(t, Input{Title: "T", Collections: collections(t)})
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("version %v", doc["openapi"])
	}
	for _, p := range []string{"/api/collections/posts/records", "/api/collections/posts/records/{id}"} {
		at(t, doc, "paths", p)
	}
	list := at(t, doc, "paths", "/api/collections/posts/records", "get").(object)
	names := map[string]bool{}
	for _, p := range list["parameters"].([]any) {
		names[p.(object)["name"].(string)] = true
	}
	for _, n := range []string{"limit", "offset", "sort", "expand", "title", "views", "author"} {
		if !names[n] {
			t.Errorf("list parameter %q missing", n)
		}
	}
	posts := at(t, doc, "components", "schemas", "posts").(object)
	if !reflect.DeepEqual(posts["required"], []any{"id", "created_at", "updated_at", "author", "title"}) {
		t.Errorf("required %v", posts["required"])
	}
	props := posts["properties"].(object)
	if at(t, props, "views", "type") != "integer" || at(t, props, "author", "type") != "string" {
		t.Errorf("types %v", props)
	}
	if at(t, props, "expand", "properties", "author", "$ref") != "#/components/schemas/users" {
		t.Errorf("expand %v", props["expand"])
	}
	users := at(t, doc, "components", "schemas", "users", "properties").(object)
	if _, ok := users["password"]; ok {
		t.Error("password in the output schema")
	}
	if _, ok := at(t, doc, "components", "schemas", "users_create", "properties").(object)["password"]; !ok {
		t.Error("password missing from the create schema")
	}
	if _, ok := at(t, doc, "components", "schemas", "posts_update").(object)["required"]; ok {
		t.Error("update schema has required fields")
	}
	if at(t, doc, "components", "securitySchemes", "bearer", "scheme") != "bearer" {
		t.Error("no bearer scheme")
	}
}

func TestAuthPaths(t *testing.T) {
	doc := build(t, Input{Collections: collections(t)})
	for _, p := range []string{"register", "login", "refresh", "logout", "forgot-password", "reset-password", "request-verification", "verify", "change-password", "change-email", "confirm-email-change"} {
		at(t, doc, "paths", "/api/auth/"+p, "post")
	}
	at(t, doc, "paths", "/api/auth/me", "get", "security")
	ok := at(t, doc, "paths", "/api/auth/login", "post", "responses", "200", "content", "application/json", "schema", "properties")
	if at(t, ok, "user", "$ref") != "#/components/schemas/users" {
		t.Errorf("session %v", ok)
	}
}

type Author struct {
	Name string `json:"name"`
}

type Article struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Subtitle *string        `json:"subtitle"`
	Note     string         `json:"note,omitempty"`
	Tags     []string       `json:"tags"`
	At       time.Time      `json:"at"`
	Meta     map[string]int `json:"meta"`
	Author   Author         `json:"author"`
	Parent   *Article       `json:"parent,omitempty"`
	Hidden   string         `json:"-"`
	//lint:ignore U1000 unexported field must be skipped by the schema generator
	private  string
	Labels   map[string]string `json:"labels,omitempty"`
}

func TestTypedRoute(t *testing.T) {
	type in struct {
		ID    string `path:"id"`
		Page  int    `query:"page"`
		Title string `json:"title"`
		Skip  string
	}
	route := Route{
		Method: "POST", Path: "/api/articles/{id}", Summary: "Publish", Auth: true,
		Params:  []Param{{Name: "id", In: "path", Type: reflect.TypeFor[string]()}, {Name: "page", In: "query", Type: reflect.TypeFor[int]()}},
		Request: &Body{ContentType: "application/json", Type: reflect.TypeFor[in](), Tagged: true},
		Responses: map[int]Body{
			200: {ContentType: "application/json", Type: reflect.TypeFor[Article]()},
			302: {},
		},
	}
	doc := build(t, Input{Routes: []Route{route}})
	op := at(t, doc, "paths", "/api/articles/{id}", "post").(object)
	if op["summary"] != "Publish" {
		t.Errorf("summary %v", op["summary"])
	}
	if !reflect.DeepEqual(op["security"], []any{object{"bearer": []any{}}}) {
		t.Errorf("security %v", op["security"])
	}
	params := op["parameters"].([]any)
	if len(params) != 2 || params[0].(object)["required"] != true || params[1].(object)["in"] != "query" {
		t.Errorf("parameters %v", params)
	}
	body := at(t, op, "requestBody", "content", "application/json", "schema").(object)
	if !reflect.DeepEqual(body["required"], []any{"title"}) || len(body["properties"].(object)) != 1 {
		t.Errorf("request body %v", body)
	}
	if at(t, op, "responses", "302", "headers", "Location", "schema", "type") != "string" {
		t.Error("redirect has no Location")
	}
	if at(t, op, "responses", "200", "content", "application/json", "schema", "$ref") != "#/components/schemas/Article" {
		t.Error("response is not a reference")
	}
	art := at(t, doc, "components", "schemas", "Article").(object)
	props := art["properties"].(object)
	if len(props) != 10 {
		t.Errorf("properties %v", props)
	}
	if !reflect.DeepEqual(art["required"], []any{"id", "title", "tags", "at", "meta", "author"}) {
		t.Errorf("required %v", art["required"])
	}
	if at(t, props, "at", "format") != "date-time" || at(t, props, "tags", "items", "type") != "string" ||
		at(t, props, "meta", "additionalProperties", "type") != "integer" ||
		at(t, props, "author", "$ref") != "#/components/schemas/Author" ||
		at(t, props, "parent", "oneOf").([]any)[0].(object)["$ref"] != "#/components/schemas/Article" {
		t.Errorf("properties %v", props)
	}
}

func TestDocumentedRouteUsesExample(t *testing.T) {
	doc := build(t, Input{Routes: []Route{{
		Method: "POST", Path: "/hooks/{$}", Summary: "Webhook",
		Request: &Body{ContentType: "application/json", Example: Author{Name: "a"}},
		Responses: map[int]Body{
			200: {ContentType: "text/plain", Example: "ok"},
			204: {},
		},
	}}})
	op := at(t, doc, "paths", "/hooks/", "post")
	req := at(t, op, "requestBody", "content", "application/json").(object)
	if at(t, req, "schema", "$ref") != "#/components/schemas/Author" || at(t, req, "example", "name") != "a" {
		t.Errorf("request %v", req)
	}
	plain := at(t, op, "responses", "200", "content", "text/plain").(object)
	if at(t, plain, "schema", "type") != "string" || plain["example"] != "ok" {
		t.Errorf("response %v", plain)
	}
	if _, ok := at(t, op, "responses", "204").(object)["content"]; ok {
		t.Error("204 has content")
	}
}

func fileCollections(t *testing.T) []*schema.Collection {
	t.Helper()
	c, err := schema.New("docs", schema.Fields{"title": schema.String(), "scan": schema.File().Required()})
	if err != nil {
		t.Fatal(err)
	}
	return []*schema.Collection{c}
}

func TestFileFieldShapeAndMultipartBodies(t *testing.T) {
	doc := build(t, Input{Collections: fileCollections(t)})
	rec := at(t, doc, "components", "schemas", "docs", "properties", "scan", "properties").(object)
	if at(t, rec, "url", "type") != "string" || at(t, rec, "size", "type") != "integer" || rec["name"] == nil || rec["type"] == nil {
		t.Errorf("response shape %v", rec)
	}
	if at(t, doc, "components", "schemas", "docs", "required").([]any)[3] != "scan" {
		t.Error("required file missing from record")
	}
	if at(t, doc, "components", "schemas", "docs_create", "properties").(object)["scan"] != nil {
		t.Error("JSON body offers a file")
	}
	for _, name := range []string{"docs_create_form", "docs_update_form"} {
		if at(t, doc, "components", "schemas", name, "properties", "scan", "format") != "binary" ||
			at(t, doc, "components", "schemas", name, "properties", "title", "type") != "string" {
			t.Errorf("%s properties", name)
		}
	}
	if !reflect.DeepEqual(at(t, doc, "components", "schemas", "docs_create_form", "required"), []any{"scan"}) {
		t.Error("create form does not require the file")
	}
	post := at(t, doc, "paths", "/api/collections/docs/records", "post", "requestBody", "content").(object)
	patch := at(t, doc, "paths", "/api/collections/docs/records/{id}", "patch", "requestBody", "content").(object)
	if at(t, post, "multipart/form-data", "schema", "$ref") != "#/components/schemas/docs_create_form" ||
		at(t, patch, "multipart/form-data", "schema", "$ref") != "#/components/schemas/docs_update_form" || post["application/json"] == nil {
		t.Errorf("bodies %v %v", post, patch)
	}
}

func TestFilesEndpointOnlyWithFileFields(t *testing.T) {
	doc := build(t, Input{Collections: fileCollections(t)})
	op := at(t, doc, "paths", "/api/files/{collection}/{id}/{field}", "get").(object)
	if at(t, op, "responses", "200", "content", "application/octet-stream", "schema", "format") != "binary" || op["responses"].(object)["404"] == nil || len(op["parameters"].([]any)) != 4 {
		t.Errorf("files endpoint %v", op)
	}
	plain := build(t, Input{Collections: collections(t)})
	if at(t, plain, "paths").(object)["/api/files/{collection}/{id}/{field}"] != nil {
		t.Error("files endpoint without file fields")
	}
}

func TestUploadRouteIsMultipart(t *testing.T) {
	doc := build(t, Input{Routes: []Route{{Method: "POST", Path: "/import", Request: &Body{ContentType: "multipart/form-data", Form: []FormField{
		{Name: "file", File: true}, {Name: "count", Type: reflect.TypeFor[int]()}}}}}})
	props := at(t, doc, "paths", "/import", "post", "requestBody", "content", "multipart/form-data", "schema", "properties")
	if at(t, props, "file", "format") != "binary" || at(t, props, "count", "type") != "integer" {
		t.Errorf("multipart properties %v", props)
	}
}

func TestDownloadRouteIsBinary(t *testing.T) {
	doc := build(t, Input{Routes: []Route{{Method: "GET", Path: "/export", Responses: map[int]Body{
		200: {ContentType: "application/octet-stream", Binary: true}}}}})
	if at(t, doc, "paths", "/export", "get", "responses", "200", "content", "application/octet-stream", "schema", "format") != "binary" {
		t.Error("download is not binary")
	}
}

func TestRealtimePaths(t *testing.T) {
	doc := build(t, Input{Title: "T", Collections: collections(t)})
	stream := at(t, doc, "paths", "/api/realtime", "get").(object)
	names := map[string]bool{}
	for _, p := range stream["parameters"].([]any) {
		names[p.(object)["name"].(string)] = true
	}
	if !names["collections"] || !names["ticket"] {
		t.Errorf("stream parameters %v", names)
	}
	at(t, stream, "responses", "200", "content", "text/event-stream")
	ticket := at(t, doc, "paths", "/api/realtime/ticket", "post").(object)
	props := at(t, ticket, "responses", "200", "content", "application/json", "schema", "properties").(object)
	if props["ticket"] == nil || props["expires_in"] == nil {
		t.Errorf("ticket response %v", props)
	}
	at(t, ticket, "security")
}

func TestRouteParamDescriptionAndResponseHeaders(t *testing.T) {
	doc := build(t, Input{Title: "T", Routes: []Route{{
		Method: "GET", Path: "/x/{id}", Auth: true,
		Params:    []Param{{Name: "id", In: "path", Description: "the id", Type: reflect.TypeFor[string]()}},
		Responses: map[int]Body{302: {Description: "go away", Headers: map[string]string{"Set-Cookie": "binding"}}},
	}}})
	op := at(t, doc, "paths", "/x/{id}", "get")
	if at(t, op, "parameters").([]any)[0].(object)["description"] != "the id" {
		t.Errorf("parameter description lost: %v", op)
	}
	resp := at(t, op, "responses", "302")
	if at(t, resp, "description") != "go away" {
		t.Errorf("response description lost: %v", resp)
	}
	at(t, resp, "headers", "Location")
	at(t, resp, "headers", "Set-Cookie")
	at(t, op, "security")
}
