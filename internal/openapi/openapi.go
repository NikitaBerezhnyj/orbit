// Package openapi builds the OpenAPI 3.1 document of an app from its collections, the auth
// endpoints and the documented routes.
package openapi

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
)

// Body is one request or response body. Its schema comes from Type, or from the Go type of
// Example when Type is nil. Tagged marks a struct read the way a typed route reads its input.
type Body struct {
	ContentType string
	Example     any
	Type        reflect.Type
	Tagged      bool
	Form        []FormField
	Binary      bool
	Description string
	Headers     map[string]string
}

// FormField is one part of a multipart/form-data body; File marks a binary part.
type FormField struct {
	Name string
	Type reflect.Type
	File bool
}

// Param is a path, query or header parameter of a route.
type Param struct {
	Name, In    string
	Description string
	Type        reflect.Type
}

// Route is a documented handler.
type Route struct {
	Method, Path, Summary string
	Auth                  bool
	Params                []Param
	Request               *Body
	Responses             map[int]Body
}

// Input is everything the document is built from. Collections should include the users collection.
type Input struct {
	Title       string
	Collections []*schema.Collection
	Routes      []Route
}

const usersName = "users"

func isJSON(contentType string) bool {
	return contentType == "application/json" || strings.HasSuffix(contentType, "+json")
}

// Build returns the OpenAPI document, ready to be marshaled as JSON.
func Build(in Input) map[string]any {
	g := newTypes()
	g.taken["error"] = true
	paths := object{}
	add := func(path, method string, op object) {
		item, _ := paths[path].(object)
		if item == nil {
			item = object{}
			paths[path] = item
		}
		item[strings.ToLower(method)] = op
	}
	for _, c := range in.Collections {
		for _, suffix := range []string{"", "_create", "_update", "_create_form", "_update_form"} {
			g.taken[c.Name+suffix] = true
		}
	}
	cols := map[string]*schema.Collection{}
	for _, c := range in.Collections {
		cols[c.Name] = c
	}
	hasFiles := false
	for _, c := range in.Collections {
		g.collection(c, cols)
		collectionPaths(c, add)
		hasFiles = hasFiles || slices.ContainsFunc(sortedFields(c), func(n string) bool { return c.Fields[n].Kind() == "file" })
	}
	if hasFiles {
		filesPath(add)
	}
	healthPaths(add)
	authPaths(add)
	realtimePaths(add)
	for _, r := range in.Routes {
		if r.Method == "" {
			continue
		}
		add(openAPIPath(r.Path), r.Method, g.routeOperation(r))
	}
	g.components["error"] = object{"type": "object", "properties": object{"error": object{"type": "string"}}, "required": []string{"error"}}
	return object{
		"openapi": "3.1.0",
		"info":    object{"title": in.Title, "version": "1.0.0"},
		"paths":   paths,
		"components": object{
			"schemas":         g.components,
			"securitySchemes": object{"bearer": object{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}},
		},
	}
}

func openAPIPath(p string) string {
	return strings.NewReplacer("{$}", "", "...}", "}").Replace(p)
}

func ref(name string) object { return object{"$ref": "#/components/schemas/" + name} }

func (g *types) collection(c *schema.Collection, cols map[string]*schema.Collection) {
	out := object{"id": object{"type": "string"}, "created_at": object{"type": "string", "format": "date-time"}, "updated_at": object{"type": "string", "format": "date-time"}}
	create, update, form := object{}, object{}, object{}
	var files []string
	required := []string{"id", "created_at", "updated_at"}
	var createRequired, relations []string
	for _, name := range sortedFields(c) {
		f := c.Fields[name]
		s := fieldSchema(f.Kind())
		if target, ok := c.RelationTarget(name); ok {
			s["description"] = "id of a record of " + target
			relations = append(relations, name)
		}
		if f.Kind() == "file" {
			files = append(files, name)
			out[name] = fileShape
			form[name] = binary
			if f.IsRequired() {
				required = append(required, name)
			}
			continue
		}
		create[name], update[name], form[name] = s, s, s
		if f.Kind() == "password" {
			continue
		}
		out[name] = s
		if f.IsRequired() {
			required = append(required, name)
		}
	}
	var formRequired []string
	for _, name := range sortedFields(c) {
		if c.Fields[name].IsRequired() {
			formRequired = append(formRequired, name)
			if c.Fields[name].Kind() == "file" {
				continue
			}
			createRequired = append(createRequired, name)
		}
	}
	if len(relations) > 0 {
		expand := object{}
		for _, name := range relations {
			target, _ := c.RelationTarget(name)
			if _, ok := cols[target]; ok {
				expand[name] = ref(target)
			}
		}
		out["expand"] = object{"type": "object", "description": "records loaded with ?expand", "properties": expand}
	}
	g.components[c.Name] = object{"type": "object", "properties": out, "required": required}
	createSchema := object{"type": "object", "properties": create}
	if len(createRequired) > 0 {
		createSchema["required"] = createRequired
	}
	g.components[c.Name+"_create"] = createSchema
	g.components[c.Name+"_update"] = object{"type": "object", "properties": update}
	if len(files) > 0 {
		g.components[c.Name+"_create_form"] = formSchema(form, formRequired)
		g.components[c.Name+"_update_form"] = formSchema(form, nil)
	}
}

var (
	binary    = object{"type": "string", "format": "binary"}
	fileShape = object{"type": "object", "description": "download it from url", "required": []string{"name", "size", "type", "url"}, "properties": object{
		"name": object{"type": "string"}, "size": object{"type": "integer"}, "type": object{"type": "string"}, "url": object{"type": "string"}}}
)

func formSchema(props object, required []string) object {
	s := object{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func sortedFields(c *schema.Collection) []string {
	names := make([]string, 0, len(c.Fields))
	for n := range c.Fields {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func fieldSchema(kind string) object {
	switch kind {
	case "int":
		return object{"type": "integer"}
	case "float":
		return object{"type": "number"}
	case "bool":
		return object{"type": "boolean"}
	case "time":
		return object{"type": "string", "format": "date-time"}
	}
	return object{"type": "string"}
}

func jsonContent(s object) object { return object{"application/json": object{"schema": s}} }

func response(desc string, s object) object {
	r := object{"description": desc}
	if s != nil {
		r["content"] = jsonContent(s)
	}
	return r
}

func errorResponse(desc string) object { return response(desc, ref("error")) }

func param(name, in, desc string, s object) object {
	p := object{"name": name, "in": in, "schema": s}
	if desc != "" {
		p["description"] = desc
	}
	if in == "path" {
		p["required"] = true
	}
	return p
}

// collectionPaths describes the records API of c. Rules are not described, so the bearer token is optional.
func collectionPaths(c *schema.Collection, add func(path, method string, op object)) {
	base := "/api/collections/" + c.Name + "/records"
	optionalAuth := []any{object{}, object{"bearer": []any{}}}
	tags := []string{c.Name}
	id := param("id", "path", "", object{"type": "string"})
	params := []any{
		param("limit", "query", "page size, 30 by default", object{"type": "integer", "minimum": 1, "maximum": 200}),
		param("offset", "query", "", object{"type": "integer", "minimum": 0}),
		param("sort", "query", "comma-separated fields, a leading - sorts descending", object{"type": "string"}),
	}
	var relations []string
	for _, name := range sortedFields(c) {
		if c.IsRelation(name) {
			relations = append(relations, name)
		}
		if !c.IsPassword(name) {
			params = append(params, param(name, "query", "equals filter", fieldSchema(c.Fields[name].Kind())))
		}
	}
	expand := []any{}
	if len(relations) > 0 {
		expand = append(expand, param("expand", "query", "relation fields to load, comma-separated: "+strings.Join(relations, ", "), object{"type": "string"}))
	}
	hasFiles := false
	for _, name := range sortedFields(c) {
		hasFiles = hasFiles || c.Fields[name].Kind() == "file"
	}
	op := func(summary string, params []any, request object, responses object) object {
		o := object{"summary": summary, "tags": tags, "security": optionalAuth, "responses": responses}
		if len(params) > 0 {
			o["parameters"] = params
		}
		if request != nil {
			content := jsonContent(request)
			if hasFiles {
				content["multipart/form-data"] = object{"schema": ref(strings.TrimPrefix(request["$ref"].(string), "#/components/schemas/") + "_form")}
			}
			o["requestBody"] = object{"required": true, "content": content}
		}
		return o
	}
	add(base, "GET", op("List "+c.Name, append(params, expand...), nil, object{
		"200": response("a page of records", object{"type": "object", "required": []string{"items", "total"}, "properties": object{
			"items": object{"type": "array", "items": ref(c.Name)}, "total": object{"type": "integer"}}}),
		"400": errorResponse("invalid query"), "401": errorResponse("sign-in required"), "403": errorResponse("forbidden"),
	}))
	add(base, "POST", op("Create a record of "+c.Name, nil, ref(c.Name+"_create"), object{
		"201": response("the created record", ref(c.Name)),
		"400": errorResponse("invalid input"), "401": errorResponse("sign-in required"), "403": errorResponse("forbidden"), "409": errorResponse("a unique value already exists"),
	}))
	one := append([]any{id}, expand...)
	add(base+"/{id}", "GET", op("Get a record of "+c.Name, one, nil, object{
		"200": response("the record", ref(c.Name)),
		"400": errorResponse("invalid query"), "401": errorResponse("sign-in required"), "403": errorResponse("forbidden"), "404": errorResponse("not found"),
	}))
	add(base+"/{id}", "PATCH", op("Update a record of "+c.Name, []any{id}, ref(c.Name+"_update"), object{
		"200": response("the updated record", ref(c.Name)),
		"400": errorResponse("invalid input"), "401": errorResponse("sign-in required"), "403": errorResponse("forbidden"), "404": errorResponse("not found"), "409": errorResponse("a unique value already exists"),
	}))
	add(base+"/{id}", "DELETE", op("Delete a record of "+c.Name, []any{id}, nil, object{
		"204": object{"description": "deleted"},
		"401": errorResponse("sign-in required"), "403": errorResponse("forbidden"), "404": errorResponse("not found"), "409": errorResponse("other records still reference this record"),
	}))
}

func filesPath(add func(path, method string, op object)) {
	add("/api/files/{collection}/{id}/{field}", "GET", object{
		"summary":  "Download a file of a record, under the record's read rule",
		"tags":     []string{"files"},
		"security": []any{object{}, object{"bearer": []any{}}},
		"parameters": []any{
			param("collection", "path", "", object{"type": "string"}),
			param("id", "path", "", object{"type": "string"}),
			param("field", "path", "", object{"type": "string"}),
			param("inline", "query", "1 shows the file in the browser unless it is HTML or SVG", object{"type": "string"}),
		},
		"responses": object{
			"200": object{"description": "the file", "content": object{"application/octet-stream": object{"schema": binary}}},
			"404": errorResponse("not found"),
		},
	})
}

func healthPaths(add func(path, method string, op object)) {
	status := func(v string) object {
		return response("status", object{"type": "object", "required": []string{"status"}, "properties": object{"status": object{"type": "string", "enum": []string{v}}}})
	}
	add("/health", "GET", object{
		"summary":   "Liveness check: the process answers",
		"tags":      []string{"health"},
		"responses": object{"200": status("ok")},
	})
	add("/ready", "GET", object{
		"summary":   "Readiness check: the database answers a ping within 2 seconds",
		"tags":      []string{"health"},
		"responses": object{"200": status("ok"), "503": status("unavailable")},
	})
}

func realtimePaths(add func(path, method string, op object)) {
	event := object{"type": "object", "required": []string{"collection", "record"}, "properties": object{
		"collection": object{"type": "string"},
		"record":     object{"type": "object", "description": "the record; a delete event carries only its id"}}}
	add("/api/realtime", "GET", object{
		"summary":     "Stream create, update and delete events as Server-Sent Events, under the read rules of the collections",
		"description": "Each message is `event: create|update|delete` with the JSON event as data. Sign in with the bearer token or a ticket. The stream ends when the session ends or the access token expires.",
		"tags":        []string{"realtime"},
		"security":    []any{object{}, object{"bearer": []any{}}},
		"parameters": []any{
			param("collections", "query", "comma-separated collection names", object{"type": "string"}),
			param("ticket", "query", "a ticket from POST /api/realtime/ticket, used instead of the Authorization header", object{"type": "string"}),
		},
		"responses": object{
			"200": object{"description": "the event stream", "content": object{"text/event-stream": object{"schema": object{"type": "string"}, "itemSchema": event}}},
			"400": errorResponse("unknown collection"), "401": errorResponse("invalid token or ticket"), "403": errorResponse("forbidden"),
		},
	})
	add("/api/realtime/ticket", "POST", object{
		"summary":     "Issue a one-use ticket for the realtime stream, for clients that cannot send headers",
		"description": "The ticket is valid for 30 seconds and bound to the caller's session.",
		"tags":        []string{"realtime"},
		"security":    []any{object{"bearer": []any{}}},
		"responses": object{
			"200": response("the ticket", object{"type": "object", "required": []string{"ticket", "expires_in"}, "properties": object{
				"ticket": object{"type": "string"}, "expires_in": object{"type": "integer", "description": "seconds"}}}),
			"401": errorResponse("sign-in required"), "429": errorResponse("too many tickets"),
		},
	})
}

func authPaths(add func(path, method string, op object)) {
	str := object{"type": "string"}
	body := func(required []string, props object) object {
		return object{"type": "object", "required": required, "properties": props}
	}
	session := object{"type": "object", "required": []string{"access_token", "refresh_token", "user"}, "properties": object{
		"access_token": str, "refresh_token": str, "user": ref(usersName)}}
	message := object{"type": "object", "properties": object{"message": str}}
	op := func(summary string, request, ok object, status string, secured bool, extra object) object {
		responses := object{status: response("ok", ok), "429": errorResponse("too many requests")}
		if ok == nil {
			responses[status] = object{"description": "ok"}
		}
		for k, v := range extra {
			responses[k] = v
		}
		o := object{"summary": summary, "tags": []string{"auth"}, "responses": responses}
		if request != nil {
			o["requestBody"] = object{"required": true, "content": jsonContent(request)}
		}
		if secured {
			o["security"] = []any{object{"bearer": []any{}}}
		}
		return o
	}
	bad, unauthorized := object{"400": errorResponse("invalid input")}, object{"401": errorResponse("invalid credentials")}
	credentials := body([]string{"email", "password"}, object{"email": str, "password": str})
	refresh := body([]string{"refresh_token"}, object{"refresh_token": str})
	add("/api/auth/register", "POST", op("Register a user", credentials, session, "201", false, bad))
	add("/api/auth/login", "POST", op("Sign in", credentials, session, "200", false, unauthorized))
	add("/api/auth/refresh", "POST", op("Exchange a refresh token for a new session token pair", refresh, session, "200", false, unauthorized))
	add("/api/auth/logout", "POST", op("Revoke a session", refresh, nil, "204", false, nil))
	add("/api/auth/me", "GET", op("The signed-in user", nil, ref(usersName), "200", true, unauthorized))
	add("/api/auth/me", "DELETE", op("Delete the signed-in user; the password is not needed for a user without one", body(nil, object{"password": str}), nil, "204", true, object{"400": errorResponse("wrong password or a hook refused"), "401": errorResponse("unauthorized"), "409": errorResponse("other records still reference this user")}))
	add("/api/auth/forgot-password", "POST", op("Send a password reset mail", body([]string{"email"}, object{"email": str}), message, "200", false, nil))
	add("/api/auth/reset-password", "POST", op("Set a new password with a reset token", body([]string{"token", "password"}, object{"token": str, "password": str}), message, "200", false, bad))
	add("/api/auth/request-verification", "POST", op("Send an email verification mail", nil, message, "200", true, unauthorized))
	add("/api/auth/verify", "POST", op("Verify an email with a token", body([]string{"token"}, object{"token": str}), message, "200", false, bad))
	add("/api/auth/change-password", "POST", op("Change the password and end the other sessions", body([]string{"new_password"}, object{"current_password": str, "new_password": str}), message, "200", true, object{"400": errorResponse("invalid input or wrong current password"), "401": errorResponse("unauthorized")}))
	add("/api/auth/change-email", "POST", op("Mail a confirmation link to a new email address", body([]string{"email"}, object{"email": str, "password": str}), message, "200", true, object{"400": errorResponse("invalid input or wrong password"), "401": errorResponse("unauthorized"), "404": errorResponse("mail is disabled")}))
	add("/api/auth/confirm-email-change", "POST", op("Switch the email address with a confirmation token and end the other sessions", body([]string{"token"}, object{"token": str}), message, "200", true, object{"400": errorResponse("invalid or expired token"), "401": errorResponse("unauthorized")}))
}

func (g *types) routeOperation(r Route) object {
	op := object{"responses": object{}}
	if r.Summary != "" {
		op["summary"] = r.Summary
	}
	if r.Auth {
		op["security"] = []any{object{"bearer": []any{}}}
	}
	var params []any
	for _, p := range r.Params {
		params = append(params, param(p.Name, p.In, p.Description, g.schema(p.Type, false)))
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
	if r.Request != nil {
		op["requestBody"] = object{"required": true, "content": g.content(*r.Request)}
	}
	responses := op["responses"].(object)
	for status, b := range r.Responses {
		resp := object{"description": http.StatusText(status)}
		if b.Description != "" {
			resp["description"] = b.Description
		}
		if c := g.content(b); c != nil {
			resp["content"] = c
		}
		headers := object{}
		if status == http.StatusFound {
			headers["Location"] = object{"schema": object{"type": "string"}}
		}
		for name, desc := range b.Headers {
			headers[name] = object{"description": desc, "schema": object{"type": "string"}}
		}
		if len(headers) > 0 {
			resp["headers"] = headers
		}
		responses[fmt.Sprint(status)] = resp
	}
	return op
}

func (g *types) content(b Body) object {
	if b.ContentType == "" {
		return nil
	}
	media := object{}
	if b.Binary {
		media["schema"] = binary
		return object{b.ContentType: media}
	}
	if b.Form != nil {
		props := object{}
		for _, f := range b.Form {
			if f.File {
				props[f.Name] = binary
			} else {
				props[f.Name] = g.schema(f.Type, false)
			}
		}
		media["schema"] = object{"type": "object", "properties": props}
		return object{b.ContentType: media}
	}
	t := b.Type
	if t == nil && b.Example != nil {
		t = reflect.TypeOf(b.Example)
	}
	if isJSON(b.ContentType) {
		if t != nil {
			media["schema"] = g.schema(t, b.Tagged)
		}
	} else {
		media["schema"] = object{"type": "string"}
	}
	if b.Example != nil {
		media["example"] = b.Example
	}
	return object{b.ContentType: media}
}
