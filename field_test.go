package kiln

import (
	"context"
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type patchInput struct {
	Count   Field[int]    `json:"count" validate:"min=0,max=8"`
	Enabled Field[bool]   `json:"enabled"`
	Name    Field[string] `json:"name" validate:"required,max=4"`
}

func TestPatchAndInputErrors(t *testing.T) {
	a := New()
	Handle(a, "PATCH", "/items/{id}", "patchItem", "", func(c *Context, in patchInput) (int, error) {
		if _, err := c.PositiveID("id"); err != nil {
			return 0, err
		}
		n, set := in.Count.Get()
		if !set {
			return 42, nil
		}
		if flag, ok := in.Enabled.Get(); ok && flag {
			return 99, nil
		}
		return n, nil
	})
	for _, tc := range []struct {
		path, body string
		code       int
		want       string
	}{
		{"1", "{}", 200, "42"},
		{"1", `{"enabled":false,"count":0}`, 200, "0"},
		{"1", `{"count":2,"enabled":true}`, 200, "99"},
		{"1", `{"count":9}`, 422, "max=8"},
		{"1", `{"name":""}`, 422, "required"},
		{"1", `{"count":null}`, 400, "Invalid"},
		{"1", `{"other":"abc"}`, 400, "Invalid"},
		{"1", "null", 400, "Invalid"},
		{"1", "{}{}", 400, "Invalid"},
		{"0", "{}", 400, "Invalid id"},
		{"bad", "{}", 400, "Invalid id"},
		{"1", "{}" + strings.Repeat(" ", 1<<20), 413, "1 MiB"},
	} {
		req := httptest.NewRequest("PATCH", "/items/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "Application/JSON; charset=utf-8")
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, req)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("got %d %s, want %d %s", w.Code, w.Body.String(), tc.code, tc.want)
		}
	}
	var v patchInput
	if err := json.Unmarshal([]byte(`{"enabled":false}`), &v); err != nil {
		t.Fatal(err)
	}
	if b, set := v.Enabled.Get(); !set || b {
		t.Fatal("explicit false lost")
	}
	dir := t.TempDir()
	if err := a.Contract(dir); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"api.ts", `"count"?: number`}, {"openapi.json", `"maximum": 8`}, {"openapi.json", `"x-max-bytes": 4`}, {"openapi.json", "application/problem+json"}} {
		b, err := os.ReadFile(filepath.Join(dir, pair[0]))
		if err != nil || !strings.Contains(string(b), pair[1]) {
			t.Fatalf("missing %s", pair[1])
		}
	}
	path := filepath.Join(dir, "api.ts")
	old := time.Unix(123456789, 0)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := a.Contract(dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(old) {
		t.Fatal("unchanged client rewritten")
	}
}

func TestEncodingFailure(t *testing.T) {
	w := httptest.NewRecorder()
	respond(w, 201, math.NaN())
	if w.Code != 500 || !json.Valid(w.Body.Bytes()) || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestBadQueryTag(t *testing.T) {
	type Invalid struct {
		Value int `query:"value"`
	}
	req := httptest.NewRequest("GET", "/?value=123", nil).WithContext(context.Background())
	if err := bind(httptest.NewRecorder(), req, &Invalid{}); err == nil {
		t.Fatal("bad query target accepted")
	}
}
