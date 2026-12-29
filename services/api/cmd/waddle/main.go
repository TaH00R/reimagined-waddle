// Command waddle runs the atlas API and its maintenance tasks.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TaH00R/reimagined-waddle/services/api/internal/db"
	"github.com/TaH00R/reimagined-waddle/services/api/internal/ingest"
	"github.com/TaH00R/reimagined-waddle/services/api/internal/server"
)

const usage = `usage: waddle <command>
  serve                 run the HTTP API
  migrate               apply database migrations
  ingest [-cache DIR]   import the species catalogue from open sources
  audit                 check licences and provenance; exits 1 on a problem
  withdraw-media ID     withdraw an image and delete models made from it
  delete-asset ID       delete one generated model`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("failed", "err", err)
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	root := env("ASSET_ROOT", "./artifacts")
	switch args[0] {
	case "migrate":
		names, err := db.Migrate(ctx, pool)
		slog.Info("migrated", "applied", names)
		return err
	case "ingest":
		fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
		cache := fs.String("cache", "data/raw/cache", "response cache; delete it to refresh from the sources")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		start := time.Now()
		rep, err := ingest.Run(ctx, ingest.NewClient(*cache), pool, ingest.Groups, ingest.FreshGroups)
		slog.Info("import", "report", rep.String(), "took", time.Since(start).Round(time.Second))
		return err
	case "audit":
		problems, err := server.Audit(ctx, pool, root)
		if err != nil {
			return err
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d problems", len(problems))
		}
		fmt.Println("audit passed")
		return nil
	case "withdraw-media", "delete-asset":
		if len(args) != 2 {
			return errors.New(usage)
		}
		f := server.DeleteAsset
		if args[0] == "withdraw-media" {
			f = server.WithdrawMedia
		}
		n, err := f(ctx, pool, root, args[1])
		slog.Info("done", "models_deleted", n)
		return err
	case "serve":
		return serve(ctx, pool, root)
	}
	return errors.New(usage)
}

func serve(ctx context.Context, pool *pgxpool.Pool, root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	h, err := server.New(pool, server.Config{AssetRoot: root, Token: os.Getenv("GENERATION_TOKEN")})
	if err != nil {
		return err
	}
	// Loopback by default: the web app is the public entry point.
	addr := net.JoinHostPort(env("API_HOST", "127.0.0.1"), env("API_PORT", "8080"))
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(c)
	}
}
