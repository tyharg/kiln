package kiln

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
)

// Configure exact hostnames, without ports. Health probes may use a private
// address instead of the public host and carry no application data.
func hostPolicy() func(string) bool {
	value := os.Getenv("KILN_ALLOWED_HOSTS")
	allowed := map[string]bool{}
	for _, entry := range strings.Split(value, ",") {
		if name := strings.ToLower(strings.TrimSpace(entry)); name != "" {
			allowed[name] = true
		}
	}
	return func(host string) bool {
		if value == "" {
			return true
		}
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		return allowed[strings.ToLower(strings.Trim(host, "[]"))]
	}
}

// Unwrap keeps http.ResponseController available to application middleware.
type responseLog struct {
	http.ResponseWriter
	status int
}

func (w *responseLog) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *responseLog) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != 101 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseLog) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}
func (w *responseLog) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *responseLog) Flush() { _ = w.FlushError() }
func (w *responseLog) recoverRequest(id string, value any) {
	if value == http.ErrAbortHandler {
		panic(value)
	}
	slog.Error("request panic", "id", id)
	if w.status != 0 {
		panic(http.ErrAbortHandler)
	}
	w.Header().Del("Set-Cookie")
	w.Header().Del("Content-Length")
	problem(w, Fail(500, "Internal server error"))
}
