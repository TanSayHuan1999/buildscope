// buildscope — "Know why your CI is red."
//
// Watches GitHub Actions runs for tracked repos, stores runs/jobs/steps
// in PostgreSQL, and (stage 2) classifies every failure with evidence.
//
// Usage:
//
//	buildscope        serve the API (+ UI from stage 3), sync via POST /api/sync
//	buildscope sync   run one sync of all configured repos, classify, exit
//	buildscope classify      classify all stored failed jobs and exit
//	buildscope seed-sample   seed the SAMPLE demo dataset and exit
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TanSayHuan1999/buildscope/eval"
	"github.com/TanSayHuan1999/buildscope/internal/classify"
	"github.com/TanSayHuan1999/buildscope/internal/config"
	"github.com/TanSayHuan1999/buildscope/internal/ghclient"
	"github.com/TanSayHuan1999/buildscope/internal/httpapi"
	"github.com/TanSayHuan1999/buildscope/internal/sampledata"
	"github.com/TanSayHuan1999/buildscope/internal/store"
	"github.com/TanSayHuan1999/buildscope/internal/syncer"
	"github.com/TanSayHuan1999/buildscope/migrations"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	var st store.Store
	switch cfg.StoreBackend {
	case "postgres":
		pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("connecting to postgres: %v", err)
		}
		defer pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		for _, sql := range []string{migrations.InitSQL, migrations.ClassifySQL} {
			if _, err := pool.Exec(ctx, sql); err != nil {
				cancel()
				log.Fatalf("applying migrations: %v", err)
			}
		}
		cancel()
		st = &store.PostgresStore{Pool: pool}
	case "memory":
		st = store.NewMemoryStore()
	}

	gh := ghclient.New(cfg.GitHubToken)
	gh.BaseURL = cfg.GitHubAPIURL
	sync := &syncer.Syncer{Store: st, Source: gh, RunsPerRepo: cfg.RunsPerRepo}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "sync":
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			results, err := sync.SyncAll(ctx, cfg.Repos)
			for _, r := range results {
				fmt.Printf("%s: %d runs, %d jobs, %d logs, %d log errors\n",
					r.Repo, r.Runs, r.Jobs, r.Logs, r.LogErrors)
			}
			if err != nil {
				log.Fatalf("sync: %v", err)
			}
			n, err := classify.Run(ctx, st)
			if err != nil {
				log.Fatalf("classify: %v", err)
			}
			fmt.Printf("classified %d failed jobs\n", n)
			return
		case "classify":
			n, err := classify.Run(context.Background(), st)
			if err != nil {
				log.Fatalf("classify: %v", err)
			}
			fmt.Printf("classified %d failed jobs\n", n)
			return
		case "seed-sample":
			cases, err := eval.LoadCorpusAuto()
			if err != nil {
				log.Fatalf("seed-sample: loading corpus: %v", err)
			}
			if err := sampledata.Seed(context.Background(), st, cases); err != nil {
				log.Fatalf("seed-sample: %v", err)
			}
			n, err := classify.Run(context.Background(), st)
			if err != nil {
				log.Fatalf("classify: %v", err)
			}
			fmt.Printf("sample dataset seeded; classified %d failed jobs\n", n)
			return
		}
	}

	srv := &httpapi.Server{Store: st, Syncer: sync, Repos: cfg.Repos}
	addr := ":" + cfg.Port
	log.Printf("buildscope listening on %s (store=%s, %d repos tracked)", addr, cfg.StoreBackend, len(cfg.Repos))
	log.Fatal(http.ListenAndServe(addr, srv.Routes()))
}
