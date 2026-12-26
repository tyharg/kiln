package main

import (
	"os"
	"strings"
)

func payload() {
	if os.Getenv("PAYLOAD_SECRET") == "" {
		panic("set PAYLOAD_SECRET in .env first")
	}
	entries, err := os.ReadDir("web/app")
	must(err)
	for _, v := range entries {
		if strings.Contains(v.Name(), "[...") {
			panic("Resolve the existing catch-all route before adding Payload")
		}
	}
	if exists("web/site-before-payload") || exists("web/app/cms-api") || exists("web/payload.config.ts") || exists("web/app/(site)") || exists("web/app/admin") {
		panic("Payload requires an unused /admin route and a fresh installation")
	}
	config := string(read("web/next.config.mjs"))
	if !strings.Contains(config, "export default config") {
		panic("Expected export default config in web/next.config.mjs")
	}
	if !exists("web/app/layout.tsx") {
		panic("Expected web/app/layout.tsx")
	}
	run("npm", "--prefix", "web", "pkg", "set", "overrides.monaco-editor.dompurify=3.5.2")
	run("npm", "--prefix", "web", "install", "payload@3.97.0", "@payloadcms/next@3.97.0", "@payloadcms/db-mongodb@3.97.0", "graphql@16", "sharp", "tsx@4")
	must(os.Rename("web/app", "web/site-before-payload"))
	must(os.Mkdir("web/app", 0755))
	must(os.Rename("web/site-before-payload", "web/app/(site)"))
	copyTree("addons/payload", "web")
	write("web/next.config.mjs", "import {withPayload} from '@payloadcms/next/withPayload'\n"+strings.Replace(config, "export default config", "export default withPayload(config)", 1))
	write("mongo.enabled", "")
	c := command("node", "--import", "tsx", "node_modules/payload/bin.js", "generate:importmap", "--disable-transpile")
	c.Dir = "web"
	must(c.Run())
}
