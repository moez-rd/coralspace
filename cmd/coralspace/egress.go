package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/moez-rd/coralspace/internal/config"
	"github.com/moez-rd/coralspace/internal/egress"
)

const (
	egressPort = "3128"
	// A file, since its port passes requests on and answers none itself.
	egressSocket = "/tmp/egress.sock"
	dialTimeout  = 10 * time.Second
)

func startEgress(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("egress", flag.ContinueOnError)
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
	if err := runEgress(ctx, *configPath); err != nil {
		slog.Error("egress stopped", "error", err)
		return 1
	}
	return 0
}

func runEgress(ctx context.Context, configPath string) error {
	cfg, err := config.LoadEgress(configPath)
	if err != nil {
		return err
	}
	guard := egress.NewGuard(cfg.Serve.InternalSubnets, net.DefaultResolver.LookupNetIP, (&net.Dialer{Timeout: dialTimeout}).DialContext)
	proxy := egress.NewProxy(cfg.Egress.ServeURL.URL, guard)
	listener, err := listenIn(ctx, "serve.data_subnet", cfg.Serve.DataSubnet, egressPort)
	if err != nil {
		return fmt.Errorf("open the listener for query: %w", err)
	}
	health, err := answerHealth(ctx, egressSocket, proxy.Health)
	if err != nil {
		return err
	}
	defer func() { _ = health.Close() }()
	go proxy.Follow(ctx)
	slog.Info("egress is ready", "address", listener.Addr().String(), "serve", cfg.Egress.ServeURL.String())
	return answer(ctx, "egress", map[net.Listener]http.Handler{listener: proxy})
}
