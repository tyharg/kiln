package main

import (
	"os"
	"testing"
)

func TestWatchRemovals(t *testing.T) {
	t.Chdir(t.TempDir())
	write("app/a.go", "package app")
	write("app/b.go", "package app")
	before := stamp()
	write("app/a_test.go", "package app")
	if before != stamp() {
		t.Fatal("test file triggered reload")
	}
	if err := os.Remove("app/a.go"); err != nil {
		t.Fatal(err)
	}
	if before == stamp() {
		t.Fatal("missed deletion")
	}
}

func TestDeploymentPreflight(t *testing.T) {
	t.Chdir(t.TempDir())
	values := map[string]string{"KILN_ENV": "production", "NODE_ENV": "production", "KILN_ALLOWED_HOSTS": "app.example.org,localhost", "DATABASE_URL": "postgres://db.example.org/demo?sslmode=verify-full", "REDIS_URL": "rediss://cache.example.org", "API_ORIGIN": "http://localhost:8080"}
	get := func(s string) string { return values[s] }
	if issues := deployChecks(get); len(issues) > 0 {
		t.Fatal(issues)
	}
	values["API_ORIGIN"] = "http://example.org/api"
	values["DATABASE_URL"] = "postgres://db.example.org/demo?sslmode=disable"
	values["KILN_ALLOWED_HOSTS"] = "*"
	if issues := deployChecks(get); len(issues) != 3 {
		t.Fatal(issues)
	}
}
