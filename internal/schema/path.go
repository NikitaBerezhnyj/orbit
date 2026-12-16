package schema

import (
	"fmt"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// PathResolver lets the store follow relations in filter paths across the given collections.
func PathResolver(cols map[string]*Collection) store.PathResolver {
	return func(table, field string) (string, bool) {
		c := cols[table]
		if c == nil || !c.Sortable(field) {
			return "", false
		}
		target, _ := c.RelationTarget(field)
		return target, true
	}
}

// ParsePathQuery converts s to the stored type of the field that the dotted path ends in,
// following relations from root. It is ParseQuery for paths.
func ParsePathQuery(cols map[string]*Collection, root *Collection, path, s string) (any, error) {
	segs := strings.Split(path, ".")
	cur := root
	for _, seg := range segs[:len(segs)-1] {
		target, ok := cur.RelationTarget(seg)
		if !ok || cols[target] == nil {
			return nil, fmt.Errorf("%s is not a field that can be filtered", path)
		}
		cur = cols[target]
	}
	if len(segs) > 3 {
		return nil, fmt.Errorf("%s has more than two relations", path)
	}
	v, err := cur.ParseQuery(segs[len(segs)-1], s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}
