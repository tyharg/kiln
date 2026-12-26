// Kiln scaffolds and runs Go and React applications.
package main

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

//go:embed all:base all:addons all:cloud
var scaffold embed.FS

const version = "v0.2.1"

// A checkout build can supply its local source path with -ldflags.
var localSource string

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func exists(p string) bool { _, e := os.Stat(p); return e == nil }
func read(p string) []byte { b, e := os.ReadFile(p); must(e); return b }
func write(p, s string) {
	if strings.HasSuffix(p, ".go") {
		b, e := format.Source([]byte(s))
		if e != nil {
			panic(fmt.Errorf("%s: %w\n%s", p, e, s))
		}
		s = string(b)
	}
	if exists(p) && bytes.Equal(read(p), []byte(s)) {
		return
	}
	must(os.MkdirAll(filepath.Dir(p), 0755))
	must(os.WriteFile(p, []byte(s), 0644))
}
func create(p, s string) {
	if exists(p) {
		panic("already exists: " + p)
	}
	write(p, s)
}
func copyTree(dir, target string) {
	must(fs.WalkDir(scaffold, dir, func(p string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		out := strings.TrimSuffix(strings.TrimPrefix(p, dir+"/"), ".tmpl")
		if out == "ignore" {
			out = ".gitignore"
		}
		out = strings.ReplaceAll(out, "CATCHALL", "[...slug]")
		out = strings.ReplaceAll(out, "ADMINSLUG", "[[...segments]]")
		b, e := scaffold.ReadFile(p)
		must(e)
		create(filepath.Join(target, out), string(b))
		return nil
	}))
}
func command(args ...string) *exec.Cmd {
	c := exec.Command(args[0], args[1:]...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Stdin = os.Stdin
	return c
}
func run(args ...string) { must(command(args...).Run()) }
func load() {
	if !exists(".env") {
		return
	}
	for _, l := range strings.Split(string(read(".env")), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if ok && !strings.HasPrefix(k, "#") && os.Getenv(k) == "" {
			must(os.Setenv(k, strings.Trim(v, "\"'")))
		}
	}
}
func infra() {
	if os.Getenv("DATABASE_URL") != "" && os.Getenv("REDIS_URL") != "" {
		return
	}
	args := []string{"docker", "compose"}
	if _, e := exec.LookPath("docker-compose"); e == nil {
		args = []string{"docker-compose"}
	}
	if exists("mongo.enabled") {
		args = append(args, "--profile", "mongo")
	}
	run(append(args, "up", "-d", "--wait")...)
}
func generateEnt() {
	run("go", "get", "entgo.io/ent/cmd/ent@v0.14.5")
	run("go", "run", "entgo.io/ent/cmd/ent", "generate", "./ent/schema")
}
func setup() {
	infra()
	if exists("ent/schema") && !exists("ent/client.go") {
		generateEnt()
	}
	syncApp()
	tidyModule()
	installWeb()
	run("go", "run", "./cmd/server", "migrate")
}
func installWeb() {
	if exists("web/package-lock.json") {
		run("npm", "--prefix", "web", "ci")
	} else {
		run("npm", "--prefix", "web", "install")
	}
}
func webDev() {
	if !exists("web/generated/kiln/build.mjs") {
		syncApp()
	}
	if !exists("web/node_modules/esbuild") {
		installWeb()
	}
	node, err := exec.LookPath("node")
	must(err)
	must(os.Chdir("web"))
	must(syscall.Exec(node, []string{node, "generated/kiln/build.mjs", "--dev"}, os.Environ()))
}
func stamp() time.Time {
	var t time.Time
	for _, dir := range []string{"app", "ent/schema"} {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, e error) error {
			if e == nil {
				if i, e := d.Info(); e == nil && i.ModTime().After(t) {
					t = i.ModTime()
				}
			}
			return nil
		})
	}
	return t
}

// Wait for the local Go process and its stores before accepting SSR requests.
func waitForAPI(stop <-chan os.Signal) bool {
	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(addr)
	must(err)
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	origin := "http://" + net.JoinHostPort(host, port)
	if os.Getenv("API_ORIGIN") == "" {
		must(os.Setenv("API_ORIGIN", origin))
	}
	client := http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-stop:
			return false
		case <-deadline.C:
			panic("API did not become ready at " + origin + "/readyz within 30s. Check the API log and database connections.")
		case <-time.After(100 * time.Millisecond):
			resp, err := client.Get(origin + "/readyz")
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return true
				}
			}
		}
	}
}

func dev() {
	if !exists("web/node_modules") {
		setup()
	} else {
		infra()
		syncApp()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	start := func(args ...string) *exec.Cmd {
		c := command(args...)
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		must(c.Start())
		return c
	}
	end := func(c *exec.Cmd) { syscall.Kill(-c.Process.Pid, syscall.SIGTERM); c.Wait() }
	run("go", "build", "-o", ".kiln/server", "./cmd/server")
	api := start(".kiln/server")
	defer func() { end(api) }()
	if !waitForAPI(stop) {
		return
	}
	worker := start(".kiln/server", "worker")
	defer func() { end(worker) }()
	web := start("npm", "--prefix", "web", "run", "dev")
	defer end(web)
	previous := stamp()
	for {
		select {
		case <-stop:
			return
		case <-time.After(time.Second):
			if now := stamp(); now != previous {
				previous = now
				exe, _ := os.Executable()
				if command(exe, "sync").Run() == nil && command("go", "build", "-o", ".kiln/server", "./cmd/server").Run() == nil {
					end(api)
					end(worker)
					api = start(".kiln/server")
					worker = start(".kiln/server", "worker")
				}
			}
		}
	}
}
func main() {
	defer func() {
		if e := recover(); e != nil {
			fmt.Fprintln(os.Stderr, "kiln:", e)
			os.Exit(1)
		}
	}()
	args := append(os.Args[1:], "", "", "")
	cmd, x, y := args[0], args[1], args[2]
	if cmd == "new" {
		if !regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`).MatchString(x) {
			panic("expected a simple application name")
		}
		must(os.Mkdir(x, 0755))
		must(os.Chdir(x))
		copyTree("base", ".")
		write("go.mod", "module "+x+"\n\ngo 1.25.6\n\nrequire github.com/tyharg/kiln "+version+"\n")
		local := os.Getenv("KILN_LOCAL")
		if local == "" {
			local = localSource
		}
		if local != "" {
			if !filepath.IsAbs(local) || !exists(filepath.Join(local, "go.mod")) {
				panic("KILN_LOCAL must be an absolute Kiln source directory")
			}
			run("go", "mod", "edit", "-replace=github.com/tyharg/kiln="+local)
		}
		for _, dir := range []string{"app/controllers", "app/jobs", "app/policies", "db/migrations"} {
			must(os.MkdirAll(dir, 0755))
		}
		syncApp()
		tidyModule()
		fmt.Println("cd", x, "&& kiln dev --web")
		fmt.Println("Quickstart: /docs/quickstart  |  Full stack: kiln dev")
		return
	}
	load()
	if exists("mongo.enabled") && os.Getenv("MONGODB_URI") == "" && os.Getenv("KILN_ENV") != "production" {
		os.Setenv("MONGODB_URI", "mongodb://127.0.0.1:27017/kiln")
	}
	switch cmd {
	case "setup":
		setup()
	case "dev":
		switch x {
		case "--web":
			webDev()
		case "":
			dev()
		default:
			panic("usage: kiln dev [--web]")
		}
	case "sync":
		syncApp()
	case "fmt":
		autoImports()
		syncApp()
		if exists("web/node_modules/typescript") && exists("web/kiln-imports.mjs") {
			c := command("node", "kiln-imports.mjs")
			c.Dir = "web"
			must(c.Run())
		}
	case "routes", "services":
		wiring(cmd)
	case "models":
		list, _ := filepath.Glob("ent/schema/*.go")
		fmt.Println(strings.Join(list, "\n"))
	case "db":
		switch x {
		case "generate":
			generateEnt()
			syncApp()
		case "migrate", "seed":
			infra()
			syncApp()
			run("go", "run", "./cmd/server", x)
		default:
			panic("db generate|migrate|seed")
		}
	case "generate", "g":
		generate(x, y, args[3:len(args)-3])
	case "add":
		switch x {
		case "mongodb":
			write("mongo.enabled", "")
		case "payload":
			payload()
		default:
			panic("add mongodb|payload")
		}
	case "infra":
		if x != "init" || y != "aws" && y != "azure" {
			panic("infra init aws|azure")
		}
		copyTree("cloud/"+y, "infrastructure/"+y)
		copyTree("cloud/common", "infrastructure/"+y)
	case "version":
		fmt.Println(version)
	default:
		fmt.Println("kiln new NAME | setup | dev [--web] | sync | fmt | routes | services | models | generate resource NAME fields... | db generate|migrate|seed | add mongodb|payload | infra init aws|azure")
	}
}
