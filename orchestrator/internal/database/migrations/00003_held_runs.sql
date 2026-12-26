-- +goose Up
-- The conversation of a task that waits for an approval, so that the operator can
-- still answer after a restart. A row lives only as long as the wait.
CREATE TABLE held_runs (
    task_id  TEXT PRIMARY KEY,
    state    BLOB NOT NULL,
    question TEXT NOT NULL DEFAULT ''
);
