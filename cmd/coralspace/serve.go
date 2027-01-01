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
	"net/netip"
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
	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/project"
	runs "github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/sql"
	"github.com/moez-rd/coralspace/internal/storage"
	"github.com/moez-rd/coralspace/internal/tool"
)

const (
	publicAddress = ":8080"
	launcherPort  = "8081"
	dataPort      = "8082"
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
	cfg, err := config.LoadServe(configPath)
	if err != nil {
		return err
	}
	tools, totalMemory, err := readTools(cfg)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	var databaseURL, oidcClientSecret, secretsKey, rustfsAccessKey, rustfsSecretKey, launcherToken string
	for _, secret := range []struct {
		name string
		into *string
	}{
		{"CORALSPACE_DATABASE_URL", &databaseURL},
		{"CORALSPACE_OIDC_CLIENT_SECRET", &oidcClientSecret},
		{"CORALSPACE_SECRETS_KEY", &secretsKey},
		{"CORALSPACE_RUSTFS_ADMIN_ACCESS_KEY", &rustfsAccessKey},
		{"CORALSPACE_RUSTFS_ADMIN_SECRET_KEY", &rustfsSecretKey},
		{"CORALSPACE_LAUNCHER_TOKEN", &launcherToken},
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
		RunsEndpoint:      cfg.Storage.BuiltIn.RunsEndpoint.URL,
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
	launchers, err := listenIn(ctx, "serve.launch_subnet", cfg.Serve.LaunchSubnet, launcherPort)
	if err != nil {
		return fmt.Errorf("open the listener for launchers: %w", err)
	}
	data, err := listenIn(ctx, "serve.data_subnet", cfg.Serve.DataSubnet, dataPort)
	if err != nil {
		return fmt.Errorf("open the listener for query and egress: %w", err)
	}
	slog.Info("serve is ready", "address", listener.Addr().String(), "public_url", cfg.Serve.PublicURL.String(),
		"launchers", launchers.Addr().String(), "data", data.Addr().String())
	users := access.New(database, access.Provider{
		Issuer:       cfg.OIDC.Issuer,
		InternalURL:  cfg.OIDC.InternalURL,
		ClientID:     cfg.OIDC.ClientID,
		ClientSecret: oidcClientSecret,
	}, cfg.Serve.SessionLifetime)
	tokens := access.NewTokens(database, sealer, cfg.Serve.PublicURL.String(), time.Now)
	projects := project.New(database, storages, cfg.PlatformAdmins, totalMemory)
	catalogs := catalog.New(database, projects, storages)
	connections := connection.New(database, projects, sealer, guard)
	targets := runs.NewTargets(database, projects, connections, tools)
	allRuns := runs.New(database, projects, catalogs, connections, targets, tokens, cfg.Serve.InternalURL.URL, time.Now)
	queries := sql.New(catalogs, tokens, sql.Settings{
		URL: cfg.Query.URL.URL, TimeLimit: cfg.Query.TimeLimit,
		PerPrincipal: cfg.Query.QueriesPerPrincipal, PerProject: cfg.Query.QueriesPerProject,
	})
	go allRuns.Watch(ctx)
	return answer(ctx, "serve", map[net.Listener]http.Handler{
		listener:  api.Public(database, users, tokens, projects, catalogs, connections, targets, allRuns, queries, cfg.Serve.PublicURL.URL, consoleFiles),
		launchers: allRuns.LauncherAPI(launcherToken),
		data:      api.Data(ctx, database, tokens, storages),
	})
}

// Listens at this machine's own address in the subnet, so that no other network reaches the port.
func listenIn(ctx context.Context, key string, subnet netip.Prefix, port string) (net.Listener, error) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, one := range addresses {
		address, err := netip.ParsePrefix(one.String())
		if err == nil && subnet.Contains(address.Addr()) {
			return (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(address.Addr().String(), port))
		}
	}
	return nil, fmt.Errorf("no address of this container is in %s, which is %s", subnet, key)
}

func readTools(cfg config.Config) (tools *tool.Tools, totalMemory memory.Amount, err error) {
	bounds, totalMemory, err := readBounds(cfg)
	if err != nil {
		return nil, 0, err
	}
	declared := make([]tool.Declaration, len(cfg.Tools))
	for i, one := range cfg.Tools {
		declared[i] = tool.Declaration(one)
	}
	tools, err = tool.New(declared, bounds)
	return tools, totalMemory, err
}

func readBounds(cfg config.Config) (bounds tool.Bounds, totalMemory memory.Amount, err error) {
	if bounds, err = tool.ParseBounds(cfg.Launcher.MaxMemory, cfg.Runs.MaxTimeLimit); err != nil {
		return tool.Bounds{}, 0, err
	}
	totalMemory, err = bounds.ParseTotalMemory(cfg.Launcher.TotalMemory)
	return bounds, totalMemory, err
}

func answer(ctx context.Context, role string, handlers map[net.Listener]http.Handler) error {
	var servers []*http.Server
	failed := make(chan error, len(handlers))
	for listener, handler := range handlers {
		server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
		servers = append(servers, server)
		go func() { failed <- server.Serve(listener) }()
	}

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info(role + " is stopping")
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	stopped := make(chan error, len(servers))
	for _, server := range servers {
		go func() { stopped <- server.Shutdown(stopping) }()
	}
	for range servers {
		if err := <-stopped; err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("stop: %w", err)
		}
	}
	return nil
}
