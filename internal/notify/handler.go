// Package notify exposes an internal HTTP endpoint (/api/notify) so upstream
// services (such as gold-quant-terminal) can push rich LINE Flex Message cards
// without holding LINE Channel Access Tokens in their own database.
package notify

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

const maxNotifyBodyBytes = 1 << 20 // 1 MiB

// Pusher delivers proactive messages to a LINE target. *line.Client satisfies it.
type Pusher interface {
	Push(ctx context.Context, to string, messages ...any) error
}

// Request is the JSON payload accepted by POST /api/notify.
type Request struct {
	ToUserID    string            `json:"toUserId,omitempty"`
	Event       string            `json:"event,omitempty"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Color       string            `json:"color,omitempty"`
	Fields      []line.AlertField `json:"fields,omitempty"`
}

// Handler serves POST /api/notify.
type Handler struct {
	pusher        Pusher
	defaultUserID string
	apiKey        string
	log           *slog.Logger
}

// NewHandler creates a push notification handler.
// Fail-closed: apiKey is REQUIRED; if apiKey is empty every request is rejected
// with 503 Service Unavailable so /api/notify can never be accidentally exposed open.
func NewHandler(pusher Pusher, defaultUserID, apiKey string, log *slog.Logger) *Handler {
	return &Handler{
		pusher:        pusher,
		defaultUserID: strings.TrimSpace(defaultUserID),
		apiKey:        strings.TrimSpace(apiKey),
		log:           log,
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}

	if h.apiKey == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "notify endpoint disabled: NOTIFY_API_KEY not configured"})
		return
	}

	provided := strings.TrimSpace(r.Header.Get("X-Notify-Key"))
	if subtle.ConstantTimeCompare([]byte(provided), []byte(h.apiKey)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid or missing X-Notify-Key"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxNotifyBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "request body too large"})
		return
	}

	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
		return
	}

	target := strings.TrimSpace(req.ToUserID)
	if target == "" {
		target = h.defaultUserID
	}
	if target == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing toUserId (and LINE_DEFAULT_USER_ID is not set)"})
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "title is required"})
		return
	}

	card := line.NewAlertCard(line.AlertCard{
		Event:       req.Event,
		Title:       req.Title,
		Description: req.Description,
		Color:       req.Color,
		Fields:      req.Fields,
	})

	if err := h.pusher.Push(r.Context(), target, card); err != nil {
		h.log.Error("line push failed", "event", req.Event, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "LINE Push API rejected request"})
		return
	}

	h.log.Info("line alert pushed", "event", req.Event)
	writeJSON(w, http.StatusOK, map[string]any{"sent": true, "channel": "line_flex"})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
