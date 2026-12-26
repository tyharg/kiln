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

## Kiln web runtime

The Go module embeds the runtime sources under `webkit/`. Contract generation writes them into `web/generated/kiln/`. Do not edit that directory by hand. The CLI and the application's Go module should use the same Kiln version. The Go command only writes files. Node serves the application independently.

From the app root, `npm --prefix web run build` checks TypeScript, discovers pages and builds a Node entry point at `web/.kiln/server.mjs` plus CSS and an optional browser bundle. The Node process runs from the web directory. Only public files and the explicitly mapped browser assets are served. The SSR bundle stays private. Run `npm --prefix web test` for routing, request isolation and streaming tests.

### Pages and layouts

Use `web/app/page.tsx` for the root, `products/[slug]/page.tsx` for a dynamic segment and `[...path]/page.tsx` for a nonempty tail. Parenthesized directories group routes without consuming URL segments. Static segments take precedence, then parameters and finally catch-alls. Duplicate patterns fail compilation. Each enclosing `layout.tsx` wraps the nested content. The root layout supplies the document. Export a static metadata object with title and description to set the document head.

```tsx
import { publicApi } from "@/generated/server"
import { notFound } from "@/generated/kiln/request"
import { ApiError } from "@/generated/api"

export default async function Detail({params}: {params: {slug: string}}) {
  const product = await publicApi.productsShow(params.slug).catch(error => {
    if (error instanceof ApiError && error.status === 404) notFound()
    throw error
  })
  return <h1>{product.name}</h1>
}
```

Kiln calls the page with plain params and searchParams objects. Await essential data there, before the status is committed. Use `redirect("/account")` for a local 303 response. Put slow secondary work inside an async child under React Suspense. Kiln pipes the shell as soon as React reports it ready. A late error cannot change the HTTP status. The 30-second render budget includes the initial page call. A timeout before headers yields 504. Set KILN_RENDER_TIMEOUT_MS to override it. Generated server clients receive the request abort signal. Pass requestSignal() to custom fetch calls to cancel their work on timeout or disconnect.

A page can also export an async `action(form: URLSearchParams, props)` returning JSX for same-origin URL-encoded POST requests up to 1 MiB. Actions require an Origin matching Host. They must check authorization themselves. Go policies apply to Go handlers. All browser API calls under `/api/v1/` pass through the fixed upstream configured at runtime.

### Browser boundaries

Mark interactive modules with a leading `"use client"` directive. Export React components and TypeScript types only. Put helpers in separate modules. Each exported component receives JSON-compatible props, renders HTML on the server and hydrates in its own custom element. Avoid passing functions, JSX children, class instances or secrets across the boundary. The browser loads one shared bundle of client modules. Navigation uses document requests. This release has no Flight transport or client-side navigation cache.

The build rejects server SDK imports from client modules. Server pages can call publicApi without credentials or create a per-request client using `await serverApi()`. AsyncLocalStorage isolates incoming requests. Only the kiln and guest cookies are forwarded to the configured API origin. Never store an authenticated client at module scope.

In development a loopback supervisor owns the listening socket and an EventSource stream at /_kiln/events. Each rebuild creates a private bundle directory. A new SSR process binds an ephemeral port and acknowledges readiness over IPC before the supervisor switches requests to it. The old server drains pending requests. A compile error leaves the previous process in service.

Stylesheets swap after loading. Client modules with compatible exports register with a shared React Refresh runtime. Server changes, missed revisions and incompatible boundaries reload the document. Only GET documents receive the reload client, so form submissions cannot be replayed by a file edit. Production builds omit the event stream and refresh runtime.

The CLI samples the application and Ent schema trees plus go.mod and go.sum every 350 ms. On a change it regenerates bindings and compiles a replacement before stopping the API and worker. The web supervisor waits for the Go readiness marker before announcing the new application. A successful compile followed by a failed startup can still interrupt development. No migration is applied by the watcher.

Use named exports in web/components, lib and hooks. After installing npm dependencies, kiln fmt resolves unambiguous missing names under web/app. It leaves duplicate names unresolved and excludes the generated server client from client components. Review generated import edits before committing.
