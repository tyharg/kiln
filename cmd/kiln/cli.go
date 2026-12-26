package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const docsURL = "https://tyharg.com/kiln/"

func main() {
	defer func() {
		if e := recover(); e != nil {
			fmt.Fprintln(os.Stderr, "kiln:", e)
			os.Exit(1)
		}
	}()
	root := cli()
	args := normalizeArgs(os.Args[1:])
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "kiln:", err)
		os.Exit(2)
	}
}

func normalizeArgs(args []string) []string {
	if len(args) > 0 {
		if sub, ok := strings.CutPrefix(args[0], "db:"); ok {
			args = append([]string{"db", sub}, args[1:]...)
		}
	}
	return args
}

func step(action, detail string) {
	label := fmt.Sprintf("%10s", action)
	if stat, err := os.Stderr.Stat(); err == nil && stat.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb" {
		if _, off := os.LookupEnv("NO_COLOR"); !off {
			label = "\033[1;36m" + label + "\033[0m"
		}
	}
	fmt.Fprintln(os.Stderr, label, " ", detail)
}

// Use the nearest app even when invoked from a nested page or controller.
func projectRoot(dir string) string {
	for {
		if exists(filepath.Join(dir, "go.mod")) && exists(filepath.Join(dir, "web/package.json")) && exists(filepath.Join(dir, "app/services")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func enterApp() {
	dir, err := os.Getwd()
	must(err)
	root := projectRoot(dir)
	if root == "" {
		panic("no Kiln app found. Run inside a project or start with `kiln new myapp`.")
	}
	must(os.Chdir(root))
	load()
	if exists("mongo.enabled") && os.Getenv("MONGODB_URI") == "" && os.Getenv("KILN_ENV") != "production" {
		must(os.Setenv("MONGODB_URI", "mongodb://127.0.0.1:27017/kiln"))
	}
}

func action(use, short string, args cobra.PositionalArgs, fn func([]string)) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: args, Run: func(_ *cobra.Command, a []string) { fn(a) }}
}
func appAction(use, short string, fn func()) *cobra.Command {
	return action(use, short, cobra.NoArgs, func(_ []string) { enterApp(); fn() })
}

func cli() *cobra.Command {
	root := &cobra.Command{Use: "kiln", Short: "Build Go and React applications", Version: version,
		Long:          "Kiln " + version + "  ·  Go + React\n\n  kiln new library\n  cd library\n  kiln server --web\n\nDocs  " + docsURL,
		SilenceErrors: true, SilenceUsage: true, SuggestionsMinimumDistance: 2}
	root.SetVersionTemplate("{{.Version}}\n")
	root.AddGroup(&cobra.Group{ID: "app", Title: "Application:"}, &cobra.Group{ID: "code", Title: "Code and data:"}, &cobra.Group{ID: "inspect", Title: "Inspection:"})
	add := func(group string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = group
			root.AddCommand(c)
		}
	}
	newCmd := action("new NAME", "Create a project with an API, web app and guide", cobra.ExactArgs(1), func(a []string) { newApp(a[0]) })
	newCmd.Example = "  kiln new library"
	var web bool
	setupCmd := appAction("setup", "Install dependencies and migrate the database", func() {
		if web {
			installWeb()
			return
		}
		setup()
	})
	setupCmd.Flags().BoolVar(&web, "web", false, "Install only the frontend dependencies")
	add("app", newCmd, setupCmd, serverCmd(), buildCmd(), testCmd())

	syncCmd := appAction("sync", "Regenerate wiring, OpenAPI and typed clients", func() { syncApp(); step("updated", "Go wiring and web/generated") })
	format := appAction("fmt", "Resolve imports, format Go and sync clients", func() {
		autoImports()
		syncApp()
		if exists("web/node_modules/typescript") && exists("web/kiln-imports.mjs") {
			c := command("node", "kiln-imports.mjs")
			c.Dir = "web"
			must(c.Run())
		}
	})
	db := &cobra.Command{Use: "db", Short: "Manage schemas, migrations and seed data", Example: "  kiln db migrate\n  kiln db:seed"}
	db.AddCommand(appAction("status", "List applied and pending SQL migrations", migrationStatus))
	db.AddCommand(appAction("generate", "Regenerate the Ent client and API", func() { generateEnt(); syncApp() }))
	for name, desc := range map[string]string{"migrate": "Apply pending SQL and Ent schema changes", "seed": "Run the application's seed function"} {
		db.AddCommand(appAction(name, desc, func() { infra(); syncApp(); run("go", "run", "./cmd/server", name) }))
	}
	addons := &cobra.Command{Use: "add", Short: "Install optional integrations"}
	addons.AddCommand(appAction("mongodb", "Enable MongoDB for development", func() { write("mongo.enabled", ""); step("enabled", "MongoDB") }), appAction("payload", "Install the optional Payload CMS", payload))
	cloud := &cobra.Command{Use: "infra", Short: "Create cloud deployment templates"}
	initCmd := action("init [aws|azure]", "Write Terraform files without provisioning resources", cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), func(a []string) {
		copyTree("cloud/"+a[0], "infrastructure/"+a[0])
		copyTree("cloud/common", "infrastructure/"+a[0])
	})
	initCmd.ValidArgs = []string{"aws", "azure"}
	cloud.AddCommand(initCmd)
	gen := generatorCmd()
	for _, group := range []*cobra.Command{gen, db, addons, cloud} {
		group.Args = func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			hint := "Try " + c.CommandPath() + " --help."
			if choices := c.SuggestionsFor(args[0]); len(choices) > 0 {
				hint = "Did you mean " + c.CommandPath() + " " + choices[0] + "?"
			}
			return fmt.Errorf("unknown command %q for %s. %s", args[0], c.CommandPath(), hint)
		}
		group.RunE = func(c *cobra.Command, _ []string) error { return c.Help() }
	}
	add("code", gen, db, syncCmd, format, addons, cloud)
	add("inspect", doctorCmd(), inspectCmd("routes"), inspectCmd("services"), inspectCmd("models"),
		action("docs", "Print the online developer guide URL", cobra.NoArgs, func([]string) { fmt.Println(docsURL) }),
		action("version", "Print the CLI version", cobra.NoArgs, func([]string) { fmt.Println(version) }))
	return root
}

func checkPort(addr, flag string) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		panic(fmt.Sprintf("cannot listen on %s. Choose another port with %s (%v)", addr, flag, err))
	}
	must(listener.Close())
}

func serverCmd() *cobra.Command {
	var web bool
	var port, api int
	cmd := appAction("server", "Run the development server and watch for changes", func() {
		if os.Getenv("KILN_ENV") == "production" || os.Getenv("NODE_ENV") == "production" {
			panic("development server disabled in production. Run kiln build and start the compiled services")
		}
		if port != 0 {
			must(os.Setenv("PORT", fmt.Sprint(port)))
		}
		if api != 0 {
			addr := fmt.Sprintf("127.0.0.1:%d", api)
			must(os.Setenv("API_ADDR", addr))
			must(os.Setenv("API_ORIGIN", "http://"+addr))
		}
		active := os.Getenv("PORT")
		if active == "" {
			active = "3000"
		}
		host := os.Getenv("KILN_HOST")
		if host == "" {
			host = "127.0.0.1"
		}
		webAddr := net.JoinHostPort(host, active)
		checkPort(webAddr, "--port")
		if !web {
			apiAddr := os.Getenv("API_ADDR")
			if apiAddr == "" {
				apiAddr = "127.0.0.1:8080"
			}
			_, apiPort, err := net.SplitHostPort(apiAddr)
			must(err)
			if active == apiPort {
				panic("web and API ports must be different")
			}
			checkPort(apiAddr, "--api-port")
			step("api", apiAddr)
		}
		step("web", "http://"+webAddr)
		step("docs", "http://"+webAddr+"/docs")
		if web {
			webDev()
			return
		}
		dev()
	})
	cmd.Aliases = []string{"s", "dev", "serve", "runserver"}
	cmd.Example = "  kiln s --web -p 3100\n  kiln server --api-port 8181"
	cmd.Flags().BoolVar(&web, "web", false, "Run only the web server, without Docker")
	cmd.Flags().IntVarP(&port, "port", "p", 0, "Web port (default 3000 or PORT)")
	cmd.Flags().IntVar(&api, "api-port", 0, "Local Go API port (default 8080 or API_ADDR)")
	cmd.MarkFlagsMutuallyExclusive("web", "api-port")
	cmd.PreRunE = func(c *cobra.Command, _ []string) error {
		for flag, n := range map[string]int{"port": port, "api-port": api} {
			if c.Flags().Changed(flag) && (n < 1 || n > 65535) {
				return fmt.Errorf("--%s must be between 1 and 65535", flag)
			}
		}
		if api != 0 && api == port {
			return fmt.Errorf("web and API ports must be different")
		}
		return nil
	}
	return cmd
}

func buildCmd() *cobra.Command {
	var web, api bool
	c := appAction("build", "Compile the API and production web bundle", func() {
		if !web {
			syncApp()
			step("build", ".kiln/server")
			run("go", "build", "-o", ".kiln/server", "./cmd/server")
		}
		if !api {
			step("build", "web/.kiln")
			run("npm", "--prefix", "web", "run", "build")
		}
	})
	c.Flags().BoolVar(&web, "web", false, "Build only the web app")
	c.Flags().BoolVar(&api, "api", false, "Build only the API and worker")
	c.MarkFlagsMutuallyExclusive("web", "api")
	return c
}

func testCmd() *cobra.Command {
	var web, api, race bool
	var pattern string
	c := appAction("test", "Run Go tests, web tests and TypeScript checks", func() {
		if !web {
			args := []string{"go", "test"}
			if race {
				args = append(args, "-race")
			}
			if pattern != "" {
				args = append(args, "-run", pattern)
			}
			run(append(args, "./...")...)
		}
		if !api {
			run("npm", "--prefix", "web", "test")
			run("npm", "--prefix", "web", "run", "check")
		}
	})
	c.Flags().BoolVar(&web, "web", false, "Only test the web app")
	c.Flags().BoolVar(&api, "api", false, "Only run Go tests")
	c.Flags().BoolVar(&race, "race", false, "Run Go with the race detector")
	c.Flags().StringVarP(&pattern, "run", "r", "", "Select Go tests by regular expression")
	c.MarkFlagsMutuallyExclusive("web", "api")
	c.MarkFlagsMutuallyExclusive("web", "race")
	c.MarkFlagsMutuallyExclusive("web", "run")
	return c
}
