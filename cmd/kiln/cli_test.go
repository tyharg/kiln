package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func executeCLI(args ...string) (string, error) {
	root := cli()
	var b bytes.Buffer
	root.SetOut(&b)
	root.SetErr(&b)
	root.SetArgs(normalizeArgs(args))
	err := root.Execute()
	return b.String(), err
}

func TestCommandDiscovery(t *testing.T) {
	for _, tc := range []struct{ args, fragment string }{
		{"--help", "Application:"}, {"help generate", "migration"}, {"g scaffold --help", "--dry-run"},
		{"dev --help", "--api-port"}, {"s --help", "--web"}, {"runserver --help", "--port"},
		{"db:status --help", "SQL migrations"}, {"completion bash", "__start_kiln"}, {"-v", version},
	} {
		out, err := executeCLI(strings.Fields(tc.args)...)
		if err != nil || !strings.Contains(out, tc.fragment) {
			t.Errorf("%s: %s, %v", tc.args, out, err)
		}
	}
	for _, args := range []string{"rotes", "g missing", "db:typo", "build --web --api", "s --port 65536", "s -p 3100 --api-port 3100", "test --race --web", "infra init unknown"} {
		if _, err := executeCLI(strings.Fields(args)...); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
}

func sampleProject(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	write("go.mod", "module library\n")
	write("web/package.json", "{}")
	write("web/app/(site)/authors/[id]/page.tsx", "")
	write("app/services/books_service.go", "package services;type Books struct{}")
	write("app/controllers/books_controller.go", "package controllers; type BooksController struct{ Items *services.Books };func(c *BooksController)Index(){}")
	write("ent/schema/book.go", "package schema")
}

func TestInspection(t *testing.T) {
	sampleProject(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if projectRoot(filepath.Join(dir, "web", "app")) != dir {
		t.Fatal("nested app directory")
	}
	for _, tc := range []struct{ args, fragment string }{
		{"models --json", "ent/schema/book.go"}, {"services --json", "Books"},
		{"routes --web --json", "/authors/[id]"}, {"routes -m get -g BOOKS --json", "booksIndex"},
		{"routes --api -g missing --json", "[]"},
	} {
		out, err := executeCLI(strings.Fields(tc.args)...)
		if err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, tc.fragment) {
			t.Errorf("%s: %q, %v", tc.args, out, err)
		}
	}
}

func TestGeneratePreview(t *testing.T) {
	sampleProject(t)
	for _, args := range []string{"g resource Order cents:integer -n", "g controller Home -n", "g service Stock --dry-run", "g page foo -n", "g migration make_orders -n"} {
		if _, err := executeCLI(strings.Fields(args)...); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"ent/schema/order.go", "web/app/orders", "app/controllers/home_controller.go", "app/services/stock_service.go", "web/app/foo", "db", "cmd/server"} {
		if exists(path) {
			t.Errorf("preview wrote %s", path)
		}
	}
	generateFile("page", "about/[name]", false)
	if !strings.Contains(string(read("web/app/about/[name]/page.tsx")), "params.name") {
		t.Fatal("missing route parameter")
	}
	for _, path := range []string{"../other", "authors/[name]", "about/[name]", "users/[id]/[id]", "a//b"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted %s", path)
				}
			}()
			generateFile("page", path, false)
		}()
	}
}
