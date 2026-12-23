package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/example/liveshift/internal/store"
)

// Handler defines the HTTP handlers for the API.
type Handler struct {
	store *store.Store
}

// NewHandler creates a new Handler with the given store.
func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

// RegisterRoutes registers all HTTP routes.
func RegisterRoutes(r chi.Router, h *Handler) {
	r.Post("/canales", h.CreateChannel)
	r.Post("/canales/{id}/miembros", h.JoinChannel)
	r.Post("/canales/{id}/mensajes", h.PostMessage)
	r.Post("/mensajes/{id}/reacciones", h.AddReaction)
	r.Get("/canales/{id}/mensajes", h.GetMessages)
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

// CreateChannel handles POST /canales
// Summary: Create a new channel
func (h *Handler) CreateChannel(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		name = "default-channel"
	}
	id, err := h.store.CreateChannel(r.Context(), name)
	if err != nil {
		log.Printf("error creating channel: %v", err)
		http.Error(w, "failed to create channel", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int{"channel_id": id})
}

// JoinChannel handles POST /canales/{id}/miembros
// Summary: Join a channel
func (h *Handler) JoinChannel(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	channelID, err := strconv.Atoi(id)
	if err != nil {
		http.Error(w, "invalid channel ID", http.StatusBadRequest)
		return
	}
	userID := 1 // default user for simplicity
	err = h.store.JoinChannel(r.Context(), channelID, userID, "member")
	if err != nil {
		log.Printf("error joining channel: %v", err)
		http.Error(w, "failed to join channel", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"joined": true})
}

// PostMessage handles POST /canales/{id}/mensajes
// Summary: Post a message
func (h *Handler) PostMessage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	channelID, err := strconv.Atoi(id)
	if err != nil {
		http.Error(w, "invalid channel ID", http.StatusBadRequest)
		return
	}
	var input struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	msgID, err := h.store.PostMessage(r.Context(), channelID, 1, input.Content)
	if err != nil {
		log.Printf("error posting message: %v", err)
		http.Error(w, "failed to post message", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int{"message_id": msgID})
}

// AddReaction handles POST /mensajes/{id}/reacciones
// Summary: Add a reaction
func (h *Handler) AddReaction(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	messageID, err := strconv.Atoi(id)
	if err != nil {
		http.Error(w, "invalid message ID", http.StatusBadRequest)
		return
	}
	var input struct {
		Emoji string `json:"emoji"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	err = h.store.AddReaction(r.Context(), messageID, 1, input.Emoji)
	if err != nil {
		log.Printf("error adding reaction: %v", err)
		http.Error(w, "failed to add reaction", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"reacted": true})
}

// GetMessages handles GET /canales/{id}/mensajes
// Summary: List messages paginated
func (h *Handler) GetMessages(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	channelID, err := strconv.Atoi(id)
	if err != nil {
		http.Error(w, "invalid channel ID", http.StatusBadRequest)
		return
	}
	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		limit, err = strconv.Atoi(l)
		if err != nil || limit <= 0 {
			limit = 10
		}
	}
	// Cursor-based: usamos el parámetro cursor como created_at anterior
	cursor := time.Time{}
	if c := r.URL.Query().Get("cursor"); c != "" {
		// Parse simple timestamp - in production would use proper parsing
		// For now, we just default to empty (latest messages)
	}
	messages, err := h.store.GetMessagesByChannel(r.Context(), channelID, limit, cursor)
	if err != nil {
		log.Printf("error getting messages: %v", err)
		http.Error(w, "failed to get messages", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, messages)
}