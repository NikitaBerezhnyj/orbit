package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/realtime"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/storage"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const (
	defaultLimit = 30
	maxLimit     = 200
	maxBodyBytes = 1 << 20
)

// Records serves the auto-generated CRUD endpoints of the given collections.
type Records struct {
	store       *store.Store
	rules       *Rules
	hooks       *Hooks
	Storage     storage.Storage
	// Hub receives an event for every create, update and delete.
	Hub         *realtime.Hub
	keepAlive   time.Duration
	collections map[string]*schema.Collection
}

func NewRecords(s *store.Store, rules *Rules, hooks *Hooks, collections ...*schema.Collection) *Records {
	r := &Records{store: s, rules: rules, hooks: hooks, Hub: realtime.NewHub(s), keepAlive: keepAliveEvery, collections: map[string]*schema.Collection{}}
	for _, c := range collections {
		r.collections[c.Name] = c
	}
	s.SetPaths(schema.PathResolver(r.collections))
	return r
}

func (rc *Records) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/collections/{name}/records", rc.list)
	mux.HandleFunc("POST /api/collections/{name}/records", rc.create)
	mux.HandleFunc("GET /api/collections/{name}/records/{id}", rc.get)
	mux.HandleFunc("PATCH /api/collections/{name}/records/{id}", rc.update)
	mux.HandleFunc("DELETE /api/collections/{name}/records/{id}", rc.remove)
	mux.HandleFunc("GET /api/realtime", rc.stream)
	mux.HandleFunc("GET /api/files/{collection}/{id}/{field}", rc.serveFile)
}

func (rc *Records) list(w http.ResponseWriter, r *http.Request) {
	col, c, ok := rc.target(w, r)
	if !ok {
		return
	}
	q, ok := rc.parseQuery(w, r, col)
	if !ok {
		return
	}
	filter, ok := rc.rules.Filter(Read, col.Name, c, q.Filter)
	if !ok {
		denied(w, c)
		return
	}
	q.Filter = filter
	fields, ok := expandFields(w, r, col)
	if !ok {
		return
	}
	total, err := rc.store.Count(r.Context(), col.Name, filter)
	if err != nil {
		serverError(w, err)
		return
	}
	rows, err := rc.store.Select(r.Context(), col.Name, q)
	if err != nil {
		serverError(w, err)
		return
	}
	items := make([]store.Record, len(rows))
	for i, row := range rows {
		items[i] = col.Public(row)
	}
	if err := rc.expand(r.Context(), c, col, fields, rows, items); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (rc *Records) get(w http.ResponseWriter, r *http.Request) {
	col, c, ok := rc.target(w, r)
	if !ok {
		return
	}
	filter, ok := rc.rules.Filter(Read, col.Name, c, store.Eq("id", r.PathValue("id")))
	if !ok {
		denied(w, c)
		return
	}
	fields, ok := expandFields(w, r, col)
	if !ok {
		return
	}
	rows, err := rc.store.Select(r.Context(), col.Name, store.Query{Filter: filter, Limit: 1})
	if err != nil {
		serverError(w, err)
		return
	}
	if len(rows) == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	items := []store.Record{col.Public(rows[0])}
	if err := rc.expand(r.Context(), c, col, fields, rows, items); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items[0])
}

func (rc *Records) create(w http.ResponseWriter, r *http.Request) {
	col, c, ok := rc.target(w, r)
	if !ok {
		return
	}
	if !rc.rules.AllowCreate(col.Name, c) {
		denied(w, c)
		return
	}
	in, ups, done, ok := rc.readInput(w, r, col)
	if !ok {
		return
	}
	defer done()
	if err := rejectVerified(col.Name, in); err != nil {
		writeInputError(w, err)
		return
	}
	rec, err := col.ForCreate(in)
	if err != nil {
		writeInputError(w, err)
		return
	}
	keys, err := rc.putFiles(r.Context(), col.Name, rec.String("id"), rec, ups)
	if err != nil {
		serverError(w, err)
		return
	}
	err = rc.store.Tx(r.Context(), func(tx *store.Tx) error {
		hc := c.inTx(tx)
		if err := rc.hooks.run(BeforeCreate, col.Name, hc, &rec); err != nil {
			return hookError{err}
		}
		return tx.Insert(r.Context(), col.Name, rec)
	})
	if err != nil {
		rc.deleteFiles(keys...)
		rc.writeWriteError(w, err)
		return
	}
	rc.Hub.Publish(r.Context(), "create", col.Name, col.Public(rec))
	rc.afterHooks(AfterCreate, col.Name, c, rec)
	writeJSON(w, http.StatusCreated, col.Public(rec))
}

func (rc *Records) update(w http.ResponseWriter, r *http.Request) {
	col, c, ok := rc.target(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	filter, ok := rc.rules.Filter(Update, col.Name, c, store.Eq("id", id))
	if !ok {
		denied(w, c)
		return
	}
	in, ups, done, ok := rc.readInput(w, r, col)
	if !ok {
		return
	}
	defer done()
	if err := rejectVerified(col.Name, in); err != nil {
		writeInputError(w, err)
		return
	}
	rec, err := col.ForUpdate(in)
	if err != nil {
		writeInputError(w, err)
		return
	}
	keys, err := rc.putFiles(r.Context(), col.Name, id, rec, ups)
	if err != nil {
		serverError(w, err)
		return
	}
	var existing, merged store.Record
	err = rc.store.Tx(r.Context(), func(tx *store.Tx) error {
		var err error
		existing, err = selectOne(r.Context(), tx.Store, col.Name, filter)
		if err != nil {
			return err
		}
		merged = maps.Clone(existing)
		maps.Copy(merged, rec)
		if err := rc.hooks.run(BeforeUpdate, col.Name, c.inTx(tx), &merged); err != nil {
			return hookError{err}
		}
		changes := store.Record{}
		for k, v := range merged {
			if old, ok := existing[k]; k != "id" && (!ok || !reflect.DeepEqual(old, v)) {
				changes[k] = v
			}
		}
		_, err = tx.Update(r.Context(), col.Name, store.Eq("id", id), changes)
		return err
	})
	if err != nil {
		rc.deleteFiles(keys...)
		rc.writeWriteError(w, err)
		return
	}
	rc.deleteFiles(replacedKeys(col, existing, merged)...)
	row, err := selectOne(r.Context(), rc.store, col.Name, store.Eq("id", id))
	if err != nil {
		serverError(w, err)
		return
	}
	rc.Hub.Publish(r.Context(), "update", col.Name, col.Public(row))
	rc.afterHooks(AfterUpdate, col.Name, c, row)
	writeJSON(w, http.StatusOK, col.Public(row))
}

func (rc *Records) remove(w http.ResponseWriter, r *http.Request) {
	col, c, ok := rc.target(w, r)
	if !ok {
		return
	}
	filter, ok := rc.rules.Filter(Delete, col.Name, c, store.Eq("id", r.PathValue("id")))
	if !ok {
		denied(w, c)
		return
	}
	var row store.Record
	var watchers []*realtime.Sub
	err := rc.store.Tx(r.Context(), func(tx *store.Tx) error {
		var err error
		if row, err = selectOne(r.Context(), tx.Store, col.Name, filter); err != nil {
			return err
		}
		watchers = rc.Hub.Visible(r.Context(), tx.Store, col.Name, row.String("id"))
		if err := rc.hooks.run(BeforeDelete, col.Name, c.inTx(tx), &row); err != nil {
			return hookError{err}
		}
		_, err = tx.Delete(r.Context(), col.Name, store.Eq("id", row.String("id")))
		return err
	})
	if err != nil {
		if rc.store.Classify(err) == store.ErrForeignKey {
			writeError(w, http.StatusConflict, "other records still reference this record")
			return
		}
		rc.writeWriteError(w, err)
		return
	}
	rc.deleteFiles(replacedKeys(col, row, nil)...)
	rc.Hub.PublishDelete(watchers, col.Name, row.String("id"))
	rc.afterHooks(AfterDelete, col.Name, c, row)
	w.WriteHeader(http.StatusNoContent)
}

var errNotFound = errors.New("not found")

func selectOne(ctx context.Context, s *store.Store, table string, f store.Filter) (store.Record, error) {
	rows, err := s.Select(ctx, table, store.Query{Filter: f, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errNotFound
	}
	return rows[0], nil
}

// afterHooks runs after the transaction committed: a failing hook is logged and changes nothing.
func (rc *Records) afterHooks(ev Event, collection string, c *Ctx, rec store.Record) {
	if err := rc.hooks.run(ev, collection, c, &rec); err != nil {
		log.Printf("api: %s hook on %s: %v", ev, collection, err)
	}
}

func (rc *Records) writeWriteError(w http.ResponseWriter, err error) {
	var he hookError
	switch {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.As(err, &he):
		writeError(w, http.StatusBadRequest, he.Error())
	default:
		rc.writeStoreError(w, err)
	}
}

func (rc *Records) target(w http.ResponseWriter, r *http.Request) (*schema.Collection, *Ctx, bool) {
	col := rc.collections[r.PathValue("name")]
	if col == nil {
		writeError(w, http.StatusNotFound, "not found")
		return nil, nil, false
	}
	return col, &Ctx{User: auth.FromContext(r.Context()), Request: r, DB: NewDB(rc.store), Storage: rc.Storage}, true
}

func denied(w http.ResponseWriter, c *Ctx) {
	if c.User == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeError(w, http.StatusForbidden, "forbidden")
}

// parseQuery reads limit, offset, sort and equality filters. The result sorts by id last so pages are stable.
func (rc *Records) parseQuery(w http.ResponseWriter, r *http.Request, col *schema.Collection) (store.Query, bool) {
	q := store.Query{Limit: defaultLimit}
	var eqs []store.Filter
	for key, vals := range r.URL.Query() {
		val := vals[0]
		switch key {
		case "limit":
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				writeError(w, http.StatusBadRequest, "limit must be a positive integer")
				return q, false
			}
			q.Limit = min(n, maxLimit)
		case "offset":
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 {
				writeError(w, http.StatusBadRequest, "offset must be a non-negative integer")
				return q, false
			}
			q.Offset = n
		case "expand":
		case "sort":
			for _, f := range strings.Split(val, ",") {
				if !col.Sortable(strings.TrimPrefix(f, "-")) {
					writeError(w, http.StatusBadRequest, "cannot sort by "+strings.TrimPrefix(f, "-"))
					return q, false
				}
				q.Sort = append(q.Sort, f)
			}
		default:
			var v any
			var err error
			if strings.Contains(key, ".") {
				v, err = schema.ParsePathQuery(rc.collections, col, key, val)
			} else {
				v, err = col.ParseQuery(key, val)
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return q, false
			}
			eqs = append(eqs, store.Eq(key, v))
		}
	}
	q.Sort = append(q.Sort, "id")
	if len(eqs) > 0 {
		q.Filter = store.And(eqs...)
	}
	return q, true
}

func readBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var in map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&in); err != nil || in == nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return nil, false
	}
	return in, true
}

func writeInputError(w http.ResponseWriter, err error) {
	var ve schema.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusBadRequest, ve.Error())
		return
	}
	serverError(w, err)
}

func (rc *Records) writeStoreError(w http.ResponseWriter, err error) {
	switch rc.store.Classify(err) {
	case store.ErrUnique:
		writeError(w, http.StatusConflict, "a record with this value already exists")
		return
	case store.ErrForeignKey:
		writeError(w, http.StatusBadRequest, "a related record does not exist")
		return
	}
	serverError(w, err)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("api: %v", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func rejectVerified(collection string, in map[string]any) error {
	if _, set := in["verified"]; collection == auth.UsersCollection && set {
		return schema.ValidationError{"verified": "cannot be set"}
	}
	return nil
}

// DeleteUser runs the `users` delete hooks around the deletion of a user by the auth layer (see auth.Service.OnUserDelete).
func (rc *Records) DeleteUser(r *http.Request, tx *store.Tx, user *store.Record) (func(), error) {
	col := rc.collections["users"]
	c := &Ctx{User: auth.FromContext(r.Context()), Request: r, DB: NewDB(rc.store), Storage: rc.Storage}
	id := user.String("id")
	watchers := rc.Hub.Visible(r.Context(), tx.Store, col.Name, id)
	if err := rc.hooks.run(BeforeDelete, col.Name, c.inTx(tx), user); err != nil {
		return nil, err
	}
	row := *user
	return func() {
		rc.deleteFiles(replacedKeys(col, row, nil)...)
		rc.Hub.PublishDelete(watchers, col.Name, id)
		rc.afterHooks(AfterDelete, col.Name, c, row)
	}, nil
}
