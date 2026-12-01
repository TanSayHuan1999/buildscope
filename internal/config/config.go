// Package config loads buildscope runtime configuration from the environment.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config is the full runtime configuration for the buildscope server.
type Config struct {
	Port         string   // listen port, default 8084 (next free slot on vps-1)
	DatabaseURL  string   // Postgres DSN (required when StoreBackend is "postgres")
	StoreBackend string   // "postgres" (default) or "memory" (dev/tests/smoke)
	GitHubToken  string   // optional; raises the GitHub API rate limit
	GitHubAPIURL string   // default https://api.github.com (tests override)
	Repos        []string // "owner/name" entries to sync
	RunsPerRepo  int      // workflow runs fetched per repo per sync
}

const defaultRepos = "TanSayHuan1999/settle,TanSayHuan1999/slotwise,TanSayHuan1999/relayhook,TanSayHuan1999/doclens,TanSayHuan1999/pg-lens-mcp"

// Load reads configuration from environment variables.
func Load() (Config, error) {
	c := Config{
		Port:         envOr("PORT", "8084"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		StoreBackend: strings.ToLower(envOr("STORE_BACKEND", "postgres")),
		GitHubToken:  os.Getenv("GITHUB_TOKEN"),
		GitHubAPIURL: envOr("GITHUB_API_URL", "https://api.github.com"),
		RunsPerRepo:  30,
	}
	repos := envOr("REPOS", defaultRepos)
	for _, r := range strings.Split(repos, ",") {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if !strings.Contains(r, "/") {
			return Config{}, fmt.Errorf("REPOS entry %q is not owner/name", r)
		}
		c.Repos = append(c.Repos, r)
	}
	if v := os.Getenv("RUNS_PER_REPO"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("RUNS_PER_REPO: %q is not a positive integer", v)
		}
		c.RunsPerRepo = n
	}
	switch c.StoreBackend {
	case "postgres":
		if c.DatabaseURL == "" {
			return Config{}, fmt.Errorf("DATABASE_URL is required when STORE_BACKEND=postgres")
		}
	case "memory":
	default:
		return Config{}, fmt.Errorf("unknown STORE_BACKEND %q (want postgres or memory)", c.StoreBackend)
	}
	return c, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
