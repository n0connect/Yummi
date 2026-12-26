package agent

import (
	"context"
	"database/sql"
	"errors"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// HeldRuns keeps the conversation of every task that waits for an approval, for as
// long as it waits. Set and Get are what the agent framework asks of a checkpoint
// store; the key is the task.
type HeldRuns struct{ db *sql.DB }

// HeldRuns returns the conversations held in the database of s.
func (s *Store) HeldRuns() HeldRuns { return HeldRuns{s.db} }

// Set saves the conversation of a task.
func (h HeldRuns) Set(ctx context.Context, taskID string, state []byte) error {
	_, err := h.db.ExecContext(ctx, `INSERT INTO held_runs(task_id, state) VALUES(?, ?)
		ON CONFLICT(task_id) DO UPDATE SET state = excluded.state, question = ''`, taskID, state)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "hold the run of task %s", taskID)
	}
	return nil
}

// Get returns the conversation of a task, if one is held.
func (h HeldRuns) Get(ctx context.Context, taskID string) (state []byte, held bool, err error) {
	err = h.db.QueryRowContext(ctx, `SELECT state FROM held_runs WHERE task_id = ?`, taskID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, apperr.Wrap(apperr.StoreRead, err, "read the held run of task %s", taskID)
	}
	return state, true, nil
}

// Ask notes what the held run waits for.
func (h HeldRuns) Ask(ctx context.Context, taskID, question string) error {
	if _, err := h.db.ExecContext(ctx, `UPDATE held_runs SET question = ? WHERE task_id = ?`, question, taskID); err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "note the question of task %s", taskID)
	}
	return nil
}

// Question returns what the run of a task waits for, or "" when none is held.
func (h HeldRuns) Question(ctx context.Context, taskID string) (question string, err error) {
	err = h.db.QueryRowContext(ctx, `SELECT question FROM held_runs WHERE task_id = ?`, taskID).Scan(&question)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", apperr.Wrap(apperr.StoreRead, err, "read the question of task %s", taskID)
	}
	return question, nil
}

// Drop ends the hold. One that cannot be removed is swept at the next start.
func (h HeldRuns) Drop(taskID string) {
	_, err := h.db.Exec(`DELETE FROM held_runs WHERE task_id = ?`, taskID)
	logging.Failure("held run not removed", err, "task", taskID)
}

// sweep removes the runs of tasks that were not waiting when the process ended.
func (h HeldRuns) sweep() error {
	_, err := h.db.Exec(`DELETE FROM held_runs WHERE task_id NOT IN (SELECT id FROM agent_tasks WHERE status = ?)`,
		string(StatusAwaitingApproval))
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "sweep held runs")
	}
	return nil
}
