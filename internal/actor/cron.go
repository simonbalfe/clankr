package actor

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/simonbalfe/clankr/internal/store"
)

func NextCronTime(expr string, from time.Time) (time.Time, error) {
	raw := strings.TrimSpace(expr)
	if raw == "" {
		return time.Time{}, fmt.Errorf("schedule is required")
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "every ") {
		durStr := strings.TrimSpace(lower[len("every "):])
		d, err := time.ParseDuration(durStr)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid interval %q: %w", durStr, err)
		}
		if d < 10*time.Second {
			return time.Time{}, fmt.Errorf("interval must be at least 10s")
		}
		return from.Add(d), nil
	}
	switch lower {
	case "@hourly":
		raw = "0 * * * *"
	case "@daily":
		raw = "0 0 * * *"
	case "@weekly":
		raw = "0 0 * * 0"
	}
	fields := strings.Fields(raw)
	if len(fields) != 5 {
		return time.Time{}, fmt.Errorf("expected 5-field cron (min hour dom month dow) or 'every <duration>'")
	}
	mins, err := parseCronField(fields[0], 0, 59)
	if err != nil {
		return time.Time{}, fmt.Errorf("minute: %w", err)
	}
	hours, err := parseCronField(fields[1], 0, 23)
	if err != nil {
		return time.Time{}, fmt.Errorf("hour: %w", err)
	}
	doms, err := parseCronField(fields[2], 1, 31)
	if err != nil {
		return time.Time{}, fmt.Errorf("day-of-month: %w", err)
	}
	months, err := parseCronField(fields[3], 1, 12)
	if err != nil {
		return time.Time{}, fmt.Errorf("month: %w", err)
	}
	dows, err := parseCronField(fields[4], 0, 6)
	if err != nil {
		return time.Time{}, fmt.Errorf("day-of-week: %w", err)
	}

	cand := from.Truncate(time.Minute).Add(time.Minute)
	limit := cand.Add(366 * 24 * time.Hour)
	for !cand.After(limit) {
		if !months[int(cand.Month())] {
			cand = time.Date(cand.Year(), cand.Month()+1, 1, 0, 0, 0, 0, cand.Location())
			continue
		}
		if !doms[cand.Day()] || !dows[int(cand.Weekday())] {
			cand = time.Date(cand.Year(), cand.Month(), cand.Day()+1, 0, 0, 0, 0, cand.Location())
			continue
		}
		if !hours[cand.Hour()] {
			cand = cand.Truncate(time.Hour).Add(time.Hour)
			continue
		}
		if !mins[cand.Minute()] {
			cand = cand.Add(time.Minute)
			continue
		}
		return cand, nil
	}
	return time.Time{}, fmt.Errorf("no matching time within 1 year for %q", expr)
}

func parseCronField(field string, minVal, maxVal int) (map[int]bool, error) {
	out := make(map[int]bool)
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty token")
		}
		step := 1
		if idx := strings.Index(part, "/"); idx >= 0 {
			s, err := strconv.Atoi(part[idx+1:])
			if err != nil || s <= 0 {
				return nil, fmt.Errorf("invalid step in %q", part)
			}
			step = s
			part = part[:idx]
		}
		start, end := minVal, maxVal
		if part != "*" {
			if idx := strings.Index(part, "-"); idx >= 0 {
				a, err1 := strconv.Atoi(part[:idx])
				b, err2 := strconv.Atoi(part[idx+1:])
				if err1 != nil || err2 != nil || a < minVal || b > maxVal || a > b {
					return nil, fmt.Errorf("invalid range %q", part)
				}
				start, end = a, b
			} else {
				v, err := strconv.Atoi(part)
				if err != nil || v < minVal || v > maxVal {
					return nil, fmt.Errorf("invalid value %q", part)
				}
				start, end = v, v
				if step > 1 {
					end = maxVal
				}
			}
		}
		for v := start; v <= end; v += step {
			out[v] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty field %q", field)
	}
	return out, nil
}

func (s *Supervisor) startScheduler() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case now := <-ticker.C:
				s.runDueCrons(s.ctx, now)
			}
		}
	}()
}

func (s *Supervisor) runDueCrons(ctx context.Context, now time.Time) {
	jobs, err := s.Store.ListDueCronJobs(ctx, now.UnixMilli())
	if err != nil {
		return
	}
	for _, job := range jobs {
		next, err := NextCronTime(job.Schedule, now)
		if err != nil {
			continue
		}
		tid := ""
		if !job.NewThread {
			tid = job.ThreadID
		}
		run, _, err := s.Submit(ctx, store.Run{
			BotID:    job.BotID,
			ThreadID: tid,
			Prompt:   job.Prompt,
		})
		if err != nil {
			continue
		}
		_ = s.Store.RecordCronRun(ctx, job.ID, run.ThreadID, next.UnixMilli())
	}
}
