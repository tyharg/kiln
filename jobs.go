package kiln

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Job must be idempotent. The same event ID can arrive more than once.
type Job func(context.Context, int64, json.RawMessage) error

func (a *App) migrate(ctx context.Context) error {
	return Transaction(ctx, a.DB, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(4581372);
 CREATE TABLE IF NOT EXISTS kiln_migrations(name text PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS kiln_outbox(id bigserial PRIMARY KEY,kind text NOT NULL,body jsonb NOT NULL,attempts int NOT NULL DEFAULT 0,due timestamptz DEFAULT now(),done boolean DEFAULT false, last_error text);`)
		if err != nil {
			return err
		}
		files, e := filepath.Glob("db/migrations/*.sql")
		if e != nil {
			return e
		}
		for _, name := range files {
			result, e := tx.ExecContext(ctx, "INSERT INTO kiln_migrations VALUES($1) ON CONFLICT DO NOTHING", name)
			if e != nil {
				return e
			}
			if n, _ := result.RowsAffected(); n == 0 {
				continue
			}
			b, e := os.ReadFile(name)
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, string(b)); e != nil {
				return fmt.Errorf("%s: %w", name, e)
			}
		}
		return nil
	})
}
func Emit(ctx context.Context, tx *sql.Tx, kind string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO kiln_outbox(kind,body) VALUES($1,$2)", kind, string(b))
	return err
}

const stream = "kiln:jobs"

// PostgreSQL owns the retry clock. An expired lease republishes the ID even
// when Redis restarts or a worker exits between receiving and acknowledging.
func (a *App) dispatch(ctx context.Context) error {
	rows, err := a.DB.QueryContext(ctx, `UPDATE kiln_outbox SET due=now()+interval '30 seconds' WHERE id IN
 (SELECT id FROM kiln_outbox WHERE NOT done AND attempts<6 AND due<=now() ORDER BY id LIMIT 50 FOR UPDATE SKIP LOCKED) RETURNING id,attempts`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var attempt int
		if err = rows.Scan(&id, &attempt); err != nil {
			return err
		}
		if err = a.Redis.XAdd(ctx, &redis.XAddArgs{Stream: stream, MaxLen: 10000, Approx: true, Values: map[string]any{"id": id, "attempt": attempt}}).Err(); err != nil {
			return err
		}
	}
	return rows.Err()
}
func invokeJob(ctx context.Context, fn Job, id int64, body json.RawMessage) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("job handler panicked")
		}
	}()
	return fn(ctx, id, body)
}

func (a *App) perform(ctx context.Context, id int64, attempt int) error {
	return Transaction(ctx, a.DB, func(tx *sql.Tx) error {
		var kind string
		var body []byte
		e := tx.QueryRowContext(ctx, "SELECT kind,body FROM kiln_outbox WHERE id=$1 AND NOT done AND attempts<6 AND attempts=$2 FOR UPDATE SKIP LOCKED", id, attempt).Scan(&kind, &body)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		handler, ok := a.Jobs[kind]
		if !ok {
			e = fmt.Errorf("no handler for %s", kind)
		} else {
			e = invokeJob(ctx, handler, id, body)
		}
		if e != nil {
			slog.Warn("retry", "id", id, "kind", kind, "attempt", attempt+1, "error_type", fmt.Sprintf("%T", e))
			_, e = tx.ExecContext(ctx, `UPDATE kiln_outbox SET attempts=attempts+1,last_error=$2,due=now()+power(2,attempts)*interval '1 second' WHERE id=$1`, id, e.Error())
			return e
		}
		_, e = tx.ExecContext(ctx, "UPDATE kiln_outbox SET done=true,last_error=NULL WHERE id=$1", id)
		return e
	})
}
func (a *App) Work(ctx context.Context) error {
	delay := time.Second
	for ctx.Err() == nil {
		err := a.workBatch(ctx)
		if err == nil {
			delay = time.Second
			continue
		}
		var sqlErr *pq.Error
		if errors.As(err, &sqlErr) {
			if sqlErr.Code == "42P01" {
				return errors.New("job tables missing. Run kiln db migrate before starting the worker")
			}
			if sqlErr.Code.Class() == "42" {
				return fmt.Errorf("worker database error (%s)", sqlErr.Code)
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		slog.Warn("worker unavailable", "retry_in", delay, "error_type", fmt.Sprintf("%T", err))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(30*time.Second, delay*2)
	}
	return nil
}

func (a *App) workBatch(ctx context.Context) error {
	if err := a.dispatch(ctx); err != nil {
		return err
	}

	messages, e := a.Redis.XRead(ctx, &redis.XReadArgs{Streams: []string{stream, "0"}, Count: 50, Block: time.Second}).Result()
	if errors.Is(e, redis.Nil) {
		return nil
	}
	if e != nil {
		return e
	}
	for _, s := range messages {
		for _, m := range s.Messages {
			id, e1 := strconv.ParseInt(fmt.Sprint(m.Values["id"]), 10, 64)
			attempt, e2 := strconv.Atoi(fmt.Sprint(m.Values["attempt"]))
			// A legacy message has no generation. SQL will republish it at lease expiry.
			if e1 == nil && e2 == nil && id > 0 && attempt >= 0 {
				if err := a.perform(ctx, id, attempt); err != nil {
					return err
				}
			} else {
				slog.Warn("discard invalid job notification", "stream_id", m.ID)
			}
			if err := a.Redis.XDel(ctx, stream, m.ID).Err(); err != nil {
				return err
			}
		}
	}
	return nil
}
