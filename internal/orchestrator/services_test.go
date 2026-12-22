package orchestrator

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lsariol/lighthouse/internal/compose"
	"github.com/lsariol/lighthouse/internal/deploy"
	"github.com/lsariol/lighthouse/internal/docker"
	"github.com/lsariol/lighthouse/internal/github"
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
}

// archive is a repository with these files, as GitHub sends it.
type archive map[string]string

func (a archive) Archive(ctx context.Context, repo github.Repo, sha string, token string) (io.ReadCloser, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for name, contents := range a {
		if err := w.WriteHeader(&tar.Header{Name: "repo/" + name, Mode: 0o644, Size: int64(len(contents)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		io.WriteString(w, contents)
	}
	w.Close()
	z.Close()
	return io.NopCloser(&b), nil
}

// keepOthers doesn't prune the images and build cache of the PC the test runs on.
type keepOthers struct{ *docker.Client }

func (keepOthers) PruneDangling(context.Context) error                  { return nil }
func (keepOthers) PruneBuildCache(context.Context, time.Duration) error { return nil }

// TestRecoveryInDocker recovers a real project through the real deployer; without Docker it's skipped.
func TestRecoveryInDocker(t *testing.T) {
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("no Docker daemon")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	const project = "lighthouse-recovery-test"
	repo := archive{
		"Dockerfile": "FROM alpine:3.24\nCMD [\"sleep\", \"300\"]\n",
		"compose.yaml": "name: " + project + `
services:
  agent: {build: ., init: true, restart: unless-stopped}
  proxy: {build: ., init: true, restart: unless-stopped}
`,
	}
	client, err := docker.New()
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	r := compose.Runner{}
	var out bytes.Buffer
	t.Cleanup(func() {
		r.Down(context.Background(), t.TempDir(), project, &out)
		for _, service := range []string{"agent", "proxy"} {
			client.Untag(context.Background(), project+"-"+service)
			client.Untag(context.Background(), project+"-"+service+":lh-s1")
		}
	})
	o, store, _, clk := setup(t, newGitHub(map[string]string{project: "s1"}), project)
	o.containers = client
	o.deployer = deploy.New(r, keepOthers{client}, repo, nil, deploy.Options{Root: t.TempDir(), Output: &out,
		Poll: 200 * time.Millisecond, Timeouts: deploy.Timeouts{Stable: time.Second}})
	if err := o.Deploy(ctx, project, ""); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}

	container := func(service string) string {
		id, _ := exec.Command("docker", "ps", "-q", "--filter", "name=^"+project+"-"+service+"-1$").Output()
		return strings.TrimSpace(string(id))
	}
	twoPasses := func() {
		t.Helper()
		for range 2 {
			clk.advance(ReconcileEvery)
			if err := o.Reconcile(ctx); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
		}
	}
	agent, proxy := container("agent"), container("proxy")

	if err := client.Stop(ctx, agent); err != nil {
		t.Fatal(err)
	}
	twoPasses()
	if h, _ := store.History(ctx, project, 10); container("agent") != agent || len(h) != 1 {
		t.Errorf("a stopped service: container %q (was %q), %d deploys; want it started without a deploy", container("agent"), agent, len(h))
	}

	// From here on a build fails, so only the kept images can bring it back.
	repo["Dockerfile"] = "FROM alpine:3.24\nRUN false\n"
	clk.advance(ReconcileEvery)
	o.Reconcile(ctx)
	if err := exec.Command("docker", "rm", "-f", agent).Run(); err != nil {
		t.Fatal(err)
	}
	twoPasses()
	h, _ := store.History(ctx, project, 10)
	if back := container("agent"); back == "" || back == agent || len(h) != 2 || h[0].Trigger != projects.TriggerReconcile {
		t.Errorf("a removed service: container %q (was %q), %d deploys\n%s", back, agent, len(h), out.String())
	}
	if container("proxy") != proxy {
		t.Errorf("bringing back agent replaced proxy: %q, was %q", container("proxy"), proxy)
	}
}
