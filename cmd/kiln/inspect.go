package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

type inventory struct {
	routes   []routeInfo
	services []serviceInfo
}
type routeInfo struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Action string `json:"action"`
	Policy string `json:"policy"`
}
type serviceInfo struct {
	Name         string            `json:"name"`
	Dependencies map[string]string `json:"dependencies"`
}

// A group such as (shop) contributes a layout but no URL segment.
func pagePath(file string) string {
	parts := strings.Split(filepath.ToSlash(filepath.Dir(file)), "/")
	var url []string
	for _, part := range parts {
		if part == "." || (strings.HasPrefix(part, "(") && strings.HasSuffix(part, ")")) {
			continue
		}
		url = append(url, part)
	}
	return "/" + strings.Join(url, "/")
}
func webRoutes() []routeInfo {
	var pages []routeInfo
	must(filepath.WalkDir("web/app", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if d.Name() == "page.tsx" && d.Type().IsRegular() {
			file, err := filepath.Rel("web/app", path)
			if err != nil {
				return err
			}
			pages = append(pages, routeInfo{"PAGE", pagePath(file), path, ""})
		}
		return nil
	}))
	return pages
}
func inspectCmd(kind string) *cobra.Command {
	var asJSON, web, api bool
	var filter, method string
	desc := map[string]string{"routes": "List API actions and web pages", "models": "List Ent schema files", "services": "Show services and injected dependencies"}
	c := &cobra.Command{Use: kind, Short: desc[kind], Args: cobra.NoArgs}
	c.Flags().BoolVar(&asJSON, "json", false, "Print machine-readable JSON")
	c.Flags().StringVarP(&filter, "grep", "g", "", "Filter by text, ignoring case")
	if kind == "routes" {
		c.Flags().StringVarP(&method, "method", "m", "", "Match a verb or PAGE")
		c.Flags().BoolVar(&web, "web", false, "Only list pages")
		c.Flags().BoolVar(&api, "api", false, "Only list API actions")
		c.MarkFlagsMutuallyExclusive("web", "api")
		c.Example = "  kiln routes -g products\n  kiln routes --method GET --json"
	}
	c.Run = func(cmd *cobra.Command, _ []string) {
		enterApp()
		info := inventory{}
		if kind != "models" && !web {
			discover(&info)
		}
		rows := make([]any, 0)
		out := cmd.OutOrStdout()
		tableOut := out
		if asJSON {
			tableOut = io.Discard
		}
		w := tabwriter.NewWriter(tableOut, 0, 0, 3, ' ', 0)
		matches := func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(filter)) }
		switch kind {
		case "routes":
			if !api {
				info.routes = append(info.routes, webRoutes()...)
			}
			sort.Slice(info.routes, func(i, j int) bool {
				a, b := info.routes[i], info.routes[j]
				if a.Path == b.Path {
					return a.Method < b.Method
				}
				return a.Path < b.Path
			})
			fmt.Fprintln(w, "METHOD\tPATH\tACTION / FILE\tPOLICY")
			for _, r := range info.routes {
				if method != "" && !strings.EqualFold(r.Method, method) {
					continue
				}
				if !matches(strings.Join([]string{r.Method, r.Path, r.Action, r.Policy}, " ")) {
					continue
				}
				rows = append(rows, r)
				policy := r.Policy
				if policy == "" {
					policy = "–"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Method, r.Path, r.Action, policy)
			}
		case "services":
			fmt.Fprintln(w, "SERVICE\tDEPENDENCIES")
			for _, s := range info.services {
				fields := []string{}
				for _, key := range keys(s.Dependencies) {
					fields = append(fields, key+" "+s.Dependencies[key])
				}
				deps := strings.Join(fields, ", ")
				if matches(s.Name + " " + deps) {
					rows = append(rows, s)
					fmt.Fprintf(w, "%s\t%s\n", s.Name, deps)
				}
			}
		case "models":
			list, err := filepath.Glob("ent/schema/*.go")
			must(err)
			fmt.Fprintln(w, "SCHEMA")
			for _, path := range list {
				if matches(path) && !strings.HasSuffix(path, "_test.go") {
					rows = append(rows, path)
					fmt.Fprintln(w, path)
				}
			}
		}
		if asJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			must(enc.Encode(rows))
			return
		}
		must(w.Flush())
		if len(rows) == 0 {
			fmt.Fprintln(out, "No matches.")
		}
	}
	return c
}

func doctorCmd() *cobra.Command {
	var web, deploy bool
	cmd := appAction("doctor", "Check local tools, dependencies and project wiring", func() {
		if deploy {
			checkDeployment()
			return
		}
		failed := false
		check := func(ok bool, label, hint string) {
			if ok {
				step("ok", label)
			} else {
				step("missing", label+" — "+hint)
				failed = true
			}
		}
		for _, bin := range []string{"go", "node", "npm"} {
			arg := "--version"
			if bin == "go" {
				arg = "version"
			}
			v, err := exec.Command(bin, arg).Output()
			if err == nil {
				step("ok", strings.TrimSpace(string(v))+"  ("+bin+")")
			} else {
				check(false, bin, "install "+bin+" and add it to PATH")
			}
		}
		check(exists("web/node_modules/esbuild") && exists("web/node_modules/typescript"), "web dependencies", "run kiln setup --web")
		check(exists("web/generated/kiln/build.mjs"), "web runtime", "run kiln sync")
		if !web {
			info := inventory{}
			source := discover(&info)
			check(exists("cmd/server/main.go") && string(read("cmd/server/main.go")) == source, "current Go wiring", "run kiln sync")
			step("found", fmt.Sprintf("%d API routes, %d services, %d pages", len(info.routes), len(info.services), len(webRoutes())))
			configured := os.Getenv("DATABASE_URL") != "" && os.Getenv("REDIS_URL") != ""
			if configured {
				step("ok", "PostgreSQL and Redis URLs configured")
			} else {
				_, err := exec.LookPath("docker-compose")
				check(exists("compose.yaml") && (err == nil || exec.Command("docker", "compose", "version").Run() == nil), "Docker Compose", "install Compose or set DATABASE_URL and REDIS_URL")
			}
		}
		if failed {
			panic("some checks failed. Follow the hints above and run kiln doctor again")
		}
	})
	cmd.Aliases = []string{"check"}
	cmd.Flags().BoolVar(&deploy, "deploy", false, "Check production environment settings without connecting or printing secrets")
	cmd.Flags().BoolVar(&web, "web", false, "Skip API and database configuration checks")
	cmd.MarkFlagsMutuallyExclusive("web", "deploy")
	return cmd
}
