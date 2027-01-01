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
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/moez-rd/coralspace/internal/config"
	"github.com/moez-rd/coralspace/internal/launcher"
)

// A file, since the launcher opens no port.
const launcherSocket = "/tmp/launcher.sock"

func startLauncher(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("launcher", flag.ContinueOnError)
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
	if err := runLauncher(ctx, *configPath); err != nil {
		slog.Error("launcher stopped", "error", err)
		return 1
	}
	return 0
}

func runLauncher(ctx context.Context, configPath string) error {
	cfg, err := config.LoadLauncher(configPath)
	if err != nil {
		return err
	}
	bounds, totalMemory, err := readBounds(cfg)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	token, err := config.Secret("CORALSPACE_LAUNCHER_TOKEN")
	if err != nil {
		return err
	}
	docker, err := launcher.OpenDocker(os.Getenv("DOCKER_HOST"))
	if err != nil {
		return err
	}
	runs, err := launcher.New(launcher.Settings{
		Name: cfg.Launcher.Name, ServeURL: cfg.Launcher.ServeURL.URL, Token: token,
		Images: cfg.Launcher.Images, Networks: cfg.Launcher.Networks, RunSubnets: cfg.Launcher.RunSubnets,
		MaxMemory: bounds.Memory, TotalMemory: totalMemory, MaxCPUs: cfg.Launcher.MaxCPUs, MaxProcesses: cfg.Launcher.MaxProcesses,
		RenewEvery: launcher.RenewEvery,
	}, docker)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	health, err := answerHealth(ctx, launcherSocket, runs.Health)
	if err != nil {
		return err
	}
	defer func() { _ = health.Close() }()
	runs.Run(ctx)
	slog.Info("launcher has stopped")
	return nil
}

func answerHealth(ctx context.Context, socket string, check func(context.Context) error) (*http.Server, error) {
	// A launcher that was killed leaves it behind.
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("remove the old socket for health checks: %w", err)
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", socket)
	if err != nil {
		return nil, fmt.Errorf("open the socket for health checks: %w", err)
	}
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := check(req.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	return server, nil
}
