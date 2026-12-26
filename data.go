package kiln

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"net/http"
	"os"
	"strings"
	"time"
)

type Identity struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

func authKey(token string) string { return fmt.Sprintf("kiln:auth:%x", sha256.Sum256([]byte(token))) }
func (a *App) Token(ctx context.Context, u Identity, ttl time.Duration) (string, error) {
	if ttl <= 0 || u.ID == "" {
		return "", errors.New("identity and positive lifetime required")
	}
	token := rand.Text()
	return token, Put(ctx, a.Redis, authKey(token), u, ttl)
}
func sessionKey(token string) string {
	return fmt.Sprintf("kiln:session:%x", sha256.Sum256([]byte(token)))
}
func sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: "kiln", Value: value, Path: "/", HttpOnly: true, Secure: os.Getenv("KILN_ENV") == "production", SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}
func (c *Context) Login(u Identity) error {
	if u.ID == "" {
		return errors.New("session identity required")
	}
	token := rand.Text()
	body, err := json.Marshal(u)
	if err != nil {
		return err
	}
	_, err = c.App.Redis.TxPipelined(c, func(p redis.Pipeliner) error {
		if old, e := c.Request.Cookie("kiln"); e == nil && old.Value != "" {
			p.Del(c, sessionKey(old.Value))
		}
		p.Set(c, sessionKey(token), body, 24*time.Hour)
		return nil
	})
	if err != nil {
		return err
	}
	http.SetCookie(c.Writer, sessionCookie(token, 86400))
	return nil
}

// An explicit Authorization header always takes precedence. Invalid bearer
// credentials never silently authenticate a different browser identity.
func (c *Context) credential() (key string, bearer bool) {
	values := c.Request.Header.Values("Authorization")
	if len(values) > 0 {
		scheme, token, ok := strings.Cut(values[0], " ")
		if len(values) != 1 || !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
			return "", true
		}
		return authKey(token), true
	}
	if k, err := c.Request.Cookie("kiln"); err == nil && k.Value != "" {
		return sessionKey(k.Value), false
	}
	return "", false
}
func (c *Context) Logout() error {
	key, bearer := c.credential()
	if !bearer {
		http.SetCookie(c.Writer, sessionCookie("", -1))
	}
	if key == "" {
		return nil
	}
	return c.App.Redis.Del(c, key).Err()
}
func (c *Context) identity() (Identity, error) {
	key, _ := c.credential()
	if key == "" {
		return Identity{}, nil
	}
	u, e := Get[Identity](c, c.App.Redis, key)
	if errors.Is(e, redis.Nil) {
		return Identity{}, nil
	}
	return u, e
}
func Put[T any](ctx context.Context, r *redis.Client, key string, v T, ttl time.Duration) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return r.Set(ctx, key, b, ttl).Err()
}
func Get[T any](ctx context.Context, r *redis.Client, key string) (T, error) {
	var v T
	b, e := r.Get(ctx, key).Bytes()
	if e != nil {
		return v, e
	}
	return v, json.Unmarshal(b, &v)
}

var limitScript = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end; return n`)

func (a *App) Limit(ctx context.Context, key string, max int, window time.Duration) error {
	if max < 1 || window < time.Millisecond || key == "" {
		return errors.New("rate limit requires a key, positive maximum and window of at least 1ms")
	}
	n, e := limitScript.Run(ctx, a.Redis, []string{"kiln:limit:" + key}, window.Milliseconds()).Int()
	if e != nil {
		return e
	}
	if n > max {
		return Fail(429, "Too many requests")
	}
	return nil
}
func Transaction(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit()
}

type Documents[T any] struct{ *mongo.Collection }

func Collection[T any](db *mongo.Database, name string) Documents[T] {
	return Documents[T]{db.Collection(name)}
}
func (d Documents[T]) Index(ctx context.Context, keys bson.D, unique bool) error {
	_, e := d.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: keys, Options: options.Index().SetUnique(unique)})
	return e
}
func (d Documents[T]) Save(ctx context.Context, filter bson.D, doc T) error {
	_, e := d.ReplaceOne(ctx, filter, doc, options.Replace().SetUpsert(true))
	return e
}
func (d Documents[T]) Find(ctx context.Context, filter bson.D) ([]T, error) {
	c, e := d.Collection.Find(ctx, filter)
	return readAll[T](ctx, c, e)
}
func Aggregate[T any](ctx context.Context, c *mongo.Collection, p mongo.Pipeline) ([]T, error) {
	cursor, e := c.Aggregate(ctx, p)
	return readAll[T](ctx, cursor, e)
}
func readAll[T any](ctx context.Context, c *mongo.Cursor, e error) ([]T, error) {
	if e != nil {
		return nil, e
	}
	defer c.Close(ctx)
	rows := []T{}
	e = c.All(ctx, &rows)
	return rows, e
}
