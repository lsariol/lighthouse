package deploy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/lsariol/lighthouse/internal/compose"
	"github.com/lsariol/lighthouse/internal/projects"
)

// deployedServices are the services of the version in dir.
type deployedServices struct {
	dir      string
	services []compose.Service
}

// Services lists the services of p's deployed version, from its deploy folder; none if that wasn't kept.
func (d *Deployer) Services(ctx context.Context, p projects.Project) ([]compose.Service, error) {
	if p.DeployedSHA == "" {
		return nil, nil
	}
	name := p.ComposeName()
	dir := filepath.Join(d.root, name, short12(p.DeployedSHA))

	d.servicesMu.Lock()
	defer d.servicesMu.Unlock()
	if known, ok := d.services[name]; ok && known.dir == dir {
		return known.services, nil
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil, nil
	}
	project, err := d.compose.Inspect(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("read the deployed compose file of %s: %w", p.Name, err)
	}
	d.services[name] = deployedServices{dir, project.Services}
	return project.Services, nil
}
