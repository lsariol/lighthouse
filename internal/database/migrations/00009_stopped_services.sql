-- projects.stopped_services: the services stopped on purpose (`stop <name>:<service>`),
-- so the reconcile loop leaves them down while the rest of the project runs.

-- +goose Up
ALTER TABLE lighthouse.projects
    ADD COLUMN stopped_services text[] NOT NULL DEFAULT '{}';
