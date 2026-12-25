package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
)

type Webhook struct {
	ID             string `json:"id"`
	BotID          string `json:"bot_id"`
	Name           string `json:"name"`
	Secret         string `json:"-"`
	PromptTemplate string `json:"prompt_template"`
	NewThread      bool   `json:"new_thread"`
	ThreadID       string `json:"thread_id"`
	Enabled        bool   `json:"enabled"`
	LastFiredAt    int64  `json:"last_fired_at"`
	FireCount      int    `json:"fire_count"`
	CreatedAt      int64  `json:"created_at"`
}

type CronJob struct {
	ID        string `json:"id"`
	BotID     string `json:"bot_id"`
	Name      string `json:"name"`
	Schedule  string `json:"schedule"`
	Prompt    string `json:"prompt"`
	NewThread bool   `json:"new_thread"`
	ThreadID  string `json:"thread_id"`
	Enabled   bool   `json:"enabled"`
	LastRunAt int64  `json:"last_run_at"`
	NextRunAt int64  `json:"next_run_at"`
	RunCount  int    `json:"run_count"`
	CreatedAt int64  `json:"created_at"`
}

func randomSecret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return "whsec_" + hex.EncodeToString(b)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Store) CreateWebhook(ctx context.Context, w Webhook) (Webhook, error) {
	if w.ID == "" {
		w.ID = uuid.NewString()
	}
	if w.Secret == "" {
		w.Secret = randomSecret()
	}
	if w.PromptTemplate == "" {
		w.PromptTemplate = "Handle this incoming webhook event:\n\n{{payload}}"
	}
	w.CreatedAt = time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO webhooks (id, bot_id, name, secret, prompt_template, new_thread, thread_id, enabled, last_fired_at, fire_count, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?)`,
		w.ID, w.BotID, w.Name, w.Secret, w.PromptTemplate, boolInt(w.NewThread), w.ThreadID, boolInt(w.Enabled), w.CreatedAt,
	)
	return w, err
}

func (s *Store) GetWebhook(ctx context.Context, id string) (Webhook, error) {
	var w Webhook
	var nt, en int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, bot_id, name, secret, prompt_template, new_thread, thread_id, enabled, last_fired_at, fire_count, created_at
		FROM webhooks WHERE id = ?`, id,
	).Scan(&w.ID, &w.BotID, &w.Name, &w.Secret, &w.PromptTemplate, &nt, &w.ThreadID, &en, &w.LastFiredAt, &w.FireCount, &w.CreatedAt)
	w.NewThread = nt != 0
	w.Enabled = en != 0
	return w, err
}

func (s *Store) ListWebhooksByBot(ctx context.Context, botID string) ([]Webhook, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, bot_id, name, secret, prompt_template, new_thread, thread_id, enabled, last_fired_at, fire_count, created_at
		FROM webhooks WHERE bot_id = ? ORDER BY created_at DESC`, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Webhook{}
	for rows.Next() {
		var w Webhook
		var nt, en int
		if err := rows.Scan(&w.ID, &w.BotID, &w.Name, &w.Secret, &w.PromptTemplate, &nt, &w.ThreadID, &en, &w.LastFiredAt, &w.FireCount, &w.CreatedAt); err != nil {
			return nil, err
		}
		w.NewThread = nt != 0
		w.Enabled = en != 0
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) UpdateWebhook(ctx context.Context, id string, enabled *bool, promptTemplate *string) (Webhook, error) {
	w, err := s.GetWebhook(ctx, id)
	if err != nil {
		return Webhook{}, err
	}
	if enabled != nil {
		w.Enabled = *enabled
	}
	if promptTemplate != nil {
		w.PromptTemplate = *promptTemplate
	}
	_, err = s.db.ExecContext(ctx, `UPDATE webhooks SET enabled = ?, prompt_template = ? WHERE id = ?`, boolInt(w.Enabled), w.PromptTemplate, id)
	return w, err
}

func (s *Store) RecordWebhookFire(ctx context.Context, id, threadID string) error {
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		UPDATE webhooks
		SET last_fired_at = ?, fire_count = fire_count + 1,
		    thread_id = CASE WHEN new_thread = 0 AND thread_id = '' THEN ? ELSE thread_id END
		WHERE id = ?`, now, threadID, id)
	return err
}

func (s *Store) DeleteWebhook(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	return err
}

func (s *Store) CreateCronJob(ctx context.Context, c CronJob) (CronJob, error) {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	c.CreatedAt = time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cron_jobs (id, bot_id, name, schedule, prompt, new_thread, thread_id, enabled, last_run_at, next_run_at, run_count, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0, ?)`,
		c.ID, c.BotID, c.Name, c.Schedule, c.Prompt, boolInt(c.NewThread), c.ThreadID, boolInt(c.Enabled), c.NextRunAt, c.CreatedAt,
	)
	return c, err
}

func (s *Store) GetCronJob(ctx context.Context, id string) (CronJob, error) {
	var c CronJob
	var nt, en int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, bot_id, name, schedule, prompt, new_thread, thread_id, enabled, last_run_at, next_run_at, run_count, created_at
		FROM cron_jobs WHERE id = ?`, id,
	).Scan(&c.ID, &c.BotID, &c.Name, &c.Schedule, &c.Prompt, &nt, &c.ThreadID, &en, &c.LastRunAt, &c.NextRunAt, &c.RunCount, &c.CreatedAt)
	c.NewThread = nt != 0
	c.Enabled = en != 0
	return c, err
}

func (s *Store) ListCronJobsByBot(ctx context.Context, botID string) ([]CronJob, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, bot_id, name, schedule, prompt, new_thread, thread_id, enabled, last_run_at, next_run_at, run_count, created_at
		FROM cron_jobs WHERE bot_id = ? ORDER BY created_at DESC`, botID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CronJob{}
	for rows.Next() {
		var c CronJob
		var nt, en int
		if err := rows.Scan(&c.ID, &c.BotID, &c.Name, &c.Schedule, &c.Prompt, &nt, &c.ThreadID, &en, &c.LastRunAt, &c.NextRunAt, &c.RunCount, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.NewThread = nt != 0
		c.Enabled = en != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ListDueCronJobs(ctx context.Context, nowMS int64) ([]CronJob, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, bot_id, name, schedule, prompt, new_thread, thread_id, enabled, last_run_at, next_run_at, run_count, created_at
		FROM cron_jobs WHERE enabled = 1 AND next_run_at > 0 AND next_run_at <= ? ORDER BY next_run_at ASC`, nowMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CronJob{}
	for rows.Next() {
		var c CronJob
		var nt, en int
		if err := rows.Scan(&c.ID, &c.BotID, &c.Name, &c.Schedule, &c.Prompt, &nt, &c.ThreadID, &en, &c.LastRunAt, &c.NextRunAt, &c.RunCount, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.NewThread = nt != 0
		c.Enabled = en != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateCronJob(ctx context.Context, id string, enabled *bool, schedule *string, nextRunAt *int64) (CronJob, error) {
	c, err := s.GetCronJob(ctx, id)
	if err != nil {
		return CronJob{}, err
	}
	if enabled != nil {
		c.Enabled = *enabled
	}
	if schedule != nil {
		c.Schedule = *schedule
	}
	if nextRunAt != nil {
		c.NextRunAt = *nextRunAt
	}
	_, err = s.db.ExecContext(ctx, `UPDATE cron_jobs SET enabled = ?, schedule = ?, next_run_at = ? WHERE id = ?`, boolInt(c.Enabled), c.Schedule, c.NextRunAt, id)
	return c, err
}

func (s *Store) RecordCronRun(ctx context.Context, id, threadID string, nextRunAt int64) error {
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
		UPDATE cron_jobs
		SET last_run_at = ?, next_run_at = ?, run_count = run_count + 1,
		    thread_id = CASE WHEN new_thread = 0 AND thread_id = '' THEN ? ELSE thread_id END
		WHERE id = ?`, now, nextRunAt, threadID, id)
	return err
}

func (s *Store) DeleteCronJob(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM cron_jobs WHERE id = ?`, id)
	return err
}
