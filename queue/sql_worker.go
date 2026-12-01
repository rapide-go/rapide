package queue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ProcessNext claims and runs the next ready job on queueName.
func (s *SQLStore) ProcessNext(ctx context.Context, queueName string) (bool, error) {
	if queueName == "" {
		queueName = "default"
	}
	q := fmt.Sprintf(
		"SELECT id, queue, name, payload, attempts, max_attempts, available_at, created_at FROM jobs WHERE queue = %s AND available_at <= %s ORDER BY id ASC LIMIT 1",
		s.dialect.Placeholder(1), s.dialect.Placeholder(2),
	)
	var job StoredJob
	err := s.db.QueryRowContext(ctx, q, queueName, time.Now().UTC().Unix()).Scan(
		&job.ID, &job.Queue, &job.Name, &job.Payload,
		&job.Attempts, &job.MaxAttempts, &job.AvailableAt, &job.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	s.mu.RLock()
	handler := s.handlers[job.Name]
	s.mu.RUnlock()

	if handler == nil {
		return true, s.moveToFailed(ctx, job, fmt.Errorf("queue: no handler registered for %q", job.Name))
	}

	if err := handler(ctx, []byte(job.Payload)); err != nil {
		nextAttempts := job.Attempts + 1
		if nextAttempts >= job.MaxAttempts {
			return true, s.moveToFailed(ctx, job, err)
		}
		backoff := time.Duration(nextAttempts*nextAttempts) * time.Second
		upd := fmt.Sprintf(
			"UPDATE jobs SET attempts = %s, available_at = %s WHERE id = %s",
			s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3),
		)
		_, uerr := s.db.ExecContext(ctx, upd, nextAttempts, time.Now().UTC().Add(backoff).Unix(), job.ID)
		return true, uerr
	}

	del := fmt.Sprintf("DELETE FROM jobs WHERE id = %s", s.dialect.Placeholder(1))
	_, err = s.db.ExecContext(ctx, del, job.ID)
	return true, err
}

func (s *SQLStore) moveToFailed(ctx context.Context, job StoredJob, runErr error) error {
	ins := fmt.Sprintf(
		"INSERT INTO failed_jobs (queue, name, payload, error, failed_at) VALUES (%s, %s, %s, %s, %s)",
		s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3),
		s.dialect.Placeholder(4), s.dialect.Placeholder(5),
	)
	if _, err := s.db.ExecContext(ctx, ins, job.Queue, job.Name, job.Payload, runErr.Error(), time.Now().UTC().Unix()); err != nil {
		return err
	}
	del := fmt.Sprintf("DELETE FROM jobs WHERE id = %s", s.dialect.Placeholder(1))
	_, err := s.db.ExecContext(ctx, del, job.ID)
	return err
}

// FailedJobs lists all records currently in `failed_jobs`.
func (s *SQLStore) FailedJobs(ctx context.Context) ([]FailedJob, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, queue, name, payload, error, failed_at FROM failed_jobs ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []FailedJob
	for rows.Next() {
		var f FailedJob
		if err := rows.Scan(&f.ID, &f.Queue, &f.Name, &f.Payload, &f.Error, &f.FailedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// RetryFailed moves a failed job by ID back onto the active queue.
func (s *SQLStore) RetryFailed(ctx context.Context, failedID int64) error {
	q := fmt.Sprintf("SELECT id, queue, name, payload, error, failed_at FROM failed_jobs WHERE id = %s", s.dialect.Placeholder(1))
	var fj FailedJob
	if err := s.db.QueryRowContext(ctx, q, failedID).Scan(&fj.ID, &fj.Queue, &fj.Name, &fj.Payload, &fj.Error, &fj.FailedAt); err != nil {
		return err
	}
	now := time.Now().UTC().Unix()
	ins := fmt.Sprintf(
		"INSERT INTO jobs (queue, name, payload, attempts, max_attempts, available_at, created_at) VALUES (%s, %s, %s, %s, %s, %s, %s)",
		s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3),
		s.dialect.Placeholder(4), s.dialect.Placeholder(5), s.dialect.Placeholder(6), s.dialect.Placeholder(7),
	)
	if _, err := s.db.ExecContext(ctx, ins, fj.Queue, fj.Name, fj.Payload, 0, 3, now, now); err != nil {
		return err
	}
	del := fmt.Sprintf("DELETE FROM failed_jobs WHERE id = %s", s.dialect.Placeholder(1))
	_, err := s.db.ExecContext(ctx, del, failedID)
	return err
}

// RunWorker polls queueName until ctx is canceled.
func (s *SQLStore) RunWorker(ctx context.Context, queueName string, pollInterval time.Duration) error {
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		worked, err := s.ProcessNext(ctx, queueName)
		if err != nil {
			return err
		}
		if !worked {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pollInterval):
			}
		}
	}
}
