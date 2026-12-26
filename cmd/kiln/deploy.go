package main

import (
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// Only print variable names and remediation steps. Never print connection URLs.
func deployChecks(get func(string) string) []string {
	var issues []string
	if get("KILN_ENV") != "production" {
		issues = append(issues, "set KILN_ENV=production for secure session cookies")
	}
	if get("NODE_ENV") != "production" {
		issues = append(issues, "set NODE_ENV=production for the compiled web server")
	}
	hosts := strings.Split(get("KILN_ALLOWED_HOSTS"), ",")
	hostname := regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9.-]*$")
	for _, host := range hosts {
		h := strings.TrimSpace(host)
		if !hostname.MatchString(h) && net.ParseIP(h) == nil {
			issues = append(issues, "set KILN_ALLOWED_HOSTS to a comma-separated list of exact hostnames without ports")
			break
		}
	}
	for _, cfg := range []struct {
		key     string
		schemes []string
	}{
		{"DATABASE_URL", []string{"postgres", "postgresql"}},
		{"REDIS_URL", []string{"redis", "rediss"}},
		{"API_ORIGIN", []string{"http", "https"}},
		{"MONGODB_URI", []string{"mongodb", "mongodb+srv"}},
	} {
		value := get(cfg.key)
		if cfg.key == "MONGODB_URI" && value == "" && !exists("mongo.enabled") {
			continue
		}
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || (u.Scheme != cfg.schemes[0] && u.Scheme != cfg.schemes[1]) {
			issues = append(issues, "set a valid "+cfg.key)
			continue
		}
		if cfg.key == "API_ORIGIN" && (u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/")) {
			issues = append(issues, "use a bare origin without credentials for API_ORIGIN")
		}
		if cfg.key == "DATABASE_URL" && u.Query().Get("sslmode") == "disable" && !isLocal(u.Hostname()) {
			issues = append(issues, "enable PostgreSQL TLS for the remote DATABASE_URL")
		}
	}
	if exists("web/payload.config.ts") {
		for _, key := range []string{"PAYLOAD_SECRET", "PAYLOAD_EDITOR_TOKEN"} {
			if len(get(key)) < 32 {
				issues = append(issues, "set "+key+" to a random value of at least 32 characters")
			}
		}
		if get("PAYLOAD_SECRET") == get("PAYLOAD_EDITOR_TOKEN") {
			issues = append(issues, "use separate Payload secrets")
		}
		if get("PAYLOAD_DATABASE_URI") == "" {
			issues = append(issues, "set PAYLOAD_DATABASE_URI")
		}
	}
	return issues
}

func isLocal(host string) bool { return host == "localhost" || net.ParseIP(host).IsLoopback() }

func checkDeployment() {
	issues := deployChecks(os.Getenv)
	for _, issue := range issues {
		step("check", issue)
	}
	if len(issues) > 0 {
		panic("deployment checks failed")
	}
	step("ok", "production settings checked offline")
}
