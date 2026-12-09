// Package webhook is the HTTP entry point LINE calls.
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

const (
	// maxBodyBytes protects us from huge request bodies. Real webhook bodies are small.
	maxBodyBytes = 1 << 20 // 1 MiB

	// processTimeout bounds the background work for one webhook call (covers /kill flatten).
	processTimeout = 45 * time.Second
)

// EventHandler processes events after the webhook has been accepted.
// *bot.Bot satisfies it.
type EventHandler interface {
	HandleEvents(ctx context.Context, events []line.Event)
}

// Handler is the http.Handler for POST /webhook.
type Handler struct {
	channelSecret string
	events        EventHandler
	log           *slog.Logger
	wg            sync.WaitGroup // tracks background jobs so shutdown can wait for them
}

// NewHandler creates the webhook handler.
func NewHandler(channelSecret string, events EventHandler, log *slog.Logger) *Handler {
	return &Handler{channelSecret: channelSecret, events: events, log: log}
}

// Wait blocks until all background processing has finished.
// Call it after http.Server.Shutdown so in-flight replies are not cut off.
func (h *Handler) Wait() { h.wg.Wait() }

// ServeHTTP implements http.Handler.
//
// Order matters:
//  1. read the RAW body (size-limited)
//  2. verify the signature on those raw bytes
//  3. only then parse JSON
//  4. answer 200 right away, process events in the background
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}

	if !line.VerifySignature(h.channelSecret, body, r.Header.Get(line.SignatureHeader)) {
		// Do not say why it failed; do not process anything.
		h.log.Warn("webhook rejected: bad signature")
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	var req line.WebhookRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	// The "Verify" button in the LINE console sends an empty events list.
	// It is a valid request: just answer 200.
	if len(req.Events) > 0 {
		h.dispatch(r.Context(), req.Events)
	}
	w.WriteHeader(http.StatusOK)
}

// dispatch processes events in a goroutine so we can reply 200 to LINE quickly.
// The background context is detached from the request (the request ends as soon
// as we return) but keeps its values and gets its own timeout.
func (h *Handler) dispatch(reqCtx context.Context, events []line.Event) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), processTimeout)

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer cancel()
		defer func() {
			// A panic in one job must not crash the whole server.
			if rec := recover(); rec != nil {
				h.log.Error("panic while handling events", "panic", rec)
			}
		}()
		h.events.HandleEvents(ctx, events)
	}()
}
