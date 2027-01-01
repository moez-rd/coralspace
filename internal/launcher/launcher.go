package launcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/distribution/reference"

	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/run"
)

const (
	// A third of the lease, so that one answer that is lost does not end it.
	RenewEvery = 20 * time.Second
	// How long the launcher takes to stop, at most: its runs get the grace of a cancel, and serve hears how they ended.
	StopTimeout = 20 * time.Second

	retryEvery = time.Second

	labelRun      = "coralspace.run"
	labelLauncher = "coralspace.launcher"
)

type Settings struct {
	// Tells its containers from those of another Coralspace on the same Docker.
	Name string
	// Where serve listens for launchers.
	ServeURL *url.URL
	Token    string
	// The repositories of images that it starts.
	Images []string
	// A run reaches the containers in these, and the internet.
	Networks []string
	// Each run has a subnet of it.
	RunSubnets   netip.Prefix
	MaxMemory    memory.Amount
	TotalMemory  memory.Amount
	MaxCPUs      float64
	MaxProcesses int64
	RenewEvery   time.Duration
}

type Launcher struct {
	settings Settings
	docker   Runtime
	serve    serveClient
	images   []string
	subnets  *subnets

	mu   sync.Mutex
	runs map[int64]*held
	// Why it cannot take work now.
	trouble error
}

func New(settings Settings, docker Runtime) (*Launcher, error) {
	l := &Launcher{
		settings: settings, docker: docker, serve: serveClient{settings.ServeURL.JoinPath("launchers", settings.Name), settings.Token},
		runs: map[int64]*held{}, trouble: errors.New("the launcher is starting"),
	}
	for _, image := range settings.Images {
		named, err := reference.ParseNormalizedNamed(image)
		if err != nil || !reference.IsNameOnly(named) {
			return nil, fmt.Errorf("launcher.images: %q is no repository of images, such as registry.example.com/team/tool, without a tag", image)
		}
		l.images = append(l.images, named.Name())
	}
	var err error
	if l.subnets, err = newSubnets(settings.RunSubnets); err != nil {
		return nil, fmt.Errorf("launcher.run_subnets: %w", err)
	}
	return l, nil
}

// Takes runs until the context ends. Then it stops those that it has, and returns once serve knows, or after StopTimeout.
func (l *Launcher) Run(ctx context.Context) {
	closing, closed := context.WithCancel(context.WithoutCancel(ctx))
	defer closed()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(StopTimeout, closed) })()

	if !l.untilDone(ctx, "remove what is left of earlier runs", l.removeLeftovers) {
		return
	}
	slog.InfoContext(ctx, "launcher is ready", "name", l.settings.Name, "serve", l.settings.ServeURL.String(), "memory", l.settings.TotalMemory.String())
	l.setTrouble(nil)
	var runs sync.WaitGroup
	defer runs.Wait()
	for {
		work, err := l.serve.work(ctx, l.wanted())
		if ctx.Err() != nil {
			return
		}
		if l.setTrouble(err) {
			slog.WarnContext(ctx, "serve gives no work; the launcher keeps asking", "error", err)
		}
		if err != nil {
			pause(ctx)
			continue
		}
		for _, id := range work.Cancel {
			l.cancel(closing, id)
		}
		if work.Run != nil {
			l.take(ctx, closing, &runs, *work.Run)
		}
	}
}

// Nil while it can take work.
func (l *Launcher) Health(ctx context.Context) error {
	l.mu.Lock()
	trouble := l.trouble
	l.mu.Unlock()
	if trouble != nil {
		return trouble
	}
	return l.docker.Ping(ctx)
}

// Says whether this is new.
func (l *Launcher) setTrouble(err error) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	isNew := err != nil && l.trouble == nil
	l.trouble = err
	return isNew
}

func (l *Launcher) wanted() run.Wanted {
	l.mu.Lock()
	defer l.mu.Unlock()
	wanted := run.Wanted{FreeMemoryMiB: int32(l.freeMemory()), Cancelling: []int64{}}
	for id, one := range l.runs {
		if one.cancelling {
			wanted.Cancelling = append(wanted.Cancelling, id)
		}
	}
	return wanted
}

func (l *Launcher) freeMemory() memory.Amount {
	free := l.settings.TotalMemory
	for _, one := range l.runs {
		free -= one.memory
	}
	return free
}

func (l *Launcher) cancel(closing context.Context, id int64) {
	l.mu.Lock()
	one := l.runs[id]
	if one != nil {
		one.cancelling = true
	}
	l.mu.Unlock()
	if one != nil {
		one.stop(errCancelled)
		return
	}
	// Of a launcher of this name that died: nothing of the run is left.
	if err := l.serve.report(closing, id, "finished", run.Ending{Stopped: run.StoppedByCancel}); err != nil {
		slog.WarnContext(closing, "report a cancelled run", "run", id, "error", err)
	}
}

func (l *Launcher) take(ctx, closing context.Context, runs *sync.WaitGroup, claimed run.Claimed) {
	log := slog.With("run", claimed.ID)
	takes := memory.Amount(claimed.Container.MemoryMiB)
	if takes <= 0 || takes > l.settings.MaxMemory {
		takes = l.settings.MaxMemory
	}
	running, stop := context.WithCancelCause(ctx)
	one := &held{
		launcher: l, log: log, id: claimed.ID, claimed: claimed, memory: takes, stop: stop, closing: closing,
		output: &output{masker: newMasker(claimed.Secrets)},
		begun:  make(chan run.Started, 1),
	}
	l.mu.Lock()
	_, twice := l.runs[one.id]
	fits := takes <= l.freeMemory()
	if !twice {
		if !fits {
			one.memory = 0
		}
		l.runs[one.id] = one
	}
	l.mu.Unlock()
	if twice {
		stop(nil)
		log.ErrorContext(ctx, "serve gave a run that the launcher has already")
		return
	}
	runs.Go(func() {
		defer stop(nil)
		one.carryOut(running, fits)
		l.mu.Lock()
		delete(l.runs, one.id)
		l.mu.Unlock()
	})
}

func (l *Launcher) release(one *held) {
	l.mu.Lock()
	defer l.mu.Unlock()
	one.memory = 0
}

func (l *Launcher) removeLeftovers(ctx context.Context) error {
	containers, networks, err := l.docker.Labelled(ctx, labelLauncher, l.settings.Name)
	if err != nil {
		return err
	}
	for _, id := range containers {
		slog.InfoContext(ctx, "remove the container of an earlier run", "container", id)
		if err := l.docker.RemoveContainer(ctx, id); err != nil {
			return err
		}
	}
	for _, id := range networks {
		if err := l.docker.RemoveNetwork(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (l *Launcher) labels(id int64) map[string]string {
	return map[string]string{labelRun: strconv.FormatInt(id, 10), labelLauncher: l.settings.Name}
}

func (l *Launcher) checkImage(image string) (string, error) {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", fmt.Errorf("image %q: %w", image, err)
	}
	if !slices.Contains(l.images, named.Name()) {
		return "", fmt.Errorf("the repository of image %q is not in launcher.images", image)
	}
	return reference.FamiliarString(reference.TagNameOnly(named)), nil
}

// Tries until it is done, and says false if the context ended first.
func (l *Launcher) untilDone(ctx context.Context, what string, do func(context.Context) error) bool {
	for said := false; ; said = true {
		err := do(ctx)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if !said {
			slog.WarnContext(ctx, what+": the launcher keeps trying", "error", err)
		}
		pause(ctx)
	}
}

func pause(ctx context.Context) {
	select {
	case <-time.After(retryEvery):
	case <-ctx.Done():
	}
}
