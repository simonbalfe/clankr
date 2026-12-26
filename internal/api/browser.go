package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) handleBrowserFrame(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.Browser == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("browser provider is not configured"))
		return
	}
	vw, _ := strconv.Atoi(r.URL.Query().Get("w"))
	vh, _ := strconv.Atoi(r.URL.Query().Get("h"))
	frame, err := s.Sup.Browser.Screenshot(r.Context(), r.PathValue("id"), vw, vh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

func (s *Server) handleBrowserNavigate(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.Browser == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("browser provider is not configured"))
		return
	}
	var in struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u := strings.TrimSpace(in.URL)
	if u == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("url is required"))
		return
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
	if _, err := s.Sup.Browser.Open(r.Context(), r.PathValue("id"), u); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	frame, err := s.Sup.Browser.Screenshot(r.Context(), r.PathValue("id"), in.Width, in.Height)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

func (s *Server) handleBrowserClick(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.Browser == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("browser provider is not configured"))
		return
	}
	var in struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	frame, err := s.Sup.Browser.MouseClick(r.Context(), r.PathValue("id"), in.X, in.Y, in.Width, in.Height)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

func (s *Server) handleBrowserInput(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.Browser == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("browser provider is not configured"))
		return
	}
	var in struct {
		Text   string `json:"text"`
		Key    string `json:"key"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	frame, err := s.Sup.Browser.KeyInput(r.Context(), r.PathValue("id"), in.Text, in.Key, in.Width, in.Height)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

func (s *Server) handleBrowserScroll(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.Browser == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("browser provider is not configured"))
		return
	}
	var in struct {
		DeltaY int `json:"delta_y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	frame, err := s.Sup.Browser.Scroll(r.Context(), r.PathValue("id"), in.DeltaY, in.Width, in.Height)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

func (s *Server) handleSandboxExec(w http.ResponseWriter, r *http.Request) {
	if s.Sup == nil || s.Sup.Sandbox == nil {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("sandbox provider is not configured"))
		return
	}
	var in struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	res, err := s.Sup.Sandbox.Exec(r.Context(), bot.ID, bot.Workdir, in.Command, 30*time.Second)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
