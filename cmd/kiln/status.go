package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "github.com/lib/pq"
)

// Status must work before the first migration, without starting any services.
func migrationStatus() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		if os.Getenv("KILN_ENV") == "production" {
			panic("set DATABASE_URL in production")
		}
		url = "postgres://kiln:kiln@127.0.0.1:5432/kiln?sslmode=disable"
	}
	db, err := sql.Open("postgres", url)
	must(err)
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var initialized bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('kiln_migrations') IS NOT NULL").Scan(&initialized); err != nil {
		panic("cannot read PostgreSQL migration history. Check DATABASE_URL and start PostgreSQL")
	}
	status := map[string]string{}
	list, err := filepath.Glob("db/migrations/*.sql")
	must(err)
	for _, path := range list {
		status[path] = "pending"
	}
	if initialized {
		rows, err := db.QueryContext(ctx, "SELECT name FROM kiln_migrations")
		must(err)
		defer rows.Close()
		for rows.Next() {
			var path string
			must(rows.Scan(&path))
			if _, found := status[path]; found {
				status[path] = "applied"
			} else {
				status[path] = "missing"
			}
		}
		must(rows.Err())
	}
	if len(status) == 0 {
		fmt.Println("No SQL migrations.")
		return
	}
	for _, path := range keys(status) {
		fmt.Printf("%-9s %s\n", status[path], path)
	}
}
