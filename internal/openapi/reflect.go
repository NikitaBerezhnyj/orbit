package openapi

import (
	"encoding"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type object = map[string]any

// types turns Go types into JSON schemas. Named structs go to components so recursive types work.
type types struct {
	components object
	names      map[reflect.Type]string
	taken      map[string]bool
}

func newTypes() *types {
	return &types{components: object{}, names: map[reflect.Type]string{}, taken: map[string]bool{}}
}

var (
	timeType      = reflect.TypeFor[time.Time]()
	rawJSONType   = reflect.TypeFor[json.RawMessage]()
	marshalerType = reflect.TypeFor[json.Marshaler]()
	textType      = reflect.TypeFor[encoding.TextMarshaler]()
)

// schema describes t as encoding/json writes it. With tagged set, a struct contributes only fields
// that carry a json tag, which is how a typed route reads its input.
func (g *types) schema(t reflect.Type, tagged bool) object {
	if t.Kind() == reflect.Pointer {
		return object{"oneOf": []any{g.schema(t.Elem(), false), object{"type": "null"}}}
	}
	switch {
	case t == timeType:
		return object{"type": "string", "format": "date-time"}
	case t == rawJSONType:
		return object{}
	case t.Implements(marshalerType) || reflect.PointerTo(t).Implements(marshalerType):
		return object{}
	case t.Implements(textType) || reflect.PointerTo(t).Implements(textType):
		return object{"type": "string"}
	}
	switch t.Kind() {
	case reflect.String:
		return object{"type": "string"}
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return object{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return object{"type": "number"}
	case reflect.Slice, reflect.Array:
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
			return object{"type": "string", "contentEncoding": "base64"}
		}
		return object{"type": "array", "items": g.schema(t.Elem(), false)}
	case reflect.Map:
		return object{"type": "object", "additionalProperties": g.schema(t.Elem(), false)}
	case reflect.Struct:
		if tagged || t.Name() == "" {
			return g.structSchema(t, tagged)
		}
		return g.ref(t)
	}
	return object{}
}

func (g *types) ref(t reflect.Type) object {
	name, ok := g.names[t]
	if !ok {
		name = g.uniqueName(t)
		g.names[t] = name
		g.components[name] = object{}
		g.components[name] = g.structSchema(t, false)
	}
	return object{"$ref": "#/components/schemas/" + name}
}

func (g *types) uniqueName(t reflect.Type) string {
	base := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, t.Name())
	name := base
	for n := 2; g.taken[name]; n++ {
		name = base + strconv.Itoa(n)
	}
	g.taken[name] = true
	return name
}

func (g *types) structSchema(t reflect.Type, tagged bool) object {
	props := object{}
	var required []string
	g.collect(t, tagged, props, &required)
	out := object{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (g *types) collect(t reflect.Type, tagged bool, props object, required *[]string) {
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" && opts == "" || tagged && tag == "" && !sf.Anonymous {
			continue
		}
		if sf.Anonymous && name == "" && sf.Type.Kind() == reflect.Struct {
			g.collect(sf.Type, tagged, props, required)
			continue
		}
		if !sf.IsExported() {
			continue
		}
		if name == "" {
			name = sf.Name
		}
		props[name] = g.schema(sf.Type, false)
		if !strings.Contains(","+opts+",", ",omitempty,") && !strings.Contains(","+opts+",", ",omitzero,") && sf.Type.Kind() != reflect.Pointer {
			*required = append(*required, name)
		}
	}
}
