# Data, jobs and editorial content

## Configuration

Use an ignored .env file at the application root for local CLI commands. Use actual environment variables for standalone processes. Keep credentials out of browser code.

| Variable | Role |
|---|---|
| DATABASE_URL | PostgreSQL connection URL with TLS in production |
| REDIS_URL | Redis URL, including credentials and TLS when remote |
| MONGODB_URI | Optional MongoDB connection URL |
| MONGO_DATABASE | Go document database, default kiln |
| PAYLOAD_DATABASE_URI | Separate MongoDB database for editorial collections |
| PAYLOAD_SECRET | Random persistent CMS secret |
| PAYLOAD_EDITOR_TOKEN | Separate random credential for the optional page editor |
| KILN_ALLOWED_HOSTS | Comma-separated exact web and API hostnames without ports |
| KILN_ENV | Set production to require explicit SQL and Redis URLs and secure session cookies |
| KILN_AUTO_MIGRATE | Set true for serialized additive migrations on startup |

## Postgres

Define fields and edges in ent/schema. Run `kiln db generate` and review the model diff. `kiln db migrate` applies pending db/migrations/*.sql scripts in lexical order, then runs Ent's additive Schema.Create. Each SQL migration filename runs once. Do not edit applied files. Save production backups before changing schemas. The migration lock spans both phases, which commit separately. For reviewed SQL-only deployments, generate and review migrations ahead of time and disable automatic migration.

Use a typed *ent.Client for reads. For a write that must emit a durable event, use a SQL transaction.

```go
return kiln.Transaction(ctx, s.App.DB, func(tx *sql.Tx) error {
    if _, err := tx.ExecContext(ctx, "UPDATE orders SET paid=true WHERE id=$1", id); err != nil {
        return err
    }
    return kiln.Emit(ctx, tx, "order.paid", id)
})
```

## Background processing

Register a handler in services.Configure using `a.Jobs["order.paid"] = func(ctx context.Context, eventID int64, data json.RawMessage) error { ... }`. The worker leases pending Postgres rows and publishes their IDs and attempt numbers to the kiln:jobs Redis Stream. A stale notification cannot run a later attempt. Failed jobs retry after exponential delays. Drain older workers when upgrading. Legacy notifications without attempt numbers are discarded and republished after their SQL lease expires. After six failed attempts a row is retained for inspection. Use eventID as an idempotency key for external providers. A crash after sending a message can cause duplicate delivery.

```sql
SELECT id, kind, last_error FROM kiln_outbox WHERE NOT done AND attempts >= 6;
-- After correcting the failure, retry one selected event.
UPDATE kiln_outbox SET attempts=0, due=now() WHERE id=123 AND NOT done;
```

Browser sign-in rotates the session identifier and removes the old session in a Redis transaction. Sessions expire after 24 hours. The cookie is HttpOnly, SameSite=Lax and Secure in production. An explicit Authorization header takes precedence, even when invalid. Logout revokes the presented credential. Version 0.4 separates new sessions from bearer keys, so existing browser users need to sign in again.

Worker handlers should be idempotent. A handler panic consumes a retry attempt. A temporary store failure backs off from one second to 30 seconds. If the outbox schema is missing, run `kiln db migrate` before restarting the worker.

Use a dedicated Redis database per application. Configure persistence and a no-eviction policy for sessions and jobs. Cache helpers are kiln.Put and kiln.Get[T]. App.Limit implements a fixed-window counter. This release shares one Redis connection pool. Avoid filling it with unbounded cached content.

## MongoDB

Run `kiln add mongodb` then `kiln setup`. For external services set MONGODB_URI. Application documents use the official driver's BSON filters.

```go
type Story struct { Slug string `bson:"slug"` }
stories := kiln.Collection[Story](a.Mongo, "stories")
err := stories.Index(ctx, bson.D{{Key:"slug", Value:1}}, true)
if err != nil { return err }
return stories.Save(ctx, bson.D{{Key:"slug", Value:"hello"}}, Story{"hello"})
```

Find returns a typed slice. Use kiln.Aggregate[T] for aggregation projections. Go collections and Payload collections have separate ownership. Coordinate cross-store changes through idempotent events.

## Payload

The optional add-on runs Payload's Local API and MongoDB adapter inside Kiln's server bundle. The built-in page editor uses one shared editorial credential. It does not expose Payload's full administration console, REST API or upload UI. Start with a free /admin route and no competing root catch-all. Use a supported Node 24.x release (24.22.3 or later).

```sh
umask 077
printf 'PAYLOAD_SECRET=%s\n' "$(openssl rand -hex 32)" >> .env
printf 'PAYLOAD_EDITOR_TOKEN=%s\n' "$(openssl rand -hex 32)" >> .env
kiln add payload
kiln setup
kiln dev
```

Store the editor token separately from the CMS secret and rotate it to revoke access. Keep /admin behind HTTPS and an operator access policy outside local development. Use /admin to load, save or publish a page at /about. The server compares the submitted token before reading drafts or writing content. The public catch-all reads published pages with access checks enabled. Application routes take precedence.

The default database is kiln_content. Supply PAYLOAD_DATABASE_URI for external MongoDB. This connection is independent of the Go document client. Payload core may install the environment parser @next/env transitively. Neither the web server nor the editor loads a Next.js application.
