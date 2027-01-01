package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

type Docker struct{ api *client.Client }

// With an empty host, Docker is at its usual socket.
func OpenDocker(host string) (*Docker, error) {
	options := []client.Opt{}
	if host != "" {
		options = append(options, client.WithHost(host))
	}
	api, err := client.New(options...)
	if err != nil {
		return nil, fmt.Errorf("open Docker: %w", err)
	}
	return &Docker{api}, nil
}

func (d *Docker) Ping(ctx context.Context) error {
	if _, err := d.api.Ping(ctx, client.PingOptions{}); err != nil {
		return fmt.Errorf("reach Docker: %w", err)
	}
	return nil
}

func (d *Docker) Image(ctx context.Context, reference string) (string, error) {
	image, err := d.api.ImageInspect(ctx, reference)
	if errdefs.IsNotFound(err) {
		pulled, pullErr := d.api.ImagePull(ctx, reference, client.ImagePullOptions{})
		if pullErr == nil {
			pullErr = errors.Join(pulled.Wait(ctx), pulled.Close())
		}
		if pullErr != nil {
			return "", fmt.Errorf("image %s is not on this machine; pull it: %w", reference, pullErr)
		}
		image, err = d.api.ImageInspect(ctx, reference)
	}
	if err != nil {
		return "", fmt.Errorf("read image %s: %w", reference, err)
	}
	return image.ID, nil
}

func (d *Docker) CreateNetwork(ctx context.Context, name string, subnet netip.Prefix, labels map[string]string) (string, error) {
	made, err := d.api.NetworkCreate(ctx, name, client.NetworkCreateOptions{
		Driver: "bridge", Labels: labels, IPAM: &network.IPAM{Config: []network.IPAMConfig{{Subnet: subnet}}},
	})
	if err != nil {
		return "", fmt.Errorf("create a network for the run in %s: %w", subnet, err)
	}
	return made.ID, nil
}

func (d *Docker) Join(ctx context.Context, id string, others []string) error {
	in, err := d.api.NetworkInspect(ctx, id, client.NetworkInspectOptions{})
	if err != nil {
		return fmt.Errorf("read the network of the run: %w", err)
	}
	var failed []error
	for _, other := range others {
		shared, err := d.api.NetworkInspect(ctx, other, client.NetworkInspectOptions{})
		if err != nil {
			failed = append(failed, fmt.Errorf("read network %s: %w", other, err))
			continue
		}
		for member := range shared.Network.Containers {
			if _, joined := in.Network.Containers[member]; !joined {
				failed = append(failed, d.join(ctx, id, member, shared.Network.Name))
			}
		}
	}
	return errors.Join(failed...)
}

func (d *Docker) join(ctx context.Context, id, member, other string) error {
	found, err := d.api.ContainerInspect(ctx, member, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read container %s of network %s: %w", member, other, err)
	}
	endpoint := network.EndpointSettings{
		// Or its way out, and its published ports, could move to this network, which goes when the run ends.
		GwPriority: -1,
	}
	if there := found.Container.NetworkSettings.Networks[other]; there != nil {
		endpoint.Aliases = there.Aliases
	}
	if _, err := d.api.NetworkConnect(ctx, id, client.NetworkConnectOptions{Container: member, EndpointConfig: &endpoint}); err != nil {
		return fmt.Errorf("put container %s in the network of the run: %w", strings.TrimPrefix(found.Container.Name, "/"), err)
	}
	return nil
}

func (d *Docker) RemoveNetwork(ctx context.Context, id string) error {
	// Those that do not run too: they could not start again without the network.
	members, err := d.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("network", id)})
	if err != nil {
		return fmt.Errorf("list the containers in network %s: %w", id, err)
	}
	for _, member := range members.Items {
		_, err := d.api.NetworkDisconnect(ctx, id, client.NetworkDisconnectOptions{Container: member.ID, Force: true})
		if err != nil && !errdefs.IsNotFound(err) {
			return fmt.Errorf("take container %s out of network %s: %w", member.ID, id, err)
		}
	}
	if _, err := d.api.NetworkRemove(ctx, id, client.NetworkRemoveOptions{}); err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("remove network %s: %w", id, err)
	}
	return nil
}

func (d *Docker) CreateContainer(ctx context.Context, wanted Container) (string, error) {
	memory := int64(wanted.Memory) << 20
	made, err := d.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: wanted.Name,
		Config: &container.Config{
			Image: wanted.Image, User: wanted.User, Labels: maps.Clone(wanted.Labels),
			OpenStdin: true, StdinOnce: true, AttachStdin: true, AttachStdout: true, AttachStderr: true,
		},
		HostConfig: &container.HostConfig{
			NetworkMode: container.NetworkMode(wanted.Network),
			CapDrop:     wanted.DropCapabilities,
			SecurityOpt: wanted.SecurityOptions,
			// What it writes can hold secrets. They are masked on the way to serve, not in a file of Docker.
			LogConfig: container.LogConfig{Type: "none"},
			Resources: container.Resources{
				Memory: memory,
				// The same, which leaves no swap.
				MemorySwap: memory,
				NanoCPUs:   int64(wanted.CPUs * 1e9),
				PidsLimit:  &wanted.Processes,
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("create the container: %w", err)
	}
	return made.ID, nil
}

func (d *Docker) Run(ctx context.Context, id string, input []byte, stdout, stderr io.Writer, started func()) (Exit, error) {
	streams, err := d.api.ContainerAttach(ctx, id, client.ContainerAttachOptions{Stream: true, Stdin: true, Stdout: true, Stderr: true})
	if err != nil {
		return Exit{}, fmt.Errorf("attach to the container: %w", err)
	}
	defer streams.Close()
	// The context does not end a stream that is open.
	defer context.AfterFunc(ctx, streams.Close)()
	// Before the start, or the end of a short run could be missed.
	waiting := d.api.ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := d.api.ContainerStart(ctx, id, client.ContainerStartOptions{}); err != nil {
		return Exit{}, fmt.Errorf("start the container: %w", err)
	}
	started()
	go func() {
		// A tool that ends without reading it all is no error.
		_, _ = streams.Conn.Write(input)
		_ = streams.CloseWrite()
	}()
	if _, err := stdcopy.StdCopy(stdout, stderr, streams.Reader); err != nil {
		return Exit{}, fmt.Errorf("read what the container writes: %w", err)
	}
	select {
	case err := <-waiting.Error:
		return Exit{}, fmt.Errorf("wait for the end of the container: %w", err)
	case ended := <-waiting.Result:
		found, err := d.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return Exit{}, fmt.Errorf("read how the container ended: %w", err)
		}
		return Exit{Code: int32(ended.StatusCode), OutOfMemory: found.Container.State.OOMKilled}, nil
	}
}

func (d *Docker) Stop(ctx context.Context, id string, grace time.Duration) error {
	// The signal is named, since an image can set another.
	_, err := d.api.ContainerStop(ctx, id, client.ContainerStopOptions{Signal: "SIGTERM", Timeout: new(int(grace.Seconds()))})
	if err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("stop the container: %w", err)
	}
	return nil
}

func (d *Docker) RemoveContainer(ctx context.Context, id string) error {
	_, err := d.api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	if err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("remove container %s: %w", id, err)
	}
	return nil
}

func (d *Docker) Labelled(ctx context.Context, key, value string) (containers, networks []string, err error) {
	label := client.Filters{}.Add("label", key+"="+value)
	found, err := d.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: label})
	if err != nil {
		return nil, nil, fmt.Errorf("list the containers of runs: %w", err)
	}
	for _, one := range found.Items {
		containers = append(containers, one.ID)
	}
	nets, err := d.api.NetworkList(ctx, client.NetworkListOptions{Filters: label})
	if err != nil {
		return nil, nil, fmt.Errorf("list the networks of runs: %w", err)
	}
	for _, one := range nets.Items {
		networks = append(networks, one.ID)
	}
	return containers, networks, nil
}
