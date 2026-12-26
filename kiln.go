// Package kiln connects typed HTTP actions to a small application runtime.
package kiln

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type App struct {
	DB         *sql.DB
	Redis      *redis.Client
	Mongo      *mongo.Database
	Mux        *http.ServeMux
	routes     []route
	Policies   map[string]func(*Context) bool
	Jobs       map[string]Job
	Seed       func(context.Context) error
	Migrate    func(context.Context) error
	Middleware []func(http.Handler) http.Handler
}

func Env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
func New() *App {
	return &App{Mux: http.NewServeMux(), Jobs: map[string]Job{}, Policies: map[string]func(*Context) bool{
		"user": func(c *Context) bool { return c.User.ID != "" }, "admin": func(c *Context) bool { return c.User.Role == "admin" && c.User.ID != "" }}}
}
func Open() (*App, error) {
	a := New()
	if os.Getenv("KILN_ENV") == "production" && (os.Getenv("DATABASE_URL") == "" || os.Getenv("REDIS_URL") == "") {
		return nil, errors.New("set DATABASE_URL and REDIS_URL")
	}
	db, err := sql.Open("postgres", Env("DATABASE_URL", "postgres://kiln:kiln@127.0.0.1:5432/kiln?sslmode=disable"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(15)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	a.DB = db
	opt, err := redis.ParseURL(Env("REDIS_URL", "redis://127.0.0.1:6379"))
	if err != nil {
		a.Close()
		return nil, errors.New("invalid REDIS_URL")
	}
	a.Redis = redis.NewClient(opt)
	if uri := os.Getenv("MONGODB_URI"); uri != "" {
		client, err := mongo.Connect(options.Client().ApplyURI(uri).SetServerSelectionTimeout(3 * time.Second))
		if err != nil {
			a.Close()
			return nil, errors.New("invalid MONGODB_URI")
		}
		a.Mongo = client.Database(Env("MONGO_DATABASE", "kiln"))
	}
	return a, nil
}
func (a *App) Close() {
	if a.Mongo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a.Mongo.Client().Disconnect(ctx)
	}
	if a.Redis != nil {
		a.Redis.Close()
	}
	if a.DB != nil {
		a.DB.Close()
	}
}

type Context struct {
	context.Context
	Request *http.Request
	Writer  http.ResponseWriter
	User    Identity
	App     *App
}
type Empty struct{}
type Problem struct {
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

func (p *Problem) Error() string        { return p.Detail }
func Fail(status int, msg string) error { return &Problem{status, msg} }
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	if status >= 400 {
		w.Header().Set("Content-Type", "application/problem+json")
	}
	body, err := json.Marshal(value)
	if err != nil {
		slog.Error("encode", "error", err)
		status = 500
		w.Header().Set("Content-Type", "application/problem+json")
		body = []byte(`{"status":500,"detail":"Internal server error"}`)
	}
	w.WriteHeader(status)
	if _, err := w.Write(append(body, '\n')); err != nil {
		slog.Error("write response", "error", err)
	}
}
func problem(w http.ResponseWriter, e error) {
	var p *Problem
	if !errors.As(e, &p) || p == nil || p.Status < 400 || p.Status > 599 {
		slog.Error("request failed", "id", w.Header().Get("X-Request-ID"), "type", fmt.Sprintf("%T", e))
		p = &Problem{500, "Internal server error"}
	}
	respond(w, p.Status, p)
}
func bind[I any](w http.ResponseWriter, r *http.Request, v *I) error {
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "DELETE" && reflect.TypeFor[I]() != reflect.TypeFor[Empty]() {
		if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
			return Fail(415, "Expected application/json")
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		d.DisallowUnknownFields()
		input := v
		err := d.Decode(&input)
		if err == nil && input != nil {
			err = d.Decode(new(any))
			if err == io.EOF {
				err = nil
			} else if err == nil {
				err = errors.New("multiple values")
			}
		}
		if err != nil || input == nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				return Fail(413, "JSON body exceeds 1 MiB")
			}
			return Fail(400, "Invalid JSON body")
		}
	}
	val := reflect.ValueOf(v).Elem()
	for i := 0; i < val.NumField(); i++ {
		f := val.Type().Field(i)
		if !f.IsExported() {
			continue
		}
		x := val.Field(i)
		if field, ok := x.Interface().(optionalField); ok {
			value, set := field.scalar()
			if !set {
				continue
			}
			x = value
		}
		if key := f.Tag.Get("query"); key != "" {
			if !x.CanSet() || x.Kind() != reflect.String {
				return fmt.Errorf("query field %s must be a writable string", f.Name)
			}
			x.SetString(r.URL.Query().Get(key))
		}
		for _, rule := range strings.Split(f.Tag.Get("validate"), ",") {
			k, s, _ := strings.Cut(rule, "=")
			if k == "" {
				continue
			}
			bound, err := strconv.Atoi(s)
			if k != "required" && ((k != "min" && k != "max") || err != nil) {
				return fmt.Errorf("invalid validation rule %q on %s", rule, f.Name)
			}
			var n int
			switch x.Kind() {
			case reflect.Int, reflect.Int64:
				n = int(x.Int())
			case reflect.String, reflect.Slice:
				n = x.Len()
			}
			if k == "required" && x.IsZero() || k == "min" && n < bound || k == "max" && n > bound {
				return Fail(422, f.Name+" failed "+rule)
			}
		}
	}
	if valid, ok := any(v).(interface{ Validate() error }); ok {
		return valid.Validate()
	}
	return nil
}
func Handle[I, O any](a *App, method, path, op, policy string, fn func(*Context, I) (O, error)) {
	status := 200
	if method == "POST" {
		status = 201
	}
	a.routes = append(a.routes, route{method, path, op, policy, status, reflect.TypeFor[I](), reflect.TypeFor[O]()})
	a.Mux.HandleFunc(method+" "+path, func(w http.ResponseWriter, r *http.Request) {
		c := &Context{Context: r.Context(), Request: r, Writer: w, App: a}
		if a.Redis != nil {
			user, err := c.identity()
			if err != nil {
				problem(w, err)
				return
			}
			c.User = user
		}
		if policy != "" {
			allow, ok := a.Policies[policy]
			if !ok || !allow(c) {
				code := 403
				if c.User.ID == "" {
					code = 401
				}
				problem(w, Fail(code, http.StatusText(code)))
				return
			}
		}
		var input I
		if err := bind(w, r, &input); err != nil {
			problem(w, err)
			return
		}
		out, err := fn(c, input)
		if err != nil {
			problem(w, err)
			return
		}
		respond(w, status, out)
	})
}
func (a *App) Handler() http.Handler {
	var h http.Handler = a.Mux
	for i := len(a.Middleware) - 1; i >= 0; i-- {
		h = a.Middleware[i](h)
	}
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { problem(w, Fail(403, "Cross-origin request denied")) }))
	safe := protection.Handler(h)
	allowHost := hostPolicy()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		log := &responseLog{ResponseWriter: w}
		w = log
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		w.Header().Set("Cache-Control", "private, no-store")
		defer func() {
			if e := recover(); e != nil {
				log.recoverRequest(id, e)
			}
			slog.Info("http", "id", id, "method", r.Method, "route", r.Pattern, "status", log.status, "elapsed", time.Since(start))
		}()
		probe := r.URL.Path == "/healthz" || r.URL.Path == "/readyz"
		if probe && r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			problem(w, Fail(405, "Method not allowed"))
			return
		}
		if !probe && !allowHost(r.Host) {
			problem(w, Fail(400, "Unrecognized host"))
			return
		}
		if r.URL.Path == "/healthz" {
			respond(w, 200, "ok")
			return
		}
		if r.URL.Path == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if a.DB == nil || a.Redis == nil || a.DB.PingContext(ctx) != nil || a.Redis.Ping(ctx).Err() != nil || (a.Mongo != nil && a.Mongo.Client().Ping(ctx, nil) != nil) {
				problem(w, Fail(503, "Unavailable"))
				return
			}
			respond(w, 200, "ready")
			return
		}
		safe.ServeHTTP(w, r)
	})
}
func (a *App) Run(mode string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if (mode == "serve" || mode == "worker") && os.Getenv("KILN_AUTO_MIGRATE") == "true" {
		if err := a.applyMigrations(ctx); err != nil {
			return err
		}
	}
	switch mode {
	case "contract":
		return a.Contract("web/generated")
	case "migrate":
		return a.applyMigrations(ctx)
	case "seed":
		if a.Seed != nil {
			return a.Seed(ctx)
		}
		return errors.New("define services.Seed")
	case "worker":
		return a.Work(ctx)
	case "serve":
		s := http.Server{MaxHeaderBytes: 64 << 10, Addr: Env("API_ADDR", "127.0.0.1:8080"), Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
		drained := make(chan error, 1)
		go func() {
			<-ctx.Done()
			stop, done := context.WithTimeout(context.Background(), 10*time.Second)
			defer done()
			drained <- s.Shutdown(stop)
		}()
		slog.Info("listening", "addr", s.Addr)
		err := s.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			return <-drained
		}
		return err
	}
	return fmt.Errorf("unknown command %q", mode)
}

// Hold a cross-process lock across both the SQL and Ent migration phases.
func (a *App) applyMigrations(ctx context.Context) error {
	if a.DB.Stats().MaxOpenConnections == 1 {
		return errors.New("migrations require at least two PostgreSQL connections for the lock and schema changes")
	}
	return Transaction(ctx, a.DB, func(lock *sql.Tx) error {
		if _, e := lock.ExecContext(ctx, "SELECT pg_advisory_xact_lock(4581371)"); e != nil {
			return e
		}
		if e := a.migrate(ctx); e != nil {
			return e
		}
		if a.Migrate != nil {
			return a.Migrate(ctx)
		}
		return nil
	})
}
