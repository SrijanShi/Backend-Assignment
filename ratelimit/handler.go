package ratelimit

import (
	"encoding/json"
	"net/http"

	"source-asia/httputil"
)

type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

type requestBody struct {
	UserID  string          `json:"user_id"`
	Payload json.RawMessage `json:"payload"`
}

func (h *Handler) HandleRequest(w http.ResponseWriter, r *http.Request) {
	var body requestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if body.UserID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "user_id is required and must be non-empty")
		return
	}
	if len(body.Payload) == 0 || string(body.Payload) == "null" {
		httputil.WriteError(w, http.StatusBadRequest, "payload is required")
		return
	}

	if accepted := h.store.Record(body.UserID); accepted {
		httputil.WriteJSON(w, http.StatusCreated, map[string]string{
			"status":  "accepted",
			"user_id": body.UserID,
		})
	} else {
		httputil.WriteJSON(w, http.StatusTooManyRequests, map[string]string{
			"error":   "rate limit exceeded: maximum 5 requests per minute",
			"user_id": body.UserID,
		})
	}
}

func (h *Handler) HandleStats(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"users": h.store.Stats(),
	})
}
