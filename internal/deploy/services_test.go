package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/lsariol/lighthouse/internal/compose"
	"github.com/lsariol/lighthouse/internal/projects"
)

func TestServices(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := projects.Project{Name: "landing", ComposeProject: "website"}
	expect := func(when string, want int) {
		t.Helper()
		if services, err := e.d.Services(ctx, p); err != nil || len(services) != want {
			t.Errorf("%s: %+v, %v; want %d services", when, services, err, want)
		}
	}

	expect("never deployed", 0)
	p.DeployedSHA = "aaaaaaaaaaaaaaaa"
	expect("its folder wasn't kept", 0)
	if err := os.MkdirAll(filepath.Join(e.root, "website", "aaaaaaaaaaaa"), 0o755); err != nil {
		t.Fatal(err)
	}
	expect("its folder is there", 2)

	e.compose.services = []compose.Service{{Name: "web"}}
	expect("the same version again", 2)
	p.DeployedSHA = "bbbbbbbbbbbbbbbb"
	if err := os.MkdirAll(filepath.Join(e.root, "website", "bbbbbbbbbbbb"), 0o755); err != nil {
		t.Fatal(err)
	}
	expect("a new version", 1)
}
