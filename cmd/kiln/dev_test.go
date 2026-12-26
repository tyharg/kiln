package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWaitForAPI(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			t.Errorf("unexpected probe %s", r.URL.Path)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	t.Setenv("API_ADDR", strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("API_ORIGIN", "")
	stop := make(chan os.Signal)
	if !waitForAPI(stop) || calls.Load() != 2 || os.Getenv("API_ORIGIN") != server.URL {
		t.Fatal("expected the CLI to wait for readiness on the configured port")
	}
	close(stop)
	if waitForAPI(stop) {
		t.Fatal("ignored cancellation")
	}
}
