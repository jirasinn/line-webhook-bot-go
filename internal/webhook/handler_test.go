package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/bot"
	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

const secret = "unit-test-secret"

// fakeLINE records calls to the reply endpoint, standing in for api.line.me.
type fakeLINE struct {
	mu    sync.Mutex
	calls []map[string]any
	auths []string
}

func (f *fakeLINE) handler(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	f.mu.Lock()
	f.calls = append(f.calls, m)
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	f.mu.Unlock()
	_, _ = w.Write([]byte(`{}`))
}

func (f *fakeLINE) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// newFixture wires the REAL bot + REAL LINE client to a fake LINE server.
func newFixture(t *testing.T) (*Handler, *fakeLINE) {
	t.Helper()
	fl := &fakeLINE{}
	srv := httptest.NewServer(http.HandlerFunc(fl.handler))
	t.Cleanup(srv.Close)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := line.NewClient("access-token")
	client.BaseURL = srv.URL

	b := bot.New(client, bot.NewMemoryDeduper(time.Hour), bot.NewMemoryStore(),
		bot.Config{CardButtonURL: "https://example.com"}, log)
	return NewHandler(secret, b, log), fl
}

func post(h http.Handler, body, signature string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	if signature != "" {
		req.Header.Set(line.SignatureHeader, signature)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func signed(h http.Handler, body string) *httptest.ResponseRecorder {
	return post(h, body, line.Sign(secret, []byte(body)))
}

const textBody = `{"destination":"Uxxx","events":[{"type":"message","webhookEventId":"evt-1","replyToken":"rt-1","source":{"type":"user","userId":"U1"},"message":{"id":"1","type":"text","text":"hello"}}]}`

func TestHandler_ValidSignatureReplies(t *testing.T) {
	h, fl := newFixture(t)

	rec := signed(h, textBody)
	h.Wait() // background processing finished

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if fl.count() != 1 {
		t.Fatalf("LINE reply calls = %d, want 1", fl.count())
	}
	if fl.calls[0]["replyToken"] != "rt-1" {
		t.Errorf("replyToken = %v", fl.calls[0]["replyToken"])
	}
	if fl.auths[0] != "Bearer access-token" {
		t.Errorf("Authorization = %q", fl.auths[0])
	}
}

func TestHandler_BadSignatureIs401AndNothingProcessed(t *testing.T) {
	h, fl := newFixture(t)

	for name, sig := range map[string]string{
		"wrong":   line.Sign("not-the-secret", []byte(textBody)),
		"missing": "",
		"garbage": "!!!",
	} {
		t.Run(name, func(t *testing.T) {
			rec := post(h, textBody, sig)
			h.Wait()
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
		})
	}
	if fl.count() != 0 {
		t.Fatalf("LINE reply calls = %d, want 0", fl.count())
	}
}

func TestHandler_TamperedBodyRejected(t *testing.T) {
	h, fl := newFixture(t)

	sig := line.Sign(secret, []byte(textBody))
	tampered := strings.Replace(textBody, "hello", "HELLO", 1)

	rec := post(h, tampered, sig)
	h.Wait()

	if rec.Code != http.StatusUnauthorized || fl.count() != 0 {
		t.Fatalf("status = %d, calls = %d; want 401 and 0", rec.Code, fl.count())
	}
}

func TestHandler_VerifyRequestWithEmptyEventsIs200(t *testing.T) {
	h, fl := newFixture(t)

	rec := signed(h, `{"destination":"Uxxx","events":[]}`)
	h.Wait()

	if rec.Code != http.StatusOK || fl.count() != 0 {
		t.Fatalf("status = %d, calls = %d; want 200 and 0", rec.Code, fl.count())
	}
}

func TestHandler_RedeliveryRepliedOnce(t *testing.T) {
	h, fl := newFixture(t)

	signed(h, textBody)
	h.Wait()
	signed(h, textBody) // LINE sends the same webhookEventId again
	h.Wait()

	if fl.count() != 1 {
		t.Fatalf("LINE reply calls = %d, want 1", fl.count())
	}
}

func TestHandler_CardKeywordSendsFlex(t *testing.T) {
	h, fl := newFixture(t)

	body := strings.Replace(textBody, `"text":"hello"`, `"text":"card"`, 1)
	body = strings.Replace(body, "evt-1", "evt-card", 1)
	signed(h, body)
	h.Wait()

	if fl.count() != 1 {
		t.Fatalf("LINE reply calls = %d, want 1", fl.count())
	}
	msgs := fl.calls[0]["messages"].([]any)
	first := msgs[0].(map[string]any)
	if first["type"] != "flex" {
		t.Fatalf("message type = %v, want flex", first["type"])
	}
	if first["altText"] == "" {
		t.Error("flex message must have altText")
	}
}

func TestHandler_InvalidJSONWithValidSignatureIs400(t *testing.T) {
	h, _ := newFixture(t)

	rec := signed(h, `{not json`)
	h.Wait()

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandler_MethodNotAllowed(t *testing.T) {
	h, _ := newFixture(t)

	req := httptest.NewRequest(http.MethodGet, "/webhook", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestHandler_OversizedBodyIs413(t *testing.T) {
	h, fl := newFixture(t)

	big := bytes.Repeat([]byte("a"), maxBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(big))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge || fl.count() != 0 {
		t.Fatalf("status = %d, calls = %d; want 413 and 0", rec.Code, fl.count())
	}
}

type panicEvents struct{}

func (panicEvents) HandleEvents(context.Context, []line.Event) { panic("boom") }

func TestHandler_PanicInBackgroundDoesNotCrash(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(secret, panicEvents{}, log)

	rec := signed(h, textBody)
	h.Wait() // would crash the test binary if the panic were not recovered

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}
