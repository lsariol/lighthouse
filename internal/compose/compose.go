// Package compose runs docker compose with deadlines and a clean environment.
package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Project is what Lighthouse needs from a compose file.
type Project struct {
	Name     string
	Services []Service
	Config   []byte
}

// Service is one service of a compose project.
type Service struct {
	Name       string
	Image      string
	Build      bool
	Context    string
	Dockerfile string

	LongRunning bool // it has a restart policy, so it isn't a one-off job
}

// ImageName is the service's image: its `image:`, or <project>-<service> if it's only built.
func (s Service) ImageName(project string) string {
	if s.Image != "" {
		return s.Image
	}
	return project + "-" + s.Name
}

// Variable is a ${...} variable a compose file uses.
type Variable struct {
	Name     string
	Default  string
	Required bool
}

// Runner runs docker compose.
type Runner struct {
	Docker string
}

func (r Runner) command(ctx context.Context, dir string, env []string, args ...string) *exec.Cmd {
	bin := r.Docker
	if bin == "" {
		bin = "docker"
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{"compose"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(BaseEnv(), env...)
	return cmd
}

// run runs a command with its output to out; its error includes the output's last lines.
func (r Runner) run(ctx context.Context, dir string, env []string, out io.Writer, args ...string) error {
	var tail tailBuffer
	cmd := r.command(ctx, dir, env, args...)
	w := io.MultiWriter(&tail, out)
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker compose %s: %w", args[0], ctx.Err())
		}
		return fmt.Errorf("docker compose %s failed (%v): %s", firstArg(args), err, tail.lastLines(3))
	}
	return nil
}

// output runs a command and returns its standard output.
func (r Runner) output(ctx context.Context, dir string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := r.command(ctx, dir, nil, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("docker compose %s: %w", firstArg(args), ctx.Err())
		}
		return nil, fmt.Errorf("docker compose %s failed (%v): %s", firstArg(args), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func firstArg(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return args[0]
}

// Inspect reads the compose file in dir without filling in variables.
func (r Runner) Inspect(ctx context.Context, dir string) (Project, error) {
	out, err := r.output(ctx, dir, "config", "--no-interpolate", "--format", "json")
	if err != nil {
		return Project{}, err
	}

	var raw struct {
		Name     string `json:"name"`
		Services map[string]struct {
			Image   string `json:"image"`
			Restart string `json:"restart"`
			Deploy  *struct {
				RestartPolicy *struct {
					Condition string `json:"condition"`
				} `json:"restart_policy"`
			} `json:"deploy"`
			Build *struct {
				Context          string `json:"context"`
				Dockerfile       string `json:"dockerfile"`
				DockerfileInline string `json:"dockerfile_inline"`
			} `json:"build"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return Project{}, fmt.Errorf("docker compose config: unexpected output: %v", err)
	}

	p := Project{Name: raw.Name, Config: out}
	for name, s := range raw.Services {
		svc := Service{Name: name, Image: s.Image, LongRunning: s.Restart != "" && s.Restart != "no"}
		if s.Deploy != nil && s.Deploy.RestartPolicy != nil {
			svc.LongRunning = s.Deploy.RestartPolicy.Condition != "none"
		}
		if b := s.Build; b != nil {
			svc.Build = true
			svc.Context = b.Context
			if b.DockerfileInline == "" && !strings.Contains(b.Context, "://") {
				svc.Dockerfile = b.Dockerfile
				if svc.Dockerfile == "" {
					svc.Dockerfile = "Dockerfile"
				}
				if !filepath.IsAbs(svc.Dockerfile) {
					svc.Dockerfile = filepath.Join(b.Context, svc.Dockerfile)
				}
			}
		}
		p.Services = append(p.Services, svc)
	}
	sort.Slice(p.Services, func(i, j int) bool { return p.Services[i].Name < p.Services[j].Name })
	return p, nil
}

// Variables lists the ${...} variables the compose file in dir uses.
func (r Runner) Variables(ctx context.Context, dir string) ([]Variable, error) {
	out, err := r.output(ctx, dir, "config", "--variables", "--format", "json")
	if err != nil {
		return nil, err
	}

	var raw map[string]struct {
		Name         string
		DefaultValue string
		Required     bool
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("docker compose config --variables: unexpected output: %v", err)
	}

	vars := make([]Variable, 0, len(raw))
	for name, v := range raw {
		vars = append(vars, Variable{Name: name, Default: v.DefaultValue, Required: v.Required})
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].Name < vars[j].Name })
	return vars, nil
}

// Build builds the project's images.
func (r Runner) Build(ctx context.Context, dir string, project string, env []string, out io.Writer) error {
	return r.run(ctx, dir, env, out, "-p", project, "build")
}

// BuildStage builds one Dockerfile stage, such as test, without build arguments or secrets.
func (r Runner) BuildStage(ctx context.Context, buildContext string, dockerfile string, target string, out io.Writer) error {
	bin := r.Docker
	if bin == "" {
		bin = "docker"
	}
	var tail tailBuffer
	cmd := exec.CommandContext(ctx, bin, "build", "--target", target, "--file", dockerfile, buildContext)
	cmd.Env = BaseEnv()
	w := io.MultiWriter(&tail, out)
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker build --target %s: %w", target, ctx.Err())
		}
		return fmt.Errorf("docker build --target %s failed (%v): %s", target, err, tail.lastLines(3))
	}
	return nil
}

// Exec runs a command in a running container, its standard output to stdout.
func (r Runner) Exec(ctx context.Context, container string, command []string, stdout io.Writer) error {
	bin := r.Docker
	if bin == "" {
		bin = "docker"
	}
	var stderr tailBuffer
	cmd := exec.CommandContext(ctx, bin, append([]string{"exec", container}, command...)...)
	cmd.Env = BaseEnv()
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker exec %s: %w", container, ctx.Err())
		}
		return fmt.Errorf("docker exec %s failed (%v): %s", container, err, stderr.lastLines(3))
	}
	return nil
}

// RunDetached starts a container without Compose labels; env's values stay off the command line.
func (r Runner) RunDetached(ctx context.Context, name string, image string, volumes []string, env []string, command []string) error {
	args := []string{"run", "-d", "--name", name,
		"--label", "com.docker.compose.project=", "--label", "com.docker.compose.service="}
	for _, v := range volumes {
		args = append(args, "-v", v)
	}
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		args = append(args, "-e", key)
	}
	args = append(args, "--entrypoint", command[0], image)
	args = append(args, command[1:]...)
	return r.docker(ctx, env, args...)
}

// RemoveContainer removes a container, running or not; a missing one is fine.
func (r Runner) RemoveContainer(ctx context.Context, name string) error {
	err := r.docker(ctx, nil, "rm", "-f", name)
	if err != nil && strings.Contains(err.Error(), "No such container") {
		return nil
	}
	return err
}

// docker runs a docker command (not compose) with the base environment plus env.
func (r Runner) docker(ctx context.Context, env []string, args ...string) error {
	bin := r.Docker
	if bin == "" {
		bin = "docker"
	}
	var out tailBuffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(BaseEnv(), env...)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker %s: %w", args[0], ctx.Err())
		}
		return fmt.Errorf("docker %s failed (%v): %s", args[0], err, out.lastLines(3))
	}
	return nil
}

// Up starts the project from built images, removing services it no longer has; recreate replaces unchanged containers too; VersionVar in env labels them.
func (r Runner) Up(ctx context.Context, dir string, project string, env []string, recreate bool, out io.Writer) error {
	args := []string{"-p", project}
	if version := lookup(env, VersionVar); version != "" {
		files, err := r.versionLabel(ctx, dir, version)
		if err != nil {
			return err
		}
		args = append(args, files...)
	}
	args = append(args, "up", "-d", "--no-build", "--remove-orphans")
	if recreate {
		args = append(args, "--force-recreate")
	}
	return r.run(ctx, dir, env, out, args...)
}

// VersionVar carries the deploy's version; VersionLabel puts it on every container, for Sonar.
const (
	VersionVar   = "LIGHTHOUSE_DEPLOY_VERSION"
	VersionLabel = "com.mobasity.version"
)

// labelsFile is written next to the compose file at each up.
const labelsFile = ".lighthouse-labels.yaml"

// Compose's own file names, in the order it looks for them.
var (
	composeFiles  = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}
	overrideFiles = []string{"compose.override.yaml", "compose.override.yml", "docker-compose.override.yaml", "docker-compose.override.yml"}
)

// versionLabel writes labelsFile and returns the -f arguments that add VersionLabel to every service.
func (r Runner) versionLabel(ctx context.Context, dir string, version string) ([]string, error) {
	var args []string
	for _, names := range [][]string{composeFiles, overrideFiles} {
		for _, name := range names {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				args = append(args, "-f", name)
				break
			}
		}
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("docker compose: no compose file in %s", dir)
	}
	out, err := r.output(ctx, dir, append(args, "config", "--services", "--no-interpolate")...)
	if err != nil {
		return nil, err
	}
	services := map[string]any{}
	for _, name := range strings.Fields(string(out)) {
		services[name] = map[string]any{"labels": map[string]string{VersionLabel: version}}
	}
	// JSON is YAML, so Compose reads it as an ordinary compose file.
	data, err := json.Marshal(map[string]any{"services": services})
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, labelsFile), data, 0o644); err != nil {
		return nil, fmt.Errorf("docker compose: write %s: %w", labelsFile, err)
	}
	return append(args, "-f", labelsFile), nil
}

// lookup returns name's value in env, or "".
func lookup(env []string, name string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == name {
			return v
		}
	}
	return ""
}

// Down stops and removes the project's containers and networks.
func (r Runner) Down(ctx context.Context, dir string, project string, out io.Writer) error {
	return r.run(ctx, dir, nil, out, "-p", project, "down")
}

// baseVars is the environment docker needs; nothing else of Lighthouse's reaches a project.
var baseVars = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "TMPDIR": true, "TMP": true, "TEMP": true,
	"DOCKER_HOST": true, "DOCKER_CONFIG": true, "DOCKER_CONTEXT": true, "DOCKER_CERT_PATH": true, "DOCKER_TLS_VERIFY": true,
	"SYSTEMROOT": true, "WINDIR": true, "COMSPEC": true, "PATHEXT": true, "USERPROFILE": true,
	"APPDATA": true, "LOCALAPPDATA": true, "PROGRAMDATA": true, "PROGRAMFILES": true, "HOMEDRIVE": true, "HOMEPATH": true,
}

// BaseEnv returns the part of this process's environment that docker needs.
func BaseEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if baseVars[strings.ToUpper(name)] {
			env = append(env, kv)
		}
	}
	return env
}

// tailBuffer keeps the last 8 KB written to it.
type tailBuffer struct {
	buf []byte
}

const tailSize = 8 << 10

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailSize {
		t.buf = t.buf[len(t.buf)-tailSize:]
	}
	return len(p), nil
}

func (t *tailBuffer) lastLines(n int) string {
	lines := strings.Split(strings.TrimSpace(string(t.buf)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}
