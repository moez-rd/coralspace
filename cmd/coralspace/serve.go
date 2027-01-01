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
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/config"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/egress"
	"github.com/moez-rd/coralspace/internal/project"
	runs "github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/storage"
	"github.com/moez-rd/coralspace/internal/tool"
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
	tools, err := readTools(cfg)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	var databaseURL, oidcClientSecret, secretsKey, rustfsAccessKey, rustfsSecretKey string
	for _, secret := range []struct {
		name string
		into *string
	}{
		{"CORALSPACE_DATABASE_URL", &databaseURL},
		{"CORALSPACE_OIDC_CLIENT_SECRET", &oidcClientSecret},
		{"CORALSPACE_SECRETS_KEY", &secretsKey},
		{"CORALSPACE_RUSTFS_ADMIN_ACCESS_KEY", &rustfsAccessKey},
		{"CORALSPACE_RUSTFS_ADMIN_SECRET_KEY", &rustfsSecretKey},
	} {
		if *secret.into, err = config.Secret(secret.name); err != nil {
			return err
		}
	}
	sealer, err := db.NewSealer(secretsKey)
	if err != nil {
		return fmt.Errorf("CORALSPACE_SECRETS_KEY: %w", err)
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
	guard := egress.NewGuard(cfg.Serve.InternalSubnets, net.DefaultResolver.LookupNetIP, (&net.Dialer{}).DialContext)
	storages, err := storage.Open(ctx, database, sealer, guard, storage.BuiltIn{
		Endpoint:          cfg.Storage.BuiltIn.Endpoint.URL,
		PublishedEndpoint: cfg.Storage.BuiltIn.PublishedEndpoint.URL,
		Region:            cfg.Storage.BuiltIn.Region,
		AdminAccessKey:    rustfsAccessKey,
		AdminSecretKey:    rustfsSecretKey,
	})
	if err != nil {
		return err
	}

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
	tokens := access.NewTokens(database, sealer, cfg.Serve.PublicURL.String(), time.Now)
	projects := project.New(database, storages, cfg.PlatformAdmins)
	catalogs := catalog.New(database, projects, storages)
	connections := connection.New(database, projects, sealer, guard)
	targets := runs.NewTargets(database, projects, connections, tools)
	return answer(ctx, listener, api.Public(database, users, tokens, projects, catalogs, connections, targets, cfg.Serve.PublicURL.URL, consoleFiles))
}

func readTools(cfg config.Config) (*tool.Tools, error) {
	bounds, err := tool.ParseBounds(cfg.Launcher.MaxMemory, cfg.Runs.MaxTimeLimit)
	if err != nil {
		return nil, err
	}
	declared := make([]tool.Declaration, len(cfg.Tools))
	for i, one := range cfg.Tools {
		declared[i] = tool.Declaration(one)
	}
	return tool.New(declared, bounds)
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
