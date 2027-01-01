package launcher

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/moez-rd/coralspace/internal/memory"
	"github.com/moez-rd/coralspace/internal/run"
)

const (
	stopGrace = 10 * time.Second
	// Two of them, and the way to serve, take less than the second that the log may be behind.
	outputEvery = 400 * time.Millisecond
	// serve or the storage may have been made again, which takes them out of the networks of runs.
	joinEvery = 5 * time.Second

	// No one in particular, and not root. docs/run-contract.md names it.
	runUser = "65532:65532"
)

var (
	errCancelled = errors.New("the run was cancelled")
	errTimeLimit = errors.New("the run is over its time limit")
)

// A run that the launcher has claimed and serve does not know to have ended.
type held struct {
	launcher *Launcher
	log      *slog.Logger
	id       int64
	claimed  run.Claimed
	// Ends the context that the run is carried out in, for a reason.
	stop context.CancelCauseFunc
	// Ends only when the launcher can wait no longer.
	closing context.Context
	output  *output
	begun   chan run.Started

	// Both change under the launcher's lock. The memory is 0 once its container is gone.
	memory     memory.Amount
	cancelling bool
}

// The context ends when the run must stop.
func (h *held) carryOut(ctx context.Context, fits bool) {
	// Goes on after the run has ended, until serve knows.
	untilTold, done := context.WithCancel(h.closing)
	var renewing sync.WaitGroup
	renewing.Go(func() { h.renew(untilTold) })

	ended := make(chan struct{})
	var telling sync.WaitGroup
	telling.Go(func() { h.tell(ended) })
	ending, err := h.start(ctx, fits)
	if err != nil {
		h.log.ErrorContext(ctx, "the run cannot start", "image", h.claimed.Container.Image, "error", err)
	}
	h.output.end()
	close(ended)
	telling.Wait()
	if h.insist("finished", ending) {
		h.log.InfoContext(ctx, "run finished", "stopped", string(ending.Stopped))
	}
	done()
	renewing.Wait()
}

func (h *held) start(ctx context.Context, fits bool) (run.Ending, error) {
	never := func(err error) (run.Ending, error) {
		if ctx.Err() != nil {
			return run.Ending{Stopped: whyStopped(ctx)}, nil
		}
		return run.Ending{Stopped: run.NeverStarted}, err
	}
	l := h.launcher
	if !fits {
		return never(errors.New("it takes more memory than launcher.total_memory leaves"))
	}
	image, err := l.checkImage(h.claimed.Container.Image)
	if err != nil {
		l.release(h)
		return never(err)
	}
	imageID, err := l.docker.Image(ctx, image)
	if err != nil {
		l.release(h)
		return never(err)
	}
	subnet, giveBack, err := l.subnets.take()
	if err != nil {
		l.release(h)
		return never(err)
	}

	var network, container string
	defer func() {
		h.remove(container, network, func() {
			giveBack()
			l.release(h)
		})
	}()
	// Random, since a container can find its name and that of its network. The label tells the operator which run it is.
	name := "coralspace-run-" + strings.ToLower(rand.Text()[:12])
	// Not with ctx: a cancel in the middle would leave behind what Docker made and did not name.
	if network, err = l.docker.CreateNetwork(h.closing, name, subnet, l.labels(h.id)); err != nil {
		return never(err)
	}
	if err := l.docker.Join(h.closing, network, l.settings.Networks); err != nil {
		return never(err)
	}
	container, err = l.docker.CreateContainer(h.closing, Container{
		Name: name, Image: imageID, User: runUser, DropCapabilities: []string{"ALL"}, SecurityOptions: []string{"no-new-privileges"},
		Memory: h.memory, CPUs: l.settings.MaxCPUs, Processes: l.settings.MaxProcesses, Network: network, Labels: l.labels(h.id),
	})
	if err != nil || ctx.Err() != nil {
		return never(err)
	}

	started := false
	var joining sync.WaitGroup
	running, over := context.WithCancel(h.closing)
	exit, err := l.docker.Run(h.closing, container, h.claimed.Spec, h.output.stdout(), h.output.stderr(), func() {
		started = true
		h.begun <- run.Started{ContainerID: container, ImageID: imageID}
		h.log.InfoContext(ctx, "run started", "container", container, "image", imageID)
		limit := time.AfterFunc(time.Duration(h.claimed.Container.TimeLimitSeconds)*time.Second, func() { h.stop(errTimeLimit) })
		context.AfterFunc(running, func() { limit.Stop() })
		joining.Go(func() { h.keepJoined(running, network) })
		joining.Go(func() {
			select {
			case <-ctx.Done():
				h.stopContainer(container)
			case <-running.Done():
			}
		})
	})
	// Before the wait: what stops it from here on comes too late.
	stopped := run.NotStopped
	if ctx.Err() != nil {
		stopped = whyStopped(ctx)
	}
	over()
	joining.Wait()
	switch {
	case !started:
		return never(err)
	case err != nil:
		// Docker went away under the run, or the launcher can wait no longer.
		if stopped == run.NotStopped {
			stopped = run.StoppedWithLauncher
		}
		h.log.ErrorContext(ctx, "the end of the run was not seen", "error", err)
		return run.Ending{Stopped: stopped}, nil
	case stopped == run.NotStopped && exit.OutOfMemory:
		stopped = run.StoppedOverMemory
	}
	return run.Ending{ExitCode: &exit.Code, Stopped: stopped}, nil
}

func whyStopped(ctx context.Context) run.Stopped {
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errCancelled):
		return run.StoppedByCancel
	case errors.Is(cause, errTimeLimit):
		return run.StoppedOverTime
	}
	return run.StoppedWithLauncher
}

func (h *held) stopContainer(container string) {
	err := h.launcher.docker.Stop(h.closing, container, stopGrace)
	if err == nil {
		return
	}
	h.log.WarnContext(h.closing, "stop the container; it is removed instead", "error", err)
	if err := h.launcher.docker.RemoveContainer(h.closing, container); err != nil {
		h.log.ErrorContext(h.closing, "remove the container", "error", err)
	}
}

// Calls gone once both are, which may be after it has returned.
func (h *held) remove(container, network string, gone func()) {
	docker := h.launcher.docker
	try := func(ctx context.Context) error {
		if container != "" {
			if err := docker.RemoveContainer(ctx, container); err != nil {
				return err
			}
		}
		if network != "" {
			return docker.RemoveNetwork(ctx, network)
		}
		return nil
	}
	if try(h.closing) == nil {
		gone()
		return
	}
	// serve need not wait for it to hear how the run ended.
	go func() {
		if h.launcher.untilDone(h.closing, "remove the container and network of a run", try) {
			gone()
		}
	}()
}

func (h *held) keepJoined(ctx context.Context, network string) {
	every(ctx, joinEvery, func() {
		if err := h.launcher.docker.Join(ctx, network, h.launcher.settings.Networks); err != nil && ctx.Err() == nil {
			h.log.WarnContext(ctx, "put the platform in the network of the run", "error", err)
		}
	})
}

func (h *held) renew(ctx context.Context) {
	every(ctx, h.launcher.settings.RenewEvery, func() { h.insistWhile(ctx, "lease", struct{}{}) })
}

// Sends what the run writes, until it has ended and all is sent.
func (h *held) tell(ended <-chan struct{}) {
	tick := time.NewTicker(outputEvery)
	defer tick.Stop()
	for number, over := int32(0), false; !over; {
		select {
		case <-tick.C:
		case <-ended:
			over = true
		}
		select {
		case started := <-h.begun:
			h.insist("started", started)
		default:
		}
		for {
			batch, ok := h.output.take()
			if !ok {
				break
			}
			number++
			batch.Number = number
			h.insist("output", batch)
		}
	}
}

func (h *held) insist(what string, report any) bool { return h.insistWhile(h.closing, what, report) }

// Reports until serve has it. Says false if it never will: then no one waits for more of this run.
func (h *held) insistWhile(ctx context.Context, what string, report any) bool {
	for said := false; ctx.Err() == nil; said = true {
		err := h.launcher.serve.report(ctx, h.id, what, report)
		if err == nil {
			return true
		}
		if errors.Is(err, errNotHeld) {
			// It was lost, or deleted with its project.
			h.stop(err)
			return false
		}
		if _, refused := errors.AsType[*refusedError](err); refused {
			h.log.ErrorContext(ctx, "serve refuses a report", "report", what, "error", err)
			return false
		}
		if !said && ctx.Err() == nil {
			h.log.WarnContext(ctx, "serve does not take a report; the launcher keeps trying", "report", what, "error", err)
		}
		pause(ctx)
	}
	return false
}

func every(ctx context.Context, interval time.Duration, do func()) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			do()
		}
	}
}
