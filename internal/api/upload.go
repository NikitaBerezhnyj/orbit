package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/storage"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

type upload struct {
	header *multipart.FileHeader
	meta   schema.FileMeta
}

// readInput reads a JSON or multipart body. Uploaded files are validated but not stored; the input holds a
// key-less FileMeta for each so that required fields are checked. done releases temporary files.
func (rc *Records) readInput(w http.ResponseWriter, r *http.Request, col *schema.Collection) (map[string]any, map[string]*upload, func(), bool) {
	noop := func() {}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "multipart/form-data" {
		in, ok := readBody(w, r)
		return in, nil, noop, ok
	}
	limit := int64(maxBodyBytes)
	for _, n := range col.FileFields() {
		limit += col.UploadLimit(n)
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(maxBodyBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart body")
		return nil, nil, noop, false
	}
	form := r.MultipartForm
	done := func() { form.RemoveAll() }
	in := map[string]any{}
	for k, vs := range form.Value {
		v, err := col.ParseForm(k, vs[0])
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			done()
			return nil, nil, noop, false
		}
		in[k] = v
	}
	ups := map[string]*upload{}
	for name, hs := range form.File {
		if len(hs) != 1 {
			writeInputError(w, schema.ValidationError{name: "accepts one file"})
			done()
			return nil, nil, noop, false
		}
		typ, err := detectType(hs[0])
		if err == nil {
			err = col.CheckUpload(name, hs[0].Size, typ)
		}
		if err != nil {
			writeInputError(w, err)
			done()
			return nil, nil, noop, false
		}
		u := &upload{header: hs[0], meta: schema.FileMeta{Name: cleanName(hs[0].Filename), Size: hs[0].Size, Type: typ}}
		ups[name] = u
		in[name] = u.meta
	}
	return in, ups, done, true
}

func detectType(h *multipart.FileHeader) (string, error) {
	f, err := h.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	typ, _, err := mime.ParseMediaType(http.DetectContentType(buf[:n]))
	return typ, err
}

func cleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if len(name) > 255 {
		name = name[:255]
	}
	if name == "." || name == "/" || name == "" {
		return "file"
	}
	return name
}

func keyName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		}
		return '_'
	}, name)
	name = strings.TrimLeft(name, ".")
	if len(name) > 100 {
		name = name[len(name)-100:]
	}
	return name
}

// putFiles stores the uploads under keys of the record id and writes their metadata into rec.
// On failure it removes what it stored. The returned keys let the caller undo after a failed commit.
func (rc *Records) putFiles(ctx context.Context, collection, id string, rec store.Record, ups map[string]*upload) ([]string, error) {
	var keys []string
	for field, u := range ups {
		suffix := make([]byte, 8)
		if _, err := rand.Read(suffix); err != nil {
			rc.deleteFiles(keys...)
			return nil, err
		}
		u.meta.Key = collection + "/" + id + "/" + hex.EncodeToString(suffix) + "-" + keyName(u.meta.Name)
		err := rc.putFile(ctx, u)
		if err != nil {
			rc.deleteFiles(keys...)
			return nil, err
		}
		keys = append(keys, u.meta.Key)
		rec[field] = u.meta.Encode()
	}
	return keys, nil
}

func (rc *Records) putFile(ctx context.Context, u *upload) error {
	if rc.Storage == nil {
		return errors.New("api: no file storage configured")
	}
	f, err := u.header.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	return rc.Storage.Put(ctx, u.meta.Key, f, u.meta.Type)
}

// deleteFiles removes files that are no longer referenced. A failure is logged and not retried.
func (rc *Records) deleteFiles(keys ...string) {
	if rc.Storage == nil {
		return
	}
	for _, k := range keys {
		if err := rc.Storage.Delete(context.Background(), k); err != nil && !errors.Is(err, storage.ErrNotFound) {
			log.Printf("api: delete file %s: %v", k, err)
		}
	}
}

// replacedKeys lists the keys of old's files that after no longer holds. A nil after means the record is gone.
func replacedKeys(col *schema.Collection, old, after store.Record) []string {
	var keys []string
	for _, n := range col.FileFields() {
		o, ok := schema.ParseFile(old[n])
		if !ok {
			continue
		}
		if nw, _ := schema.ParseFile(after[n]); nw.Key != o.Key {
			keys = append(keys, o.Key)
		}
	}
	return keys
}
