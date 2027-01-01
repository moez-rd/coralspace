package launcher

import (
	"context"
	"io"
	"net/netip"
	"time"

	"github.com/moez-rd/coralspace/internal/memory"
)

// What the launcher needs of Docker.
type Runtime interface {
	Ping(ctx context.Context) error
	// The id of the image, which is pulled if it is not there.
	Image(ctx context.Context, reference string) (id string, err error)
	CreateNetwork(ctx context.Context, name string, subnet netip.Prefix, labels map[string]string) (id string, err error)
	// Puts the containers of the other networks in this one too, under the names that they have there.
	Join(ctx context.Context, network string, others []string) error
	// Takes out every container first. A network that is gone is no error, as with a container.
	RemoveNetwork(ctx context.Context, id string) error
	CreateContainer(ctx context.Context, container Container) (id string, err error)
	// Starts the container, writes the input to its standard input and closes that. Returns once the container has ended
	// and all that it wrote is read.
	Run(ctx context.Context, container string, input []byte, stdout, stderr io.Writer, started func()) (Exit, error)
	// Sends SIGTERM, and SIGKILL if the container still runs after the grace.
	Stop(ctx context.Context, container string, grace time.Duration) error
	RemoveContainer(ctx context.Context, id string) error
	// Every container and network with this label, running or not.
	Labelled(ctx context.Context, key, value string) (containers, networks []string, err error)
}

type Container struct {
	Name string
	// An id, so that it is the image that was checked.
	Image string
	// Numbers: the image does not say who they are.
	User             string
	DropCapabilities []string
	SecurityOptions  []string
	Memory           memory.Amount
	CPUs             float64
	Processes        int64
	Network          string
	Labels           map[string]string
}

type Exit struct {
	Code        int32
	OutOfMemory bool
}
