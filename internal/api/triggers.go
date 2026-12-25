package api

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/simonbalfe/clankr/internal/actor"
	"github.com/simonbalfe/clankr/internal/store"
)

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListWebhooksByBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	botID := r.PathValue("id")
	if _, err := s.Store.GetBot(r.Context(), botID); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	var in struct {
		Name           string `json:"name"`
		PromptTemplate string `json:"prompt_template"`
		NewThread      *bool  `json:"new_thread"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	newThread := true
	if in.NewThread != nil {
		newThread = *in.NewThread
	}
	created, err := s.Store.CreateWebhook(r.Context(), store.Webhook{
		BotID:          botID,
		Name:           strings.TrimSpace(in.Name),
		PromptTemplate: strings.TrimSpace(in.PromptTemplate),
		NewThread:      newThread,
		Enabled:        true,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"webhook": created,
		"secret":  created.Secret,
		"path":    "/api/webhooks/" + created.ID,
	})
}

func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled        *bool   `json:"enabled"`
		PromptTemplate *string `json:"prompt_template"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	updated, err := s.Store.UpdateWebhook(r.Context(), r.PathValue("id"), in.Enabled, in.PromptTemplate)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteWebhook(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func renderWebhookPrompt(tmpl, payload string) string {
	payload = strings.TrimSpace(payload)
	if payload == "" {
		payload = "{}"
	}
	if strings.Contains(tmpl, "{{payload}}") {
		return strings.ReplaceAll(tmpl, "{{payload}}", payload)
	}
	return strings.TrimSpace(tmpl) + "\n\nWebhook payload:\n" + payload
}

func (s *Server) handleFireWebhook(w http.ResponseWriter, r *http.Request) {
	wh, err := s.Store.GetWebhook(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("webhook not found"))
		return
	}
	if !wh.Enabled {
		writeErr(w, http.StatusForbidden, fmt.Errorf("webhook is disabled"))
		return
	}
	got := strings.TrimSpace(r.Header.Get("X-Webhook-Secret"))
	if got == "" {
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			got = strings.TrimSpace(authz[7:])
		}
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(wh.Secret)) != 1 {
		writeErr(w, http.StatusUnauthorized, fmt.Errorf("invalid webhook secret"))
		return
	}
	rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	prompt := renderWebhookPrompt(wh.PromptTemplate, string(rawBody))
	tid := ""
	if !wh.NewThread {
		tid = wh.ThreadID
	}
	run, _, err := s.Sup.Submit(r.Context(), store.Run{
		BotID:    wh.BotID,
		ThreadID: tid,
		Prompt:   prompt,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_ = s.Store.RecordWebhookFire(r.Context(), wh.ID, run.ThreadID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"request_id": run.RequestID,
		"thread_id":  run.ThreadID,
		"status":     run.Status,
	})
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	wh, err := s.Store.GetWebhook(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("webhook not found"))
		return
	}
	rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	payload := strings.TrimSpace(string(rawBody))
	if payload == "" {
		payload = `{"event":"test","source":"clankr_ui"}`
	}
	prompt := renderWebhookPrompt(wh.PromptTemplate, payload)
	tid := ""
	if !wh.NewThread {
		tid = wh.ThreadID
	}
	run, _, err := s.Sup.Submit(r.Context(), store.Run{
		BotID:    wh.BotID,
		ThreadID: tid,
		Prompt:   prompt,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_ = s.Store.RecordWebhookFire(r.Context(), wh.ID, run.ThreadID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"request_id": run.RequestID,
		"thread_id":  run.ThreadID,
		"status":     run.Status,
	})
}

func (s *Server) handleListCrons(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListCronJobsByBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateCron(w http.ResponseWriter, r *http.Request) {
	botID := r.PathValue("id")
	if _, err := s.Store.GetBot(r.Context(), botID); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	var in struct {
		Name      string `json:"name"`
		Schedule  string `json:"schedule"`
		Prompt    string `json:"prompt"`
		NewThread *bool  `json:"new_thread"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Prompt) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("name and prompt are required"))
		return
	}
	next, err := actor.NextCronTime(in.Schedule, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	newThread := true
	if in.NewThread != nil {
		newThread = *in.NewThread
	}
	created, err := s.Store.CreateCronJob(r.Context(), store.CronJob{
		BotID:     botID,
		Name:      strings.TrimSpace(in.Name),
		Schedule:  strings.TrimSpace(in.Schedule),
		Prompt:    strings.TrimSpace(in.Prompt),
		NewThread: newThread,
		Enabled:   true,
		NextRunAt: next.UnixMilli(),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateCron(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled  *bool   `json:"enabled"`
		Schedule *string `json:"schedule"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var nextMS *int64
	if in.Schedule != nil {
		next, err := actor.NextCronTime(*in.Schedule, time.Now())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		v := next.UnixMilli()
		nextMS = &v
	} else if in.Enabled != nil && *in.Enabled {
		existing, err := s.Store.GetCronJob(r.Context(), r.PathValue("id"))
		if err == nil {
			if next, err := actor.NextCronTime(existing.Schedule, time.Now()); err == nil {
				v := next.UnixMilli()
				nextMS = &v
			}
		}
	}
	updated, err := s.Store.UpdateCronJob(r.Context(), r.PathValue("id"), in.Enabled, in.Schedule, nextMS)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteCron(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteCronJob(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRunCronNow(w http.ResponseWriter, r *http.Request) {
	job, err := s.Store.GetCronJob(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	tid := ""
	if !job.NewThread {
		tid = job.ThreadID
	}
	run, _, err := s.Sup.Submit(r.Context(), store.Run{
		BotID:    job.BotID,
		ThreadID: tid,
		Prompt:   job.Prompt,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	next, err := actor.NextCronTime(job.Schedule, time.Now())
	nextMS := job.NextRunAt
	if err == nil {
		nextMS = next.UnixMilli()
	}
	_ = s.Store.RecordCronRun(r.Context(), job.ID, run.ThreadID, nextMS)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"request_id": run.RequestID,
		"thread_id":  run.ThreadID,
		"status":     run.Status,
	})
}
