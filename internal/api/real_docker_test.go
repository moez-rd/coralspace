package api_test

import (
	"context"
	"crypto/rand"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	launchers "github.com/moez-rd/coralspace/internal/launcher"
)

// A Docker with the network that runs share with the platform, and a container in it that stands for serve. Another
// network, which runs do not share, has it by another name.
type realDocker struct {
	t        *testing.T
	api      *client.Client
	network  string
	platform string
}

func startRealDocker(t *testing.T, tool string) realDocker {
	t.Helper()
	api, err := client.New(client.WithHost(os.Getenv("CORALSPACE_TEST_DOCKER_HOST")))
	if err != nil {
		t.Fatal(err)
	}
	d := realDocker{t: t, api: api, network: "coralspace-test-" + strings.ToLower(rand.Text()[:12])}
	t.Cleanup(func() { _ = api.Close() })
	unshared := d.network + "-data"
	for _, name := range []string{d.network, unshared} {
		if _, err := api.NetworkCreate(t.Context(), name, client.NetworkCreateOptions{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := api.NetworkRemove(context.Background(), name, client.NetworkRemoveOptions{}); err != nil {
				t.Error(err)
			}
		})
	}
	made, err := api.ContainerCreate(t.Context(), client.ContainerCreateOptions{
		Config:     &container.Config{Image: tool, Entrypoint: []string{"nc", "-lk", "-p", "7000", "-e", "echo", "platform"}},
		HostConfig: &container.HostConfig{NetworkMode: container.NetworkMode(d.network)},
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
			d.network: {Aliases: []string{"platform"}},
			unshared:  {Aliases: []string{"platform-data"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d.platform = made.ID
	t.Cleanup(func() {
		if _, err := api.ContainerRemove(context.Background(), made.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			t.Error(err)
		}
	})
	if _, err := api.ContainerStart(t.Context(), made.ID, client.ContainerStartOptions{}); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d realDocker) labelled(name string) int {
	d.t.Helper()
	label := client.Filters{}.Add("label", "coralspace.launcher="+name)
	containers, err := d.api.ContainerList(d.t.Context(), client.ContainerListOptions{All: true, Filters: label})
	if err != nil {
		d.t.Fatal(err)
	}
	networks, err := d.api.NetworkList(d.t.Context(), client.NetworkListOptions{Filters: label})
	if err != nil {
		d.t.Fatal(err)
	}
	return len(containers.Items) + len(networks.Items)
}

func TestLauncherRunsAToolOnDocker(t *testing.T) {
	image := os.Getenv("CORALSPACE_TEST_TOOL_IMAGE")
	if image == "" {
		t.Skip("needs Docker and the image of tests/tool: run `just test`")
	}
	tools := testTools(t)
	tools[0].Image = image
	c := startTargetingWith(t, tools)
	docker := startRealDocker(t, image)
	runtime, err := launchers.OpenDocker(os.Getenv("CORALSPACE_TEST_DOCKER_HOST"))
	if err != nil {
		t.Fatal(err)
	}
	settings := launcherSettings(c.road(t))
	settings.Name, settings.Images, settings.Networks = docker.network, []string{strings.Split(image, ":")[0]}, []string{docker.network}
	settings.RunSubnets = netip.MustParsePrefix("10.213.240.0/24")
	stop := launch(t, settings, runtime)

	start := func(t *testing.T, name, does string) *follower {
		t.Helper()
		c.owner.saveTarget("POST", ingestions, anIngestion(input{
			"name": name, "memory": "64 MiB", "parameters": input{"tables": []string{"a"}, "after": does},
		}))
		return c.owner.follow(c.runNow(c.owner, name).Number, "")
	}
	event := func(t *testing.T, f *follower, name string) map[string]any {
		t.Helper()
		f.until(func() bool {
			return slices.ContainsFunc(f.all, func(one map[string]any) bool { return one["event"] == name })
		})
		return f.all[0]
	}
	waiting := start(t, "waiting", "wait")
	heard := event(t, waiting, "waiting")
	address, _ := heard["address"].(string)
	if heard["answers"] != "run" {
		t.Fatalf("the run that others try to reach says %v", heard)
	}

	t.Run("within its bounds", func(t *testing.T) {
		run := start(t, "look", "look")
		run.until(nil)
		if run.Run.State != "succeeded" || !strings.HasPrefix(run.Log, "the spec has ") || !strings.HasPrefix(run.Run.ImageID, "sha256:") {
			t.Fatalf("run = %+v, log = %q", run.Run, run.Log)
		}
		saw := run.all[0]
		for name, want := range map[string]string{
			"uid": "65532", "groups": "65532", "capabilities": strings.Repeat("0", 32), "noNewPrivileges": "1",
			"memory": "67108864 ", "swap": "0 ", "processes": "100 ", "cpu": "150000 100000 ", "socket": "",
		} {
			if saw[name] != want {
				t.Errorf("%s = %q, want %q", name, saw[name], want)
			}
		}
		if names, _ := saw["names"].(string); strings.Contains(names, "coralspace") {
			t.Errorf("it is told %q", names)
		}
	})
	t.Run("apart from other runs", func(t *testing.T) {
		run := start(t, "reach", "reach "+address)
		run.until(nil)
		if got := run.all[0]; address == "" || got["platform"] != "platform" || got["unshared"] != "" || got["run"] != "" || got["internet"] != "yes" {
			t.Errorf("with the other run at %s, it reaches %v", address, got)
		}
	})
	t.Run("out of memory", func(t *testing.T) {
		run := start(t, "fill", "fill")
		run.until(nil)
		if run.Run.Reason != "out_of_memory" {
			t.Errorf("run = %+v", run.Run)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		c.owner.getRun("POST", waiting.Run.path()+"/cancel")
		waiting.until(nil)
		if waiting.Run.State != "cancelled" || waiting.Run.ExitCode == nil || *waiting.Run.ExitCode != 3 || !strings.HasSuffix(waiting.Log, "stopping\n") {
			t.Errorf("run = %+v, log = %q", waiting.Run, waiting.Log)
		}
	})
	t.Run("interrupted, and killed when it does not end", func(t *testing.T) {
		run := start(t, "ignore", "ignore")
		event(t, run, "waiting")
		began := time.Now()
		stop()
		run.until(nil)
		if took := time.Since(began); run.Run.Reason != "interrupted" || *run.Run.ExitCode != 137 || took < 9*time.Second || took > 15*time.Second {
			t.Errorf("after %s, run = %+v", took, run.Run)
		}
		if left := docker.labelled(docker.network); left != 0 {
			t.Errorf("%d containers and networks are left", left)
		}
	})
}
