package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/storage"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// serveFile streams the file of one record field under the record's read rule.
func (rc *Records) serveFile(w http.ResponseWriter, r *http.Request) {
	col := rc.collections[r.PathValue("collection")]
	field := r.PathValue("field")
	if col == nil || !slices.Contains(col.FileFields(), field) || rc.Storage == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	c := &Ctx{User: auth.FromContext(r.Context()), Request: r, DB: NewDB(rc.store), Storage: rc.Storage}
	filter, ok := rc.rules.Filter(Read, col.Name, c, store.Eq("id", r.PathValue("id")))
	if !ok {
		denied(w, c)
		return
	}
	rows, err := rc.store.Select(r.Context(), col.Name, store.Query{Filter: filter, Limit: 1})
	if err != nil {
		serverError(w, err)
		return
	}
	var meta schema.FileMeta
	if len(rows) > 0 {
		meta, ok = schema.ParseFile(rows[0][field])
	}
	if len(rows) == 0 || !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	f, err := rc.Storage.Get(r.Context(), meta.Key)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	defer f.Close()
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" && inlineSafe(meta.Type) {
		disposition = "inline"
	}
	h := w.Header()
	h.Set("Content-Type", meta.Type)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": meta.Name}))
	h.Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	io.Copy(w, f)
}

// inlineSafe is false for types a browser would run as a page of the API's origin.
func inlineSafe(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch mt {
	case "text/html", "application/xhtml+xml", "image/svg+xml":
		return false
	}
	return true
}
