// Package scheduler runs background jobs inside the server process.
//
// Every tick (one minute) the scheduler takes a lease row in job_runs, so only one server
// instance runs jobs, and starts each job whose interval has passed since its last run
// (stored in job_runs). Jobs must be idempotent: after a crash a job may run again.
//
//	deps.Scheduler.Register("campaign.followups", 5*time.Minute, func(ctx context.Context, now time.Time) error { ... })
package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

// JobFunc runs one job. now is the tick time in UTC.
type JobFunc func(ctx context.Context, now time.Time) error

type job struct {
	name     string
	interval time.Duration
	fn       JobFunc
}

// Scheduler holds the registered jobs.
type Scheduler struct {
	DB   *sqlx.DB
	Tick time.Duration

	mu   sync.Mutex
	jobs []job
}

// New returns a scheduler with a one-minute tick.
func New(db *sqlx.DB) *Scheduler {
	return &Scheduler{DB: db, Tick: time.Minute}
}

// Register adds a job. Call before Start.
func (s *Scheduler) Register(name string, interval time.Duration, fn JobFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, job{name: name, interval: interval, fn: fn})
}

// Start runs the loop until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(s.Tick)
		defer ticker.Stop()
		// First run shortly after start-up.
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.RunDue(ctx, time.Now().UTC())
			case <-ticker.C:
				s.RunDue(ctx, time.Now().UTC())
			}
		}
	}()
}

// RunDue runs every job whose interval has passed. Exported for tests.
func (s *Scheduler) RunDue(ctx context.Context, now time.Time) {
	// A lease row in job_runs makes sure only one instance runs jobs. It holds no
	// connection, so it also works with a pool of a single connection.
	if !s.acquire(ctx, now) {
		return
	}
	defer s.release()

	s.mu.Lock()
	jobs := append([]job(nil), s.jobs...)
	s.mu.Unlock()
	for _, j := range jobs {
		var last sql.NullTime
		err := s.DB.GetContext(ctx, &last, `SELECT last_run_at FROM job_runs WHERE name = ?`, j.name)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("scheduler: %s: %v", j.name, err)
			continue
		}
		if last.Valid && now.Sub(last.Time) < j.interval {
			continue
		}
		s.renew(ctx)
		s.run(ctx, j, now)
	}
}

func (s *Scheduler) run(ctx context.Context, j job, now time.Time) {
	jobCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var errText any
	func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("scheduler: %s panicked: %v", j.name, r)
				errText = "panic"
			}
		}()
		if err := j.fn(jobCtx, now); err != nil {
			log.Printf("scheduler: %s: %v", j.name, err)
			errText = err.Error()
		}
	}()
	if _, err := s.DB.Exec(`INSERT INTO job_runs (name, last_run_at, last_error) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE last_run_at = VALUES(last_run_at), last_error = VALUES(last_error)`, j.name, now, errText); err != nil {
		log.Printf("scheduler: record %s: %v", j.name, err)
	}
}

const (
	leaseName = "__scheduler_lease"
	leaseTTL  = 15 * time.Minute
)

func (s *Scheduler) acquire(ctx context.Context, now time.Time) bool {
	if _, err := s.DB.ExecContext(ctx, `INSERT IGNORE INTO job_runs (name, last_run_at) VALUES (?, NULL)`, leaseName); err != nil {
		log.Printf("scheduler: lease: %v", err)
		return false
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE job_runs SET last_run_at = ? WHERE name = ? AND (last_run_at IS NULL OR last_run_at < ?)`,
		time.Now().UTC(), leaseName, time.Now().UTC().Add(-leaseTTL))
	if err != nil {
		log.Printf("scheduler: lease: %v", err)
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// renew extends the lease before each job (a job may run up to five minutes).
func (s *Scheduler) renew(ctx context.Context) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE job_runs SET last_run_at = ? WHERE name = ?`, time.Now().UTC(), leaseName)
}

func (s *Scheduler) release() {
	_, _ = s.DB.Exec(`UPDATE job_runs SET last_run_at = NULL WHERE name = ?`, leaseName)
}
