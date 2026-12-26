package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"golang.org/x/tools/imports"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type node struct {
	typ, name string
	fields    map[string]string
}

func lower(s string) string { return strings.ToLower(s[:1]) + s[1:] }
func expr(x ast.Expr) string {
	var b bytes.Buffer
	must(format.Node(&b, token.NewFileSet(), x))
	return b.String()
}
func files(dir string, fn func(string, *ast.File)) {
	if !exists(dir) {
		return
	}
	must(filepath.WalkDir(dir, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, e := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if e != nil {
			return e
		}
		fn(path, f)
		return nil
	}))
}
func keys[T any](m map[string]T) []string {
	var s []string
	for k := range m {
		s = append(s, k)
	}
	sort.Strings(s)
	return s
}
func discover(info *inventory) string {
	mod := strings.Fields(string(read("go.mod")))[1]
	nodes := map[string]node{}
	pkgs := map[string]string{}
	uses := map[string]string{"*kiln.App": "a", "*sql.DB": "a.DB", "*redis.Client": "a.Redis", "*mongo.Database": "a.Mongo"}
	var init, actions strings.Builder
	if exists("ent/client.go") {
		pkgs["ent"] = mod + "/ent"
		pkgs["entsql"] = "entgo.io/ent/dialect/sql"
		init.WriteString("client:=ent.NewClient(ent.Driver(entsql.OpenDB(\"postgres\",a.DB)))\na.Migrate=func(ctx context.Context)error{return client.Schema.Create(ctx)}\n")
		uses["*ent.Client"] = "client"
	}
	for _, dir := range []string{"services", "controllers"} {
		files("app/"+dir, func(path string, f *ast.File) {
			pkg := dir
			if dir == "controllers" {
				pkg = fmt.Sprintf("controllers%d", len(pkgs))
				for alias, pathName := range pkgs {
					if pathName == mod+"/"+filepath.Dir(path) {
						pkg = alias
					}
				}
			}
			pkgs[pkg] = mod + "/" + filepath.Dir(path)
			base := strings.TrimSuffix(strings.TrimPrefix(path, "app/controllers/"), "_controller.go")
			segments := strings.Split(base, "/")
			for i, s := range segments {
				if strings.HasPrefix(s, "by_") {
					segments[i] = "{" + s[3:] + "}"
				}
			}
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						t, ok := spec.(*ast.TypeSpec)
						if !ok || !t.Name.IsExported() {
							continue
						}
						st, ok := t.Type.(*ast.StructType)
						if !ok {
							continue
						}
						name := t.Name.Name
						if dir == "controllers" && !strings.HasSuffix(name, "Controller") {
							continue
						}
						if dir == "services" && filepath.Base(path) != strings.ToLower(name)+"_service.go" {
							continue
						}
						typ := pkg + "." + name
						n := node{typ, "v" + strings.ReplaceAll(typ, ".", ""), map[string]string{}}
						for _, f := range st.Fields.List {
							for _, field := range f.Names {
								if field.IsExported() {
									n.fields[field.Name] = expr(f.Type)
								}
							}
						}
						nodes["*"+typ] = n
					}
				case *ast.FuncDecl:
					if dir == "services" && d.Recv == nil {
						switch d.Name.Name {
						case "Seed":
							init.WriteString("a.Seed=func(ctx context.Context)error{return services.Seed(ctx,a)}\n")
						case "Configure":
							init.WriteString("services.Configure(a)\n")
						}
					}
					if d.Recv == nil || dir != "controllers" || !d.Name.IsExported() {
						continue
					}
					recv := strings.TrimPrefix(expr(d.Recv.List[0].Type), "*")
					if !strings.HasSuffix(recv, "Controller") {
						continue
					}
					method := d.Name.Name
					verb := map[string]string{"Index": "GET", "Show": "GET", "Create": "POST", "Update": "PATCH", "Delete": "DELETE", "Get": "GET", "Post": "POST", "Patch": "PATCH"}[method]
					if verb == "" {
						panic("unknown action " + method)
					}
					url := "/api/v1/" + strings.Join(segments, "/")
					if method == "Show" || method == "Update" || method == "Delete" {
						url += "/{id}"
					}
					policy := ""
					for _, line := range strings.Split(d.Doc.Text(), "\n") {
						if strings.HasPrefix(line, "Policy: ") {
							policy = strings.TrimSpace(line[8:])
						}
					}
					op := lower(strings.TrimSuffix(recv, "Controller")) + method
					if info != nil {
						info.routes = append(info.routes, routeInfo{verb, url, op, policy})
					}
					fmt.Fprintf(&actions, "kiln.Handle(a,%q,%q,%q,%q,v%s%s.%s)\n", verb, url, op, policy, pkg, recv, method)
				}
			}
		})
	}
	var build strings.Builder
	pending := map[string]bool{}
	var inject func(string) string
	inject = func(t string) string {
		if uses[t] != "" {
			return uses[t]
		}
		n, ok := nodes[t]
		if !ok {
			panic("unresolved injection: " + t)
		}
		if pending[t] {
			panic("dependency cycle at " + t)
		}
		pending[t] = true
		var args []string
		for _, field := range keys(n.fields) {
			dep := n.fields[field]
			if strings.HasPrefix(dep, "*") && !strings.Contains(dep, ".") {
				dep = "*services." + dep[1:]
			}
			args = append(args, field+":"+inject(dep))
		}
		fmt.Fprintf(&build, "%s:=&%s{%s}\n_=%s\n", n.name, n.typ, strings.Join(args, ","), n.name)
		uses[t] = n.name
		return n.name
	}
	for _, t := range keys(nodes) {
		inject(t)
		if info != nil && strings.HasPrefix(t, "*services.") {
			info.services = append(info.services, serviceInfo{strings.TrimPrefix(t, "*services."), nodes[t].fields})
		}
	}
	var source strings.Builder
	source.WriteString("// Code generated by kiln sync. DO NOT EDIT.\npackage main\nimport(\n\"os\"\n\"context\"\n\"github.com/tyharg/kiln\"\n")
	for _, p := range keys(pkgs) {
		fmt.Fprintf(&source, "%s %q\n", p, pkgs[p])
	}
	source.WriteString(")\nfunc app()*kiln.App{a,e:=kiln.Open();if e!=nil{panic(e)}\n" + init.String() + build.String() + actions.String() + "return a}\nfunc main(){a:=app(); defer a.Close();mode:=\"serve\";if len(os.Args)>1{mode=os.Args[1]};if err:=a.Run(mode);err!=nil{panic(err)}}")
	b, err := imports.Process("cmd/server/main.go", []byte(source.String()), nil)
	must(err)
	return string(b)
}
func workspaceActive() bool {
	b, err := exec.Command("go", "env", "GOWORK").Output()
	must(err)
	file := strings.TrimSpace(string(b))
	return file != "" && file != "off"
}

func tidyModule() {
	if !workspaceActive() {
		run("go", "mod", "tidy")
	}
}

func syncApp() {
	write("cmd/server/main.go", discover(nil))
	if workspaceActive() {
		run("go", "run", "./cmd/server", "contract")
	} else {
		run("go", "run", "-mod=mod", "./cmd/server", "contract")
	}
}
func autoImports() {
	for _, dir := range []string{"app/services", "app/controllers"} {
		files(dir, func(path string, _ *ast.File) {
			b, e := imports.Process(path, read(path), nil)
			must(e)
			write(path, string(b))
		})
	}
}
