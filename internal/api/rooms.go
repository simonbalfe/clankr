package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request) {
	rooms, err := s.Store.ListRooms(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, rooms)
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string   `json:"name"`
		MemberIDs []string `json:"member_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := strings.TrimSpace(strings.TrimPrefix(in.Name, "#"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("room name is required"))
		return
	}
	room, err := s.Store.CreateRoom(r.Context(), name, in.MemberIDs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, room)
}

func (s *Server) handleDeleteRoom(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteRoom(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAddRoomMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BotID string `json:"bot_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.BotID) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("bot_id is required"))
		return
	}
	room, err := s.Store.AddRoomMember(r.Context(), r.PathValue("id"), strings.TrimSpace(in.BotID))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, room)
}

func (s *Server) handleRemoveRoomMember(w http.ResponseWriter, r *http.Request) {
	room, err := s.Store.RemoveRoomMember(r.Context(), r.PathValue("id"), r.PathValue("botId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, room)
}

func (s *Server) handleListRoomMessages(w http.ResponseWriter, r *http.Request) {
	msgs, err := s.Store.ListRoomMessages(r.Context(), r.PathValue("id"), 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

func (s *Server) handlePostRoomMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("content is required"))
		return
	}
	msg, err := s.Sup.PostRoomMessage(r.Context(), r.PathValue("id"), content)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusAccepted, msg)
}
