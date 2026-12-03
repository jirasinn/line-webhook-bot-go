package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

type fakePusher struct {
	gotTo   string
	gotMsgs []any
	err     error
}

func (f *fakePusher) Push(_ context.Context, to string, messages ...any) error {
	f.gotTo = to
	f.gotMsgs = messages
	return f.err
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestHandlerPushSuccessAndAuth(t *testing.T) {
	fp := &fakePusher{}
	h := NewHandler(fp, "U_DEFAULT_123", "secret-key", discardLogger())

	payload := Request{
		Event:       "POSITION_CLOSED",
		Title:       "ปิดไม้ R1 LONG (TAKE_PROFIT)",
		Description: "R1 · ทะลุ $3,650",
		Color:       "good",
		Fields:      []line.AlertField{{Name: "ผลลัพธ์", Value: "+1.99R (+฿19.89)"}},
	}
	raw, _ := json.Marshal(payload)

	// Missing X-Notify-Key -> 401
	reqUnauth := httptest.NewRequest(http.MethodPost, "/api/notify", bytes.NewReader(raw))
	rrUnauth := httptest.NewRecorder()
	h.ServeHTTP(rrUnauth, reqUnauth)
	if rrUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rrUnauth.Code)
	}

	// Valid X-Notify-Key -> 200 & pushes FlexMessage to default user
	reqOK := httptest.NewRequest(http.MethodPost, "/api/notify", bytes.NewReader(raw))
	reqOK.Header.Set("X-Notify-Key", "secret-key")
	rrOK := httptest.NewRecorder()
	h.ServeHTTP(rrOK, reqOK)
	if rrOK.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rrOK.Code, rrOK.Body.String())
	}
	if fp.gotTo != "U_DEFAULT_123" {
		t.Fatalf("expected target U_DEFAULT_123, got %q", fp.gotTo)
	}
	if len(fp.gotMsgs) != 1 {
		t.Fatalf("expected 1 flex message, got %d", len(fp.gotMsgs))
	}
	fm, ok := fp.gotMsgs[0].(line.FlexMessage)
	if !ok || fm.Type != "flex" {
		t.Fatalf("expected line.FlexMessage, got %#v", fp.gotMsgs[0])
	}
}

func TestHandlerFailClosedWhenAPIKeyEmpty(t *testing.T) {
	fp := &fakePusher{}
	h := NewHandler(fp, "U_DEFAULT_123", "", discardLogger())

	raw := []byte(`{"title":"Should Be Blocked"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/notify", bytes.NewReader(raw))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 fail-closed when apiKey is empty, got %d: %s", rr.Code, rr.Body.String())
	}
	if fp.gotTo != "" {
		t.Fatalf("expected pusher NOT to be called, got target %q", fp.gotTo)
	}
}

func TestHandlerOverrideUserAndUpstreamFailure(t *testing.T) {
	fp := &fakePusher{err: errors.New("line 400")}
	h := NewHandler(fp, "", "internal-secret", discardLogger())

	raw := []byte(`{"toUserId":"U_OVERRIDE","title":"Alert"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/notify", bytes.NewReader(raw))
	req.Header.Set("X-Notify-Key", "internal-secret")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream failure, got %d", rr.Code)
	}
	if fp.gotTo != "U_OVERRIDE" {
		t.Fatalf("expected override user U_OVERRIDE, got %q", fp.gotTo)
	}
}

func TestHandlerValidationErrors(t *testing.T) {
	h := NewHandler(&fakePusher{}, "", "secret", discardLogger())

	// Method not allowed
	reqGet := httptest.NewRequest(http.MethodGet, "/api/notify", nil)
	rrGet := httptest.NewRecorder()
	h.ServeHTTP(rrGet, reqGet)
	if rrGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rrGet.Code)
	}

	cases := []struct {
		name string
		body string
	}{
		{"invalid json", `{not-json`},
		{"missing target", `{"title":"Hello"}`},
		{"missing title", `{"toUserId":"U123"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/notify", bytes.NewReader([]byte(tc.body)))
			req.Header.Set("X-Notify-Key", "secret")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestClientPushHitsLINEPushEndpoint(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := line.NewClient("test-token")
	c.BaseURL = srv.URL
	if err := c.Push(context.Background(), "U999", line.NewTextMessage("hello")); err != nil {
		t.Fatalf("Push failed: %v", err)
	}
	if gotPath != "/v2/bot/message/push" {
		t.Fatalf("expected /v2/bot/message/push, got %s", gotPath)
	}
	if gotAuth != "Bearer test-token" {
		t.Fatalf("unexpected Authorization header: %s", gotAuth)
	}
	if gotBody["to"] != "U999" {
		t.Fatalf("expected to=U999, got %#v", gotBody["to"])
	}
}
