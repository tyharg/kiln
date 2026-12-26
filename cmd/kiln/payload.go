package main

import (
	"os"
	"strings"
)

func payload() {
	if os.Getenv("PAYLOAD_SECRET") == "" {
		panic("set PAYLOAD_SECRET in .env first")
	}
	if len(os.Getenv("PAYLOAD_EDITOR_TOKEN")) < 32 {
		panic("set a separate random PAYLOAD_EDITOR_TOKEN (at least 32 characters) in .env")
	}
	entries, err := os.ReadDir("web/app")
	must(err)
	for _, v := range entries {
		if strings.Contains(v.Name(), "[...") {
			panic("resolve the existing catch-all route before adding Payload")
		}
	}
	if exists("web/app/admin") || exists("web/payload.config.ts") {
		panic("Payload requires a free /admin route and a fresh installation")
	}
	run("npm", "--prefix", "web", "install", "--save-exact", "payload@3.97.0", "@payloadcms/db-mongodb@3.97.0", "graphql@16", "sharp")
	copyTree("addons/payload", "web")
	write("mongo.enabled", "")
}
