-- projects.stopped_services: the services stopped on purpose, which the reconcile loop leaves down.

-- +goose Up
ALTER TABLE lighthouse.projects
    ADD COLUMN stopped_services text[] NOT NULL DEFAULT '{}';
