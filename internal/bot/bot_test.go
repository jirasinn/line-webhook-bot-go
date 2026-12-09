package bot

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

type fakeReplier struct {
	tokens   []string
	messages [][]any
	err      error
}

func (f *fakeReplier) Reply(_ context.Context, token string, msgs ...any) error {
	f.tokens = append(f.tokens, token)
	f.messages = append(f.messages, msgs)
	return f.err
}

type failingStore struct{}

func (failingStore) SaveMessage(context.Context, MessageRecord) error {
	return errors.New("db down")
}

type failingDeduper struct{}

func (failingDeduper) FirstTime(context.Context, string) (bool, error) {
	return false, errors.New("redis down")
}

func TestBot_DedupeFailureFailsOpen(t *testing.T) {
	r := &fakeReplier{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := New(r, failingDeduper{}, NewMemoryStore(), Config{}, log)

	b.HandleEvents(context.Background(), []line.Event{textEvent("e1", "rt", "hi")})

	if len(r.messages) != 1 {
		t.Fatalf("replies = %d, want 1 (fail open when dedupe is unavailable)", len(r.messages))
	}
}

func newTestBot(r Replier, s Store) *Bot {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(r, NewMemoryDeduper(time.Hour), s, Config{CardButtonURL: "https://example.com"}, log)
}

func textEvent(id, token, text string) line.Event {
	return line.Event{
		Type:           "message",
		WebhookEventID: id,
		ReplyToken:     token,
		Source:         line.Source{Type: "user", UserID: "U1"},
		Message:        &line.Message{ID: "m1", Type: "text", Text: text},
	}
}

func TestBot_UnknownTextRepliesWithHelpfulHint(t *testing.T) {
	r := &fakeReplier{}
	store := NewMemoryStore()
	b := newTestBot(r, store)

	b.HandleEvents(context.Background(), []line.Event{textEvent("e1", "rt1", "hello")})

	if len(r.messages) != 1 {
		t.Fatalf("replies = %d, want 1", len(r.messages))
	}
	got, ok := r.messages[0][0].(line.TextMessage)
	if !ok || !strings.Contains(got.Text, "พอร์ต") {
		t.Fatalf("reply = %#v, want Thai command hint", r.messages[0][0])
	}
	if r.tokens[0] != "rt1" {
		t.Errorf("reply token = %q", r.tokens[0])
	}
	if saved := store.Messages(); len(saved) != 1 || saved[0].UserID != "U1" || saved[0].Text != "hello" {
		t.Errorf("saved = %#v", saved)
	}
}

func TestBot_HelpKeywordsReplyWithFlexMenu(t *testing.T) {
	for _, kw := range []string{"help", "  คำสั่ง ", "เมนู"} {
		t.Run(kw, func(t *testing.T) {
			r := &fakeReplier{}
			b := newTestBot(r, NewMemoryStore())
			b.HandleEvents(context.Background(), []line.Event{textEvent("e-"+kw, "rt", kw)})

			if len(r.messages) != 1 {
				t.Fatalf("replies = %d", len(r.messages))
			}
			flex, ok := r.messages[0][0].(line.FlexMessage)
			if !ok || flex.Type != "flex" {
				t.Fatalf("reply = %#v, want FlexMessage", r.messages[0][0])
			}
		})
	}
}

func TestBot_DuplicateEventRepliedOnce(t *testing.T) {
	r := &fakeReplier{}
	b := newTestBot(r, NewMemoryStore())
	ev := textEvent("same-id", "rt", "hi")

	b.HandleEvents(context.Background(), []line.Event{ev, ev})

	if len(r.messages) != 1 {
		t.Fatalf("replies = %d, want 1", len(r.messages))
	}
}

func TestBot_IgnoresNonTextEvents(t *testing.T) {
	r := &fakeReplier{}
	b := newTestBot(r, NewMemoryStore())

	events := []line.Event{
		{Type: "follow", WebhookEventID: "f1", ReplyToken: "rt"},
		{Type: "message", WebhookEventID: "m1", ReplyToken: "rt", Message: &line.Message{Type: "image"}},
		{Type: "message", WebhookEventID: "m2", ReplyToken: "rt", Message: nil},
	}
	b.HandleEvents(context.Background(), events)

	if len(r.messages) != 0 {
		t.Fatalf("replies = %d, want 0", len(r.messages))
	}
}

func TestBot_StoreFailureStillReplies(t *testing.T) {
	r := &fakeReplier{}
	b := newTestBot(r, failingStore{})

	b.HandleEvents(context.Background(), []line.Event{textEvent("e1", "rt", "hi")})

	if len(r.messages) != 1 {
		t.Fatalf("replies = %d, want 1 even when the store fails", len(r.messages))
	}
}

func TestBot_ReplyFailureDoesNotStopOtherEvents(t *testing.T) {
	r := &fakeReplier{err: errors.New("line down")}
	b := newTestBot(r, NewMemoryStore())

	b.HandleEvents(context.Background(), []line.Event{
		textEvent("e1", "rt1", "a"),
		textEvent("e2", "rt2", "b"),
	})

	if len(r.messages) != 2 {
		t.Fatalf("attempted replies = %d, want 2", len(r.messages))
	}
}

func TestBot_EventWithoutIDIsNotDeduped(t *testing.T) {
	r := &fakeReplier{}
	b := newTestBot(r, NewMemoryStore())
	ev := textEvent("", "rt", "hi")

	b.HandleEvents(context.Background(), []line.Event{ev, ev})

	if len(r.messages) != 2 {
		t.Fatalf("replies = %d, want 2 (no id => cannot dedupe)", len(r.messages))
	}
}

type fakeGold struct {
	lastEnabled *bool
	killCalled  bool
	killFlatten bool
	killReason  string
	resetCalled bool
}

func (f *fakeGold) GetPortfolioCard(context.Context) (line.FlexMessage, error) {
	return line.NewAlertCard(line.AlertCard{Event: "PORTFOLIO", Title: "Portfolio OK"}), nil
}

func (f *fakeGold) SetBotEnabled(_ context.Context, enabled bool) (line.FlexMessage, error) {
	f.lastEnabled = &enabled
	return line.NewAlertCard(line.AlertCard{Event: "BOT_CONTROL", Title: "Toggled"}), nil
}

func (f *fakeGold) TriggerKillSwitch(_ context.Context, reason string, flatten bool) (line.FlexMessage, error) {
	f.killCalled = true
	f.killReason = reason
	f.killFlatten = flatten
	return line.NewAlertCard(line.AlertCard{Event: "CIRCUIT_BREAKER", Title: "Killed"}), nil
}

func (f *fakeGold) ResetCircuitBreaker(context.Context) (line.FlexMessage, error) {
	f.resetCalled = true
	return line.NewAlertCard(line.AlertCard{Event: "BOT_CONTROL", Title: "Unlocked"}), nil
}

func TestBot_GoldCommandsAndOwnerGuard(t *testing.T) {
	r := &fakeReplier{}
	fg := &fakeGold{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := New(r, NewMemoryDeduper(time.Hour), NewMemoryStore(), Config{
		Gold:        fg,
		OwnerUserID: "U_OWNER",
	}, log)

	strangerEv := textEvent("e-stranger", "rt1", "พอร์ต")
	strangerEv.Source.UserID = "U_STRANGER"
	b.HandleEvents(context.Background(), []line.Event{strangerEv})
	if len(r.messages) != 1 {
		t.Fatalf("expected 1 reply, got %d", len(r.messages))
	}
	if _, ok := r.messages[0][0].(line.TextMessage); !ok {
		t.Fatalf("expected plain text rejection for stranger, got %#v", r.messages[0][0])
	}

	ownerEv := textEvent("e-owner-1", "rt2", "พอร์ต")
	ownerEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{ownerEv})
	if _, ok := r.messages[1][0].(line.FlexMessage); !ok {
		t.Fatalf("expected FlexMessage for owner status, got %#v", r.messages[1][0])
	}

	pauseEv := textEvent("e-owner-2", "rt3", "หยุดบอท")
	pauseEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{pauseEv})
	if fg.lastEnabled == nil || *fg.lastEnabled != false {
		t.Fatalf("expected SetBotEnabled(false)")
	}

	resumeEv := textEvent("e-owner-3", "rt4", "เปิดบอท")
	resumeEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{resumeEv})
	if fg.lastEnabled == nil || *fg.lastEnabled != true {
		t.Fatalf("expected SetBotEnabled(true)")
	}

	killEv := textEvent("e-owner-4", "rt5", "/kill")
	killEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{killEv})
	if !fg.killCalled || fg.killFlatten {
		t.Fatalf("expected TriggerKillSwitch with flatten=false, got called=%v flatten=%v", fg.killCalled, fg.killFlatten)
	}

	killFlattenEv := textEvent("e-owner-5", "rt6", "/kill flatten")
	killFlattenEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{killFlattenEv})
	if !fg.killCalled || !fg.killFlatten {
		t.Fatalf("expected TriggerKillSwitch with flatten=true, got called=%v flatten=%v", fg.killCalled, fg.killFlatten)
	}
}

func TestBot_EmptyOwnerIDFailsClosed(t *testing.T) {
	r := &fakeReplier{}
	fg := &fakeGold{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := New(r, NewMemoryDeduper(time.Hour), NewMemoryStore(), Config{
		Gold:        fg,
		OwnerUserID: "",
	}, log)

	ev := textEvent("e-no-owner", "rt1", "หยุดบอท")
	b.HandleEvents(context.Background(), []line.Event{ev})
	if fg.lastEnabled != nil {
		t.Fatalf("expected fail-closed when OwnerUserID is empty, but SetBotEnabled was called")
	}

	killEv := textEvent("e-no-owner-kill", "rt2", "/kill")
	b.HandleEvents(context.Background(), []line.Event{killEv})
	if fg.killCalled {
		t.Fatalf("expected fail-closed when OwnerUserID is empty, but TriggerKillSwitch was called")
	}
	if len(r.messages) != 2 {
		t.Fatalf("expected 2 replies, got %d", len(r.messages))
	}
	for i, msgs := range r.messages {
		if _, ok := msgs[0].(line.TextMessage); !ok {
			t.Fatalf("reply %d: expected plain text denial when OwnerUserID is empty, got %#v", i, msgs[0])
		}
	}
}

func TestMemoryStore_CapsAtMaxMessages(t *testing.T) {
	s := NewMemoryStore()
	for i := 0; i < 250; i++ {
		_ = s.SaveMessage(context.Background(), MessageRecord{
			UserID: "U1",
			Text:   string(rune('a' + (i % 26))),
			At:     time.Now(),
		})
	}
	msgs := s.Messages()
	if len(msgs) != maxMemoryStoreMessages {
		t.Fatalf("len(msgs) = %d, want %d", len(msgs), maxMemoryStoreMessages)
	}
}

func TestBot_ResetCircuitBreakerTwoStepConfirm(t *testing.T) {
	r := &fakeReplier{}
	fg := &fakeGold{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	b := New(r, NewMemoryDeduper(time.Hour), NewMemoryStore(), Config{
		Gold:        fg,
		OwnerUserID: "U_OWNER",
	}, log)
	b.now = func() time.Time { return now }

	// 1. Non-owner rejected
	stranger := textEvent("rcb-1", "rt1", "/reset-cb")
	stranger.Source.UserID = "U_STRANGER"
	b.HandleEvents(context.Background(), []line.Event{stranger})
	if fg.resetCalled {
		t.Fatalf("stranger must not trigger reset")
	}

	// 2. Confirm without init -> rejected cleanly
	confirmNoInit := textEvent("rcb-2", "rt2", "ยืนยันปลดล็อก")
	confirmNoInit.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{confirmNoInit})
	if fg.resetCalled {
		t.Fatalf("confirm without /reset-cb must not call ResetCircuitBreaker")
	}

	// 3. /reset-cb -> asks confirmation, does NOT call ResetCircuitBreaker yet
	initEv := textEvent("rcb-3", "rt3", "/reset-cb")
	initEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{initEv})
	if fg.resetCalled {
		t.Fatalf("/reset-cb alone must not call ResetCircuitBreaker")
	}

	// 4. Advance clock past 60s -> expired confirm rejected
	now = now.Add(61 * time.Second)
	expiredEv := textEvent("rcb-4", "rt4", "/reset-cb confirm")
	expiredEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{expiredEv})
	if fg.resetCalled {
		t.Fatalf("expired confirm must not call ResetCircuitBreaker")
	}

	// 5. Re-init and confirm within 60s -> succeeds
	initEv2 := textEvent("rcb-5", "rt5", "ปลดล็อก")
	initEv2.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{initEv2})
	now = now.Add(10 * time.Second)
	confirmEv := textEvent("rcb-6", "rt6", "ยืนยันปลดล็อก")
	confirmEv.Source.UserID = "U_OWNER"
	b.HandleEvents(context.Background(), []line.Event{confirmEv})
	if !fg.resetCalled {
		t.Fatalf("expected ResetCircuitBreaker to be called after valid 2-step confirm")
	}
}
