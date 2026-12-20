package schema

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// DefaultMaxFile is the size limit of a file field that declares no MaxSize.
const DefaultMaxFile = 10 << 20

// FileMeta is what a file column stores. Key is the storage key and is never shown by the API.
type FileMeta struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

// Encode returns the JSON stored in the column.
func (m FileMeta) Encode() string {
	b, _ := json.Marshal(m)
	return string(b)
}

// ParseFile decodes a file column value. ok is false for null and for an empty field.
func ParseFile(v any) (FileMeta, bool) {
	var raw []byte
	switch x := v.(type) {
	case string:
		raw = []byte(x)
	case []byte:
		raw = x
	}
	var m FileMeta
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m.Key == "" {
		return FileMeta{}, false
	}
	return m, true
}

// FileFields returns the names of the file fields, sorted.
func (c *Collection) FileFields() []string {
	var out []string
	for _, n := range c.names {
		if c.Fields[n].kind == kindFile {
			out = append(out, n)
		}
	}
	return out
}

// UploadLimit returns the largest size in bytes accepted for the file field name.
func (c *Collection) UploadLimit(name string) int64 {
	if f := c.Fields[name]; f != nil && f.maxSize > 0 {
		return f.maxSize
	}
	return DefaultMaxFile
}

// CheckUpload checks the size and the detected content type of a file for the file field name.
func (c *Collection) CheckUpload(name string, size int64, contentType string) error {
	f := c.Fields[name]
	if f == nil || f.kind != kindFile {
		return ValidationError{name: "is not a file field"}
	}
	if size > c.UploadLimit(name) {
		return ValidationError{name: "is larger than " + strconv.FormatInt(c.UploadLimit(name), 10) + " bytes"}
	}
	if len(f.types) > 0 && !slices.Contains(f.types, contentType) {
		return ValidationError{name: fmt.Sprintf("must be one of %v, not %s", f.types, contentType)}
	}
	return nil
}
