# How Kiln works

## Compilation

The CLI parses Go declarations in app/services and app/controllers. A service called Inventory belongs in inventory_service.go. Its exported fields are dependencies. Use pointers to other service types or *kiln.App, *sql.DB, *ent.Client, *redis.Client and *mongo.Database. Mongo requires an enabled connection. Plain data types can live beside the service. Use one controller definition per route file and keep its methods together.

Kiln sorts the dependency graph and emits Go expressions into cmd/server/main.go. A missing dependency or cycle stops generation. The normal Go compiler checks action signatures. The contract command then inspects input and response types and emits web/generated/api.ts, server.ts and openapi.json. Keep generated files under version control. Use simple acyclic DTOs with explicit JSON names, primitives, nested structs and slices. Return empty slices instead of nil. Maps, custom JSON marshalers, and recursive Ent entities are outside the contract generator's supported types.

## HTTP

| Action | Method | Suffix |
|---|---|---|
| Index / Get | GET | collection |
| Show | GET | /{id} |
| Create / Post | POST | collection |
| Update | PATCH | /{id} |
| Patch | PATCH | collection |
| Delete | DELETE | /{id} |

A Post method in app/controllers/orders/by_id/cancel_controller.go binds POST /api/v1/orders/{id}/cancel. Give each controller a unique type name. SDK methods combine the lowercased controller stem and action, such as ordersCreate. POST returns 201. Other successes return 200.

Add a line such as `// Policy: admin` directly above a method. Unannotated actions are public. Unknown policies deny access. Register additional policies through services.Configure. Filter reads by the authenticated owner inside the service. The storefront demonstrates this with purchases.

Controllers and services are shared. Keep request state in *kiln.Context. Add standard HTTP middleware to App.Middleware. Every response defaults to private, no-store. Cross-origin protections run before routing. Errors are JSON problem details. Trace requests using X-Request-ID and structured Go logs. Liveness is /healthz. Readiness at /readyz checks PostgreSQL, Redis and configured MongoDB.

## Next.js

Next owns pages, layouts, React Server Components, loading boundaries and streaming. Fetch independent reads concurrently. The server SDK targets API_ORIGIN (default http://127.0.0.1:8080). Only serverApi forwards the Kiln session. publicApi omits credentials. The browser client uses same-origin URLs. The bundled rewrite is resolved at build time. Keep the API sidecar on loopback in the standard cloud deployment.

Use named exports in web/components, lib and hooks. After installing npm dependencies, kiln fmt resolves unambiguous missing names under web/app. It leaves duplicate names unresolved and excludes the generated server client from client components. Review generated import edits before committing.
