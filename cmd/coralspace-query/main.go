//go:build cgo && duckdb_arrow

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/moez-rd/coralspace/internal/config"
	"github.com/moez-rd/coralspace/internal/query"
)

const (
	address = ":8080"
	// Docker kills a container 10 s after it asks it to stop.
	stopTimeout = 8 * time.Second
	caFile      = "/etc/ssl/certs/ca-certificates.crt"
)

func main() {
	query.ExitOnEscapedException()
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	if len(args) == 2 && args[0] == "fetch-extensions" {
		if err := query.FetchExtensions(context.Background(), args[1]); err != nil {
			_, _ = fmt.Fprintf(stderr, "coralspace-query: %v\n", err)
			return 1
		}
		return 0
	}
	flags := flag.NewFlagSet("coralspace-query", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "/etc/coralspace/coralspace.yaml", "the configuration `file`")
	extensions := flags.String("extensions", "/duckdb/extensions", "the `folder` with DuckDB's extensions")
	temp := flags.String("temp", "/duckdb/temp", "the `folder` for temporary files; what is in it is deleted")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		flags.Usage()
		return 2
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, *configPath, *extensions, *temp); err != nil {
		slog.Error("query stopped", "error", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, configPath, extensions, temp string) error {
	cfg, err := config.LoadQuery(configPath)
	if err != nil {
		return err
	}
	direct := strings.Join([]string{cfg.Serve.InternalURL.Hostname(), cfg.Query.ServeURL.Hostname(), cfg.Storage.BuiltIn.Endpoint.Hostname()}, ",")
	// Both, since DuckDB prefers the second, which Docker may pass on from the proxy of this machine.
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		if err := os.Setenv(name, direct); err != nil {
			return err
		}
	}
	settings := query.Settings{
		CatalogURL:       cfg.Serve.InternalURL.JoinPath("iceberg"),
		KeysURL:          cfg.Query.ServeURL.JoinPath(".well-known/jwks.json"),
		Egress:           cfg.Query.EgressURL.URL,
		CAFile:           caFile,
		ExtensionsFolder: extensions,
		TempFolder:       temp,
	}
	if err := settings.ParseSizes(cfg.Query.Memory, cfg.Query.MemoryPerQuery, cfg.Query.TempSize); err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	queries, err := query.New(ctx, settings)
	if err != nil {
		return err
	}
	defer queries.Close()
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: queries.Handler(), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("query is stopping")
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	if err := server.Shutdown(stopping); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("stop: %w", err)
	}
	return nil
}
