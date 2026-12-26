package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"github.com/simonbalfe/clankr/internal/store"
)

type sessionSummary struct {
	RequestID   string `json:"request_id"`
	BotID       string `json:"bot_id"`
	BotName     string `json:"bot_name"`
	BotRepo     string `json:"bot_repo"`
	ThreadID    string `json:"thread_id"`
	Prompt      string `json:"prompt"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	FinalAnswer string `json:"final_answer,omitempty"`
	TaskCount   int    `json:"task_count"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

type sessionTaskDetail struct {
	store.ToolTask
	ACPEvents []store.ACPEvent `json:"acp_events,omitempty"`
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	bots, err := s.Store.ListBots(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var out []sessionSummary
	for _, b := range bots {
		runs, err := s.Store.ListBotRuns(r.Context(), b.ID)
		if err != nil {
			continue
		}
		for i, run := range runs {
			if i >= 20 {
				break
			}
			tasks, _ := s.Store.ListRunToolTasks(r.Context(), run.RequestID)
			out = append(out, sessionSummary{
				RequestID:   run.RequestID,
				BotID:       b.ID,
				BotName:     b.Name,
				BotRepo:     b.Repo,
				ThreadID:    run.ThreadID,
				Prompt:      run.Prompt,
				Status:      run.Status,
				Error:       run.Error,
				FinalAnswer: run.FinalAnswer,
				TaskCount:   len(tasks),
				CreatedAt:   run.CreatedAt,
				UpdatedAt:   run.UpdatedAt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if len(out) > 60 {
		out = out[:60]
	}
	if out == nil {
		out = []sessionSummary{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	run, err := s.Store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	bot, _ := s.Store.GetBot(r.Context(), run.BotID)
	tasks, err := s.Store.ListRunToolTasks(r.Context(), run.RequestID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	details := make([]sessionTaskDetail, 0, len(tasks))
	for _, t := range tasks {
		evts, _ := s.Store.ListACPEvents(r.Context(), t.ID)
		details = append(details, sessionTaskDetail{
			ToolTask:  t,
			ACPEvents: evts,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":   run,
		"bot":   bot,
		"tasks": details,
	})
}

func (s *Server) handleClearStaleSessions(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.Store.ClearStaleRuns(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

func (s *Server) handleCancelSession(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("supervisor unavailable"))
		return
	}
	cancelled, err := s.Sup.CancelRun(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": cancelled})
}

func (s *Server) handleSteerSession(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("supervisor unavailable"))
		return
	}
	var in struct {
		Message   string `json:"message"`
		Interrupt bool   `json:"interrupt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	run, err := s.Sup.SteerRun(r.Context(), r.PathValue("id"), in.Message, in.Interrupt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleSessionPermission(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("supervisor unavailable"))
		return
	}
	var in struct {
		PermissionID string `json:"permission_id"`
		OptionID     string `json:"option_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ok := s.Sup.ResolvePermission(in.PermissionID, in.OptionID)
	writeJSON(w, http.StatusOK, map[string]any{"resolved": ok})
}
