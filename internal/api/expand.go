package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// expandFields reads ?expand=a,b and rejects fields that are not relations of col.
func expandFields(w http.ResponseWriter, r *http.Request, col *schema.Collection) ([]string, bool) {
	val := r.URL.Query().Get("expand")
	if val == "" {
		return nil, true
	}
	fields := strings.Split(val, ",")
	for _, f := range fields {
		if _, ok := col.RelationTarget(f); !ok {
			writeError(w, http.StatusBadRequest, "cannot expand "+f)
			return nil, false
		}
	}
	return fields, true
}

// expand adds an "expand" object to each of items (the public form of rows) with one query per field.
// Targets are read through the target collection's read rule; hidden or missing ones are left out.
func (rc *Records) expand(ctx context.Context, c *Ctx, col *schema.Collection, fields []string, rows, items []store.Record) error {
	for _, field := range fields {
		target, _ := col.RelationTarget(field)
		tcol := rc.collections[target]
		var ids []any
		seen := map[string]bool{}
		for _, row := range rows {
			if id, ok := row[field].(string); ok && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if tcol == nil || len(ids) == 0 {
			continue
		}
		filter, ok := rc.rules.Filter(Read, target, c, store.In("id", ids...))
		if !ok {
			continue
		}
		found, err := rc.store.Select(ctx, target, store.Query{Filter: filter})
		if err != nil {
			return err
		}
		byID := make(map[string]store.Record, len(found))
		for _, rec := range found {
			byID[rec.String("id")] = tcol.Public(rec)
		}
		for i, row := range rows {
			id, _ := row[field].(string)
			rec, ok := byID[id]
			if !ok {
				continue
			}
			ex, _ := items[i]["expand"].(map[string]any)
			if ex == nil {
				ex = map[string]any{}
				items[i]["expand"] = ex
			}
			ex[field] = rec
		}
	}
	return nil
}
