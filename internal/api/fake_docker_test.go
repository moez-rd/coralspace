package api_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	launchers "github.com/moez-rd/coralspace/internal/launcher"
)

// Docker, where each test says what the containers do.
type fakeDocker struct {
	t       *testing.T
	started chan *fakeContainer
	// Closed when an image that is slow to pull may come. Nil for one that is there.
	pull chan struct{}

	mu         sync.Mutex
	last       int
	containers map[string]*fakeContainer
	networks   map[string]*fakeNetwork
}

type fakeNetwork struct {
	name   string
	subnet netip.Prefix
	labels map[string]string
	joined []string
}

type fakeContainer struct {
	t  *testing.T
	id string
	launchers.Container
	network fakeNetwork
	input   string

	stdout, stderr io.Writer
	ended          chan launchers.Exit
	// Gets the grace of each stop.
	stopped chan time.Duration
}

func newFakeDocker(t *testing.T) *fakeDocker {
	return &fakeDocker{t: t, started: make(chan *fakeContainer, 10), containers: map[string]*fakeContainer{}, networks: map[string]*fakeNetwork{}}
}

func (d *fakeDocker) id(kind string) string {
	d.last++
	return fmt.Sprintf("%s-%d", kind, d.last)
}

func (d *fakeDocker) Ping(context.Context) error { return nil }

func (d *fakeDocker) Image(ctx context.Context, reference string) (string, error) {
	if d.pull != nil {
		select {
		case <-d.pull:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "id of " + reference, nil
}

func (d *fakeDocker) CreateNetwork(_ context.Context, name string, subnet netip.Prefix, labels map[string]string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, other := range d.networks {
		if other.subnet.Overlaps(subnet) {
			return "", fmt.Errorf("%s overlaps with %s", subnet, other.subnet)
		}
	}
	id := d.id("network")
	d.networks[id] = &fakeNetwork{name: name, subnet: subnet, labels: labels}
	return id, nil
}

func (d *fakeDocker) Join(_ context.Context, network string, others []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.networks[network] == nil {
		return errors.New("no such network")
	}
	d.networks[network].joined = others
	return nil
}

func (d *fakeDocker) RemoveNetwork(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, one := range d.containers {
		if one.Network == id {
			return errors.New("the network has a container")
		}
	}
	delete(d.networks, id)
	return nil
}

func (d *fakeDocker) CreateContainer(_ context.Context, wanted launchers.Container) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	made := &fakeContainer{
		t: d.t, id: d.id("container"), Container: wanted, ended: make(chan launchers.Exit, 1), stopped: make(chan time.Duration, 1),
	}
	d.containers[made.id] = made
	return made.id, nil
}

func (d *fakeDocker) Run(ctx context.Context, id string, input []byte, stdout, stderr io.Writer, started func()) (launchers.Exit, error) {
	d.mu.Lock()
	one := d.containers[id]
	one.input, one.stdout, one.stderr, one.network = string(input), stdout, stderr, *d.networks[one.Network]
	d.mu.Unlock()
	started()
	d.started <- one
	select {
	case exit := <-one.ended:
		return exit, nil
	case <-ctx.Done():
		return launchers.Exit{}, ctx.Err()
	}
}

func (d *fakeDocker) Stop(_ context.Context, id string, grace time.Duration) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	one := d.containers[id]
	one.stopped <- grace
	one.end(launchers.Exit{Code: 143})
	return nil
}

func (d *fakeDocker) RemoveContainer(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.containers, id)
	return nil
}

func (d *fakeDocker) Labelled(_ context.Context, key, value string) (containers, networks []string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, one := range d.containers {
		if one.Labels[key] == value {
			containers = append(containers, id)
		}
	}
	for id, one := range d.networks {
		if one.labels[key] == value {
			networks = append(networks, id)
		}
	}
	return containers, networks, nil
}

func (d *fakeDocker) left() (containers, networks []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Sorted(maps.Keys(d.containers)), slices.Sorted(maps.Keys(d.networks))
}

func (d *fakeDocker) next() *fakeContainer {
	d.t.Helper()
	select {
	case one := <-d.started:
		return one
	case <-time.After(5 * time.Second):
		d.t.Fatal("no container was started")
		return nil
	}
}

func (d *fakeDocker) mustStartNone() {
	d.t.Helper()
	select {
	case one := <-d.started:
		d.t.Fatalf("container %+v was started", one.Container)
	case <-time.After(500 * time.Millisecond):
	}
}

func (c *fakeContainer) says(line string) { _, _ = io.WriteString(c.stdout, line+"\n") }

func (c *fakeContainer) logs(text string) { _, _ = io.WriteString(c.stderr, text) }

func (c *fakeContainer) end(exit launchers.Exit) {
	select {
	case c.ended <- exit:
	default:
	}
}

func (c *fakeContainer) succeed() {
	c.says(`{"event":"result","status":"ok"}`)
	c.end(launchers.Exit{})
}

func (c *fakeContainer) mustBeStopped() {
	c.t.Helper()
	select {
	case grace := <-c.stopped:
		if grace != 10*time.Second {
			c.t.Errorf("it gets %s to end", grace)
		}
	case <-time.After(5 * time.Second):
		c.t.Fatal("the container was not stopped")
	}
}
