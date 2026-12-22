package orchestrator

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/lsariol/lighthouse/internal/docker"
	"github.com/lsariol/lighthouse/internal/projects"
)

// StateMissing is the state of a service that should run but has no container.
const StateMissing = "missing"

// Service is one service of a project, as it is now.
type Service struct {
	Name        string
	ContainerID string
	Container   string
	State       string
	Health      string
	ExitCode    int
	Stopped     bool // on purpose
	Down        bool // should be running, and isn't
}

// running reports whether a container in this state is up or being restarted by Docker.
func running(state string) bool { return state == "running" || state == "restarting" }

// Services compares p's containers with the services its deployed version should have.
func (o *Orchestrator) Services(ctx context.Context, p projects.Project) ([]Service, error) {
	if o.containers == nil {
		return nil, errors.New("Docker: not connected")
	}
	containers, err := o.containers.ProjectContainers(ctx, p.ComposeName())
	if err != nil {
		return nil, err
	}
	stopped := func(service string) bool { return p.Stopped || slices.Contains(p.StoppedServices, service) }

	var list []Service
	found := map[string]bool{}
	for _, c := range containers {
		found[c.Service] = true
		s := Service{Name: c.Service, ContainerID: c.ID, Container: c.Name, State: c.State, Health: c.Health, ExitCode: c.ExitCode}
		if !running(c.State) {
			s.Stopped = stopped(c.Service)
			if !s.Stopped {
				d, err := o.containers.Inspect(ctx, c.ID)
				if docker.IsNotFound(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				s.Down = d.RestartPolicy != "" && d.RestartPolicy != "no"
			}
		}
		list = append(list, s)
	}

	expected, err := o.deployer.Services(ctx, p)
	if err != nil {
		o.log.Warn("removed containers can't be noticed: the services a project should have are unknown", "project", p.Name, "err", err)
	}
	for _, e := range expected {
		if e.LongRunning && !found[e.Name] {
			s := stopped(e.Name)
			list = append(list, Service{Name: e.Name, State: StateMissing, Stopped: s, Down: !s})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

// outage says why a project is down, or partly down ("" if it isn't), and which containers to start if that may be enough.
func outage(services []Service) (why string, start []string) {
	if len(services) == 0 {
		return "it has no containers", nil
	}
	var reasons []string
	up, missing := false, false
	for _, s := range services {
		up = up || running(s.State)
		if !s.Down {
			continue
		}
		reasons = append(reasons, s.Name+" is "+s.State)
		start = append(start, s.ContainerID)
		missing = missing || s.ContainerID == ""
	}
	if !up || missing {
		start = nil
	}
	return strings.Join(reasons, ", "), start
}
