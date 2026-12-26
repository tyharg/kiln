package kiln

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestActions(t *testing.T) {
	type In struct {
		N int `json:"n" validate:"min=1,max=3"`
	}
	a := New()
	Handle(a, "POST", "/things/{id}", "thingsCreate", "", func(c *Context, in In) (string, error) { return c.Request.PathValue("id"), nil })
	Handle(a, "GET", "/private", "private", "admin", func(c *Context, in Empty) (Empty, error) { return Empty{}, nil })
	for _, tc := range []struct {
		body string
		code int
	}{{`{"n":1}`, 201}, {`{"n":4}`, 422}, {`{"oops":2}`, 400}, {`{}{}`, 400}} {
		req := httptest.NewRequest("POST", "/things/abc", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/private", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	dir := t.TempDir()
	if e := a.Contract(dir); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(dir + "/openapi.json")
	if e != nil || !json.Valid(b) || !strings.Contains(string(b), "thingsCreate") {
		t.Fatal(e, string(b))
	}
}
func TestIntegration(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("supply dedicated test services")
	}
	t.Setenv("DATABASE_URL", os.Getenv("TEST_DATABASE_URL"))
	a, e := Open()
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	ctx := context.Background()
	key := rand.Text()
	if e = a.migrate(ctx); e != nil {
		t.Fatal(e)
	}
	if e = a.Limit(ctx, key, 1, time.Minute); e != nil {
		t.Fatal(e)
	}
	if a.Limit(ctx, key, 1, time.Minute) == nil {
		t.Fatal("rate limit")
	}
	token, e := a.Token(ctx, Identity{"test", "user"}, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	c := &Context{Context: ctx, Request: req, Writer: httptest.NewRecorder(), App: a}
	if id, e := c.identity(); e != nil || id.ID != "test" {
		t.Fatal(id, e)
	}
	if e = c.Logout(); e != nil {
		t.Fatal(e)
	}
	if id, _ := c.identity(); id.ID != "" {
		t.Fatal(id)
	}
	e = Transaction(ctx, a.DB, func(tx *sql.Tx) error {
		if err := Emit(ctx, tx, key, 1); err != nil {
			return err
		}
		return errors.New("cancel")
	})
	var count int
	if e == nil || a.DB.QueryRow("SELECT count(*) FROM kiln_outbox WHERE kind=$1", key).Scan(&count) != nil || count != 0 {
		t.Fatal("failed rollback")
	}
	if e = Transaction(ctx, a.DB, func(tx *sql.Tx) error { return Emit(ctx, tx, key, 1) }); e != nil {
		t.Fatal(e)
	}
	var id int64
	if e = a.DB.QueryRow("SELECT id FROM kiln_outbox WHERE kind=$1", key).Scan(&id); e != nil {
		t.Fatal(e)
	}
	defer a.DB.Exec("DELETE FROM kiln_outbox WHERE id=$1", id)
	calls := 0
	a.Jobs[key] = func(context.Context, int64, json.RawMessage) error {
		calls++
		if calls == 1 {
			return errors.New("retry")
		}
		return nil
	}
	for i, attempt := range []int{0, 0, 1, 1} {
		if i == 2 && calls != 1 {
			t.Fatal("duplicate notification bypassed retry delay")
		}
		if e = a.perform(ctx, id, attempt); e != nil {
			t.Fatal(e)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	if a.Mongo == nil {
		t.Fatal("MONGODB_URI required")
	}
	type Doc struct {
		Title string `bson:"title"`
	}
	d := Collection[Doc](a.Mongo, "test_"+key)
	defer d.Drop(ctx)
	filter := bson.D{{Key: "title", Value: key}}
	if e = d.Index(ctx, bson.D{{Key: "title", Value: 1}}, true); e != nil {
		t.Fatal(e)
	}
	if e = d.Save(ctx, filter, Doc{key}); e != nil {
		t.Fatal(e)
	}
	if docs, e := d.Find(ctx, filter); e != nil || len(docs) != 1 {
		t.Fatal(e)
	}
	if docs, e := Aggregate[Doc](ctx, d.Collection, mongo.Pipeline{bson.D{{Key: "$match", Value: filter}}}); e != nil || len(docs) != 1 {
		t.Fatal(e)
	}
}
