# Data, jobs and editorial content

## Configuration

Use an ignored .env file at the application root for local CLI commands. Use actual environment variables for standalone processes. Never put secrets in NEXT_PUBLIC variables.

| Variable | Role |
|---|---|
| DATABASE_URL | PostgreSQL connection URL with TLS in production |
| REDIS_URL | Redis URL, including credentials and TLS when remote |
| MONGODB_URI | Optional MongoDB connection URL |
| MONGO_DATABASE | Go document database, default kiln |
| PAYLOAD_DATABASE_URI | Separate MongoDB database for editorial collections |
| PAYLOAD_SECRET | Random persistent CMS secret |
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

Register a handler in services.Configure using `a.Jobs["order.paid"] = func(ctx context.Context, eventID int64, data json.RawMessage) error { ... }`. The worker leases pending Postgres rows and publishes their IDs to the kiln:jobs Redis Stream. It retries failed jobs with exponential delays. After six failed attempts a row is retained for inspection. Use eventID as an idempotency key for external providers. A crash after sending a message can cause duplicate delivery.

```sql
SELECT id, kind, last_error FROM kiln_outbox WHERE NOT done AND attempts >= 6;
-- After correcting the failure, retry one selected event.
UPDATE kiln_outbox SET attempts=0, due=now() WHERE id=123 AND NOT done;
```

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

Commit local edits before installing. Payload is optional. It uses Node 24.22.3 or newer in the 24.x line. In a clean Kiln app with an unused admin path and no root catch-all:

```sh
printf 'PAYLOAD_SECRET=%s\n' "$(openssl rand -hex 32)" >> .env
kiln add payload
kiln setup
kiln dev
```

The installer moves web/app into a (site) route group, adds a separate (payload) root layout, and wraps the Next configuration. Review any path aliases pointing directly into web/app. The default local content database is kiln_content. Set PAYLOAD_DATABASE_URI for external hosting. Visit /admin on a trusted local connection and create the first editor before exposing the site. Publish a page with path /about. Static application routes take precedence. Reads of published pages honor access control. The CMS exposes its REST endpoints under /cms-api and supports editors, drafts, media and simple text pages. Extend payload.config.ts for more elaborate blocks and editorial workflows. Configure persistent media storage before deploying uploads across replicas.
