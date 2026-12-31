package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/moez-rd/coralspace/console"
	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/api"
	"github.com/moez-rd/coralspace/internal/config"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/project"
)

const (
	publicAddress = ":8080"
	// Docker kills a container 10 s after it asks it to stop.
	stopTimeout = 8 * time.Second
)

func serve(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "/etc/coralspace/coralspace.yaml", "the configuration `file`")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runServe(ctx, *configPath); err != nil {
		slog.Error("serve stopped", "error", err)
		return 1
	}
	return 0
}

func runServe(ctx context.Context, configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	databaseURL, err := config.Secret("CORALSPACE_DATABASE_URL")
	if err != nil {
		return err
	}
	oidcClientSecret, err := config.Secret("CORALSPACE_OIDC_CLIENT_SECRET")
	if err != nil {
		return err
	}
	consoleFiles, err := fs.Sub(console.Dist, "dist")
	if err != nil {
		return err
	}

	database, err := db.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", publicAddress)
	if err != nil {
		return fmt.Errorf("open the public listener: %w", err)
	}
	slog.Info("serve is ready", "address", listener.Addr().String(), "public_url", cfg.Serve.PublicURL.String())
	users := access.New(database, access.Provider{
		Issuer:       cfg.OIDC.Issuer,
		InternalURL:  cfg.OIDC.InternalURL,
		ClientID:     cfg.OIDC.ClientID,
		ClientSecret: oidcClientSecret,
	}, cfg.Serve.SessionLifetime)
	return answer(ctx, listener, api.Public(database, users, project.New(database, cfg.PlatformAdmins), cfg.Serve.PublicURL.URL, consoleFiles))
}

func answer(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("serve is stopping")
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	if err := server.Shutdown(stopping); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("stop: %w", err)
	}
	return nil
}
