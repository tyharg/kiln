<img src="jug.svg" width="64" alt="Kiln jug">

# Kiln

Write a Go method, put its controller in the right folder, and call it from a React page rendered by Kiln. Kiln generates typed dependency wiring, HTTP routes, OpenAPI 3.1, and separate server and browser clients.

**v0.4 · Experimental.** Use this release for prototypes. The API and generated project layout can change. Review access policies and migration plans before use with real customer data.

[Kiln Docs](https://tyharg.com/kiln/) · [Quickstart](https://tyharg.com/kiln/quickstart/) · [Command line](https://tyharg.com/kiln/cli/) · [Hot reload](https://tyharg.com/kiln/reload/) · [Offline guide](docs/guide.md) · [Build a feature](docs/tutorial.md) · [Architecture](docs/architecture.md) · [Storage and jobs](docs/data.md) · [Deployment](docs/deployment.md) · [Loam storefront](https://github.com/tyharg/kiln-storefront)

## Start a full-stack project

Use macOS or Linux, Go 1.25.6 or later, Node 24.22.3 or later in the 24.x line, npm, and Docker with Compose. Put your Go bin directory on PATH.

```sh
go install github.com/tyharg/kiln/cmd/kiln@latest
export PATH="$(go env GOPATH)/bin:$PATH"
kiln new myapp
cd myapp
kiln generate resource Product name:string price:decimal
kiln db migrate
kiln dev
```

Open [the generated products page](http://localhost:3000/products). Kiln starts PostgreSQL and Redis on loopback. The Go API runs on port 8080, and the web app proxies /api/v1. The generated catalog is readable immediately. Writes require an admin identity. See the [tutorial](docs/tutorial.md) for a local test identity.

To use existing databases, set both DATABASE_URL and REDIS_URL in your shell or the application's ignored .env file. Shell variables win. Use separate databases and Redis namespaces per application. Run one local project at a time on the default ports.

## Edit and save

Run `kiln s` and leave the page open. CSS updates in place. Compatible React client edits preserve state. Go and server page edits trigger a browser reload. If compilation fails, the last successful build stays available while you fix the error.

Upgrading an app? Follow the [v0.4 upgrade steps](https://tyharg.com/kiln/reload/). Browser users will need to sign in again.

## Command line

Run `kiln` to browse commands or `kiln help generate` for generators. Use `kiln s --web` to start without Docker. Project commands work from nested directories.

| Command | Behavior |
|---|---|
| `kiln check --deploy` | Checks production settings offline and reports missing or unsafe values |
| `kiln doctor` | Checks tools, dependencies, server wiring and database configuration |
| `kiln g scaffold Book title:string --dry-run` | Previews resource files without writing |
| `kiln g controller Reports` | Adds GET /api/v1/reports |
| `kiln g page 'authors/[name]'` | Creates a dynamic server-rendered page |
| `kiln g migration add_book_index` | Creates a timestamped SQL file |
| `kiln db:status` | Reads SQL migration status from PostgreSQL |
| `kiln routes -g books --json` | Filters API and page routes for scripts |
| `kiln test --race` | Runs Go tests with race detection, web tests and TypeScript checks |
| `kiln build` | Builds the API and production web bundle |
| `kiln completion zsh` | Prints a shell completion script |
| `kiln setup` | Starts local dependencies, generates the contract, installs the web app and migrates |
| `kiln dev --web` | Installs missing web dependencies and starts only the web server. No Docker or data stores needed for static pages. |
| `kiln dev` | Runs the Kiln web watcher, the API and a worker, rebuilding Go on application changes |
| `kiln g service Inventory` | Creates a discoverable service |
| `kiln g resource Product name:string price:decimal` | Creates an Ent schema, service, controller, CRUD page and test |
| `kiln sync` | Rebuilds the composition root and API clients |
| `kiln fmt` | Applies Go import fixes and resolves missing named application exports in TypeScript pages |
| `kiln routes`, `kiln services`, `kiln models` | Inspects the application |
| `kiln db generate`, `kiln db migrate`, `kiln db seed` | Regenerates Ent, applies SQL and Ent changes, or runs your Seed function |
| `kiln add mongodb` | Enables the local MongoDB profile |
| `kiln add payload` | Installs the optional editorial CMS |
| `kiln infra init aws` or `kiln infra init azure` | Writes editable Terraform for that cloud |

## Documentation

Read [Kiln Docs](https://tyharg.com/kiln/) or open [the guide in a running app](http://127.0.0.1:3000/docs/quickstart). The built-in guide includes search, a book catalog tutorial and troubleshooting. Its pages live in web/app/docs and can be edited or removed like other routes.

## Standalone web runtime

Kiln owns filesystem routing, layouts, streaming SSR, browser hydration, and the API proxy. Node runs the web server. React renders components. esbuild runs during development and compilation. A production build requires no external web framework or build service.

Run `npm --prefix web run build` followed by `npm --prefix web start`. Use a separate Go API and worker for data-backed pages. Set `PORT`, `KILN_HOST` and `API_ORIGIN` when starting the web process. See [runtime conventions](docs/architecture.md) for page modules and client boundaries.

For development against an unpublished Kiln checkout, build the CLI locally and set `KILN_LOCAL` to its absolute source directory when running `kiln new`. This adds an explicit local Go module replacement. Remove that replacement before distributing the app.

## Contributing

Run `go test -race ./...` and `go vet ./...`. Integration tests run when TEST_DATABASE_URL is set. Provide disposable PostgreSQL, Redis and MongoDB instances with TEST_DATABASE_URL, REDIS_URL and MONGODB_URI. Tests write data. Build the CLI with `go build ./cmd/kiln`.

MIT © tyharg.
