package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lsariol/lighthouse/internal/projects"
	"github.com/lsariol/lighthouse/internal/settings"
)

// Reconcile brings back projects that have been down, or partly down, for two passes.
func (o *Orchestrator) Reconcile(ctx context.Context) error {
	if o.containers == nil {
		return nil
	}
	list, err := o.store.List(ctx)
	if err != nil {
		return err
	}
	byOrder(list)

	var failed []string
	for _, p := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w := o.watchOf(p.Name)
		if p.Stopped || p.DeployedSHA == "" || p.PublishOnly() {
			w.recovery = recovery{}
			continue
		}
		services, err := o.Services(ctx, p)
		if err != nil {
			failed = append(failed, p.Name)
			o.reconcileLog.Error("can't tell whether a project is running", "project", p.Name, "err", err)
			continue
		}
		why, start := outage(services)
		if why == "" {
			w.recovery = recovery{}
			continue
		}
		if !w.recovery.seen {
			w.recovery.seen = true
			o.reconcileLog.Info("project looks down; checking again next pass", "project", p.Name, "why", why)
			continue
		}
		if o.now().Before(w.nextAttempt) || o.now().Before(w.recovery.next) {
			continue
		}

		if len(start) > 0 && !w.recovery.started {
			o.reconcileLog.Warn("starting a project's stopped services", "project", p.Name, "why", why)
			err := o.startDown(ctx, p)
			if errors.Is(err, ErrUpdating) {
				continue
			}
			w.recovery.started = true
			if err == nil {
				continue
			}
			o.reconcileLog.Warn("starting them failed, so the project is deployed again", "project", p.Name, "err", err)
		}

		t := target{sha: p.DeployedSHA, version: p.DeployedVersion}
		o.reconcileLog.Warn("bringing a project back", "project", p.Name, "why", why, "what", t.String())
		err = o.deploy(ctx, p, t, projects.TriggerReconcile)
		if err == nil {
			w.recovery = recovery{}
			continue
		}
		w.recovery.wait = min(max(2*w.recovery.wait, minBackoff), maxBackoff)
		w.recovery.next = o.now().Add(w.recovery.wait)
		if errors.Is(err, ErrHandedOff) || errors.Is(err, ErrUpdating) {
			continue
		}
		failed = append(failed, p.Name)
		o.record(ctx, p.Name, err, true)
	}

	if len(failed) > 0 {
		return fmt.Errorf("couldn't bring back %s (each project's error is logged)", strings.Join(failed, ", "))
	}
	return nil
}

// recovery is how far the reconcile loop got with a project that's down.
type recovery struct {
	seen    bool // down at the last pass too
	started bool // its containers were started, which may not have been enough
	wait    time.Duration
	next    time.Time
}

// startDown waits for its turn, then starts the containers that are still down.
func (o *Orchestrator) startDown(ctx context.Context, p projects.Project) error {
	if o.deployer.HandOffInProgress(p.Name) {
		return ErrUpdating
	}
	if err := o.turn.acquire(ctx, settings.Settings{Tier: p.Tier}.Order()); err != nil {
		return err
	}
	defer o.turn.release()

	p, err := o.store.Get(ctx, p.Name)
	if errors.Is(err, projects.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	services, err := o.Services(ctx, p)
	if err != nil {
		return err
	}
	_, start := outage(services)
	var errs []error
	for _, id := range start {
		errs = append(errs, o.containers.Start(ctx, id))
	}
	return errors.Join(errs...)
}

// stillDown checks p again after waiting for a turn; when Docker can't tell, it counts as down.
func (o *Orchestrator) stillDown(ctx context.Context, p projects.Project) bool {
	services, err := o.Services(ctx, p)
	if err != nil {
		return true
	}
	why, _ := outage(services)
	return why != ""
}
