package main

import (
	"fmt"

	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func generatorCmd() *cobra.Command {
	var preview bool
	cmd := &cobra.Command{Use: "generate", Aliases: []string{"g"}, Short: "Scaffold pages, controllers, services, resources and migrations"}
	cmd.PersistentFlags().BoolVarP(&preview, "dry-run", "n", false, "Show planned files without writing or installing anything")
	for _, g := range []struct{ kind, usage, desc, example string }{
		{"resource", "NAME FIELD:TYPE...", "Generate Ent, CRUD actions, UI and tests", "Product name:string cents:integer active:bool"},
		{"controller", "NAME", "Create a Go controller with an Index action", "Reports"},
		{"service", "NAME", "Create an injectable Go service", "Inventory"},
		{"page", "PATH", "Add a server-rendered page, including dynamic paths", "'authors/[name]'"},
		{"migration", "NAME", "Create a timestamped SQL migration", "add_author_index"},
	} {
		args := cobra.ExactArgs(1)
		if g.kind == "resource" {
			args = cobra.MinimumNArgs(2)
		}
		child := action(g.kind+" "+g.usage, g.desc, args, func(a []string) { enterApp(); generate(g.kind, a[0], a[1:], preview) })
		child.Example = "  kiln g " + g.kind + " " + g.example
		if g.kind == "resource" {
			child.Aliases = []string{"scaffold"}
			child.Long = g.desc + ".\n\nFields use name:type. Supported types are string, integer, decimal and bool.\nWrites require the admin policy. Run kiln db migrate after generation."
		}
		cmd.AddCommand(child)
	}
	return cmd
}

// The router ignores group folders and parameter names for matching.
func checkPage(path string) {
	if !exists("web/app") {
		return
	}
	pattern := regexp.MustCompile("\\[[a-zA-Z_]\\w*\\]")
	key := pattern.ReplaceAllString("/"+path, "[]")
	for _, r := range webRoutes() {
		if pattern.ReplaceAllString(r.Path, "[]") == key {
			panic("route /" + path + " already exists in " + r.Action)
		}
	}
}

func emitFile(path, body string, preview bool) bool {
	if exists(path) {
		panic("already exists: " + path)
	}
	if preview {
		step("plan", path)
		return false
	}
	create(path, body)
	step("create", path)
	return true
}

var staticPart = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
var dynamicPart = regexp.MustCompile("^\\[([a-zA-Z_]\\w*)\\]$")
var migrationName = regexp.MustCompile("^[a-z][a-z0-9_]*$")

func generateFile(kind, name string, preview bool) {
	if kind == "migration" {
		if !migrationName.MatchString(name) {
			panic("use a migration name like add_author_index")
		}
		path := "db/migrations/" + time.Now().UTC().Format("20060102150405") + "_" + name + ".sql"
		emitFile(path, "-- "+strings.ReplaceAll(name, "_", " ")+"\n", preview)
		return
	}
	parts := strings.Split(name, "/")
	seen := map[string]bool{}
	var params, values []string
	for _, part := range parts {
		if staticPart.MatchString(part) {
			continue
		}
		match := dynamicPart.FindStringSubmatch(part)
		if match == nil || seen[match[1]] {
			panic("use a page path like about or 'authors/[name]' with unique parameters")
		}
		key := match[1]
		seen[key] = true
		params = append(params, key+": string")
		values = append(values, "      <p>{params."+key+"}</p>")
	}
	props := ""
	if len(params) > 0 {
		props = "{ params }: { params: { " + strings.Join(params, "; ") + " } }"
	}
	title := strings.NewReplacer("-", " ", "_", " ").Replace(parts[0])
	title = strings.ToUpper(title[:1]) + title[1:]
	body := fmt.Sprintf("export default function Page(%s) {\n  return (\n    <main>\n      <h1>%s</h1>\n", props, title)
	if len(values) > 0 {
		body += strings.Join(values, "\n") + "\n"
	}
	body += "    </main>\n  );\n}\n"
	checkPage(name)
	emitFile("web/app/"+name+"/page.tsx", body, preview)
}

func validateName(name string) {
	if !regexp.MustCompile("^[A-Z][a-zA-Z0-9]*$").MatchString(name) {
		panic("use an exported Go name like Product")
	}
}
