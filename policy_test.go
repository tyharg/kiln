package kiln

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRequestPolicy(t *testing.T) {
	t.Setenv("KILN_ALLOWED_HOSTS", "app.test,api.internal,::1")
	a := New()
	Handle(a, "GET", "/panic", "panicAction", "", func(c *Context, _ Empty) (Empty, error) {
		http.SetCookie(c.Writer, &http.Cookie{Name: "secret", Value: "never-sent"})
		panic("private error")
	})
	Handle(a, "POST", "/write", "write", "", func(c *Context, _ Empty) (Empty, error) { return Empty{}, nil })
	h := a.Handler()
	for _, tc := range []struct {
		method, path, host, origin string
		status                     int
	}{
		{"POST", "/write", "APP.TEST:4000", "http://APP.TEST:4000", 201},
		{"POST", "/write", "api.internal", "", 201},
		{"POST", "/write", "[::1]:4000", "", 201},
		{"POST", "/write", "other.test", "", 400},
		{"POST", "/write", "app.test", "https://other.test", 403},
		{"GET", "/healthz", "internal-probe", "", 200},
		{"POST", "/healthz", "internal-probe", "", 405},
		{"GET", "/readyz", "internal-probe", "", 503},
		{"GET", "/panic", "app.test", "", 500},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), "private error") || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
		for _, header := range []string{"X-Request-ID", "X-Content-Type-Options", "Cache-Control", "X-Frame-Options", "Referrer-Policy"} {
			if w.Header().Get(header) == "" {
				t.Fatal(header)
			}
		}
	}
}

func TestSessions(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" || os.Getenv("REDIS_URL") == "" {
		t.Skip("requires disposable stores")
	}
	t.Setenv("DATABASE_URL", os.Getenv("TEST_DATABASE_URL"))
	t.Setenv("KILN_ENV", "production")
	a, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	request := func(cookie *http.Cookie, auth string) *Context {
		r := httptest.NewRequest("GET", "https://app.test/", nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		return &Context{Context: ctx, Request: r, Writer: httptest.NewRecorder(), App: a}
	}
	login := func(old *http.Cookie) *http.Cookie {
		c := request(old, "")
		if err := c.Login(Identity{ID: "reader"}); err != nil {
			t.Fatal(err)
		}
		cookie := c.Writer.(*httptest.ResponseRecorder).Result().Cookies()[0]
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 86400 {
			t.Fatal("cookie flags")
		}
		return cookie
	}
	first := login(nil)
	second := login(first)
	token, err := a.Token(ctx, Identity{ID: "service"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Redis.Del(ctx, authKey(token), sessionKey(first.Value), sessionKey(second.Value))
	for _, tc := range []struct {
		cookie     *http.Cookie
		auth, want string
	}{
		{first, "", ""}, {second, "", "reader"}, {second, "bad", ""}, {second, "bearer " + token, "service"},
		{nil, "Bearer " + second.Value, ""}, {&http.Cookie{Name: "kiln", Value: token}, "", ""},
	} {
		if id, e := request(tc.cookie, tc.auth).identity(); e != nil || id.ID != tc.want {
			t.Fatal("wrong identity", id, e)
		}
	}
	c := request(second, "")
	if err := c.Logout(); err != nil {
		t.Fatal(err)
	}
	if id, e := c.identity(); e != nil || id.ID != "" {
		t.Fatal("logout failed")
	}
	if !c.Writer.(*httptest.ResponseRecorder).Result().Cookies()[0].Secure {
		t.Fatal("logout cookie missing Secure")
	}
}

func TestJobPanicAndInvalidLimits(t *testing.T) {
	err := invokeJob(context.Background(), func(context.Context, int64, json.RawMessage) error { panic("private payload") }, 1, nil)
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("expected sanitized job error")
	}
	if New().Limit(context.Background(), "login", 1, time.Microsecond) == nil {
		t.Fatal("zero redis window")
	}
}
func TestDuplicateContractOperation(t *testing.T) {
	a := New()
	action := func(c *Context, in Empty) (Empty, error) { return Empty{}, nil }
	Handle(a, "GET", "/a", "same", "", action)
	Handle(a, "GET", "/b", "same", "", action)
	if err := a.Contract(t.TempDir()); err == nil {
		t.Fatal("duplicate operation accepted")
	}
}
