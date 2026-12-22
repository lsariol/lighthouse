package orchestrator

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/lsariol/lighthouse/internal/compose"
	"github.com/lsariol/lighthouse/internal/deploy"
	"github.com/lsariol/lighthouse/internal/docker"
	"github.com/lsariol/lighthouse/internal/projects"
)

// TestServicesInDocker stops, starts and removes a real project's container; without Docker it's skipped.
func TestServicesInDocker(t *testing.T) {
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("no Docker daemon")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	const project = "lighthouse-services-test"
	root := t.TempDir()
	dir := filepath.Join(root, project, "s1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(`
services:
  agent: {image: "alpine:3.24", command: ["sleep", "300"], init: true, restart: unless-stopped}
  job: {image: "alpine:3.24", command: ["true"]}
  proxy: {image: "alpine:3.24", command: ["sleep", "300"], init: true, restart: unless-stopped}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := compose.Runner{}
	var out bytes.Buffer
	t.Cleanup(func() { r.Down(context.Background(), t.TempDir(), project, &out) })
	if err := r.Up(ctx, dir, project, nil, false, &out); err != nil {
		t.Fatalf("Up: %v\n%s", err, out.String())
	}

	client, err := docker.New()
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	o, store, _, _ := setup(t, newGitHub(map[string]string{project: "s1"}), project)
	o.Scan(ctx)
	o.containers = client
	o.deployer = deploy.New(r, client, nil, nil, deploy.Options{Root: root})
	p := get(t, store, project)

	expect := func(when string, wantWhy string, wantStart int) string {
		t.Helper()
		services, err := o.Services(ctx, p)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		why, start := outage(services)
		if why != wantWhy || len(start) != wantStart {
			t.Errorf("%s: %q, %d to start; want %q, %d (%+v)", when, why, len(start), wantWhy, wantStart, services)
		}
		for _, s := range services {
			if s.Name == "agent" {
				return s.ContainerID
			}
		}
		return ""
	}

	agent := expect("just started", "", 0)
	if err := client.Stop(ctx, agent); err != nil {
		t.Fatal(err)
	}
	expect("agent stopped", "agent is exited", 1)
	p.StoppedServices = []string{"agent"}
	expect("agent stopped on purpose", "", 0)
	p.StoppedServices = nil
	if err := o.startDown(ctx, p); err != nil {
		t.Fatal(err)
	}
	expect("agent started again", "", 0)
	if err := exec.Command("docker", "rm", "-f", agent).Run(); err != nil {
		t.Fatal(err)
	}
	expect("agent removed", "agent is missing", 0)

	// Only a deploy brings a removed container back.
	o.deployer = &fakeDeployer{result: func(deploy.Request) deploy.Result {
		return deploy.Result{Status: projects.StatusSucceeded, Err: r.Up(ctx, dir, project, nil, false, &out)}
	}, services: map[string][]compose.Service{project: {{Name: "agent", LongRunning: true}, {Name: "proxy", LongRunning: true}}}}
	o.Reconcile(ctx)
	if err := o.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	expect("after the recovery", "", 0)
}
