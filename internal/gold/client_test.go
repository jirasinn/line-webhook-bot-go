package gold

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientGetPortfolioCardAndToggleBot(t *testing.T) {
	var patchedEnabled *bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/trading/account":
			_, _ = w.Write([]byte(`{"account":{"vaultBalanceThb":"1000.00","botEquityThb":"2050.00","totalEquityThb":"3050.00","skimTargetThb":"2100.00","skimProgressPct":"50.0","skimMode":"HYBRID_50_50","currentDrawdownPct":"1.20","maxDrawdownPct":"18.0","botEnabled":true,"circuitBreakerTripped":false,"strategyTimeframe":"4h"},"openPositions":[{"isSimulated":false},{"isSimulated":true}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/trading/bot/status":
			_, _ = w.Write([]byte(`{"strategyTimeframe":"4h","plainStatusTh":"โหมด 4 ชม. · เทรนด์ใหญ่ขาลง · รอแท่งใหม่ 23:00 น.","macro":{"regime":"BEAR"},"turtle":{"state":"WATCHING","donchianHigh20":61500,"donchianLow20":50855}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/trading/bot/config":
			var body struct {
				BotEnabled bool `json:"botEnabled"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			patchedEnabled = &body.BotEnabled
			_, _ = w.Write([]byte(`{"account":{"vaultBalanceThb":"1000.00","botEquityThb":"2050.00","totalEquityThb":"3050.00","botEnabled":false}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)

	card, err := c.GetPortfolioCard(context.Background())
	if err != nil {
		t.Fatalf("GetPortfolioCard failed: %v", err)
	}
	raw, _ := json.Marshal(card)
	if card.Type != "flex" || !strings.Contains(string(raw), "3050.00") || !strings.Contains(string(raw), "$61500 / $50855") || !strings.Contains(string(raw), "1 ไม้") {
		t.Fatalf("unexpected portfolio flex card: %s", raw)
	}

	pauseCard, err := c.SetBotEnabled(context.Background(), false)
	if err != nil {
		t.Fatalf("SetBotEnabled(false) failed: %v", err)
	}
	if patchedEnabled == nil || *patchedEnabled != false {
		t.Fatalf("expected botEnabled=false patch")
	}
	if !strings.Contains(pauseCard.AltText, "หยุดบอท") {
		t.Fatalf("expected Thai pause confirmation, got %q", pauseCard.AltText)
	}
}

func TestClientTriggerKillSwitch(t *testing.T) {
	var gotBody struct {
		Reason  string `json:"reason"`
		Flatten bool   `json:"flatten"`
	}
	var gotAPIKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/trading/execution/kill-switch" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAPIKey = r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"mode":"BINANCE_TESTNET","canceledOrders":2,"closedPositions":1,"reason":"Emergency Kill Switch via LINE (/kill flatten)"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	c.APIKey = "test-secret"

	card, err := c.TriggerKillSwitch(context.Background(), "Emergency Kill Switch via LINE (/kill flatten)", true)
	if err != nil {
		t.Fatalf("TriggerKillSwitch failed: %v", err)
	}
	if gotAPIKey != "test-secret" {
		t.Fatalf("X-API-Key = %q, want test-secret", gotAPIKey)
	}
	if !gotBody.Flatten || !strings.Contains(gotBody.Reason, "/kill flatten") {
		t.Fatalf("unexpected request body: %+v", gotBody)
	}
	raw, _ := json.Marshal(card)
	if card.Type != "flex" || !strings.Contains(string(raw), "BINANCE_TESTNET") || !strings.Contains(string(raw), "2 ออเดอร์") || !strings.Contains(string(raw), "1 ไม้") {
		t.Fatalf("unexpected kill switch flex card: %s", raw)
	}
	if c.longHTTP == nil || c.longHTTP.Timeout < 30*time.Second {
		t.Fatalf("expected longHTTP timeout >= 30s, got %v", c.longHTTP)
	}
}

func TestClientResetCircuitBreakerAndFailedKillPositions(t *testing.T) {
	var calledReset bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/trading/execution/reset-circuit-breaker":
			calledReset = true
			_, _ = w.Write([]byte(`{"account":{"vaultBalanceThb":"1000.00","botEquityThb":"2050.00"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/trading/execution/kill-switch":
			_, _ = w.Write([]byte(`{"ok":false,"mode":"BINANCE_TESTNET","canceledOrders":0,"closedPositions":1,"failedPositions":["pos-f1"],"reason":"partial"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	resetCard, err := c.ResetCircuitBreaker(context.Background())
	if err != nil || !calledReset || resetCard.Type != "flex" {
		t.Fatalf("ResetCircuitBreaker failed: err=%v called=%v", err, calledReset)
	}
	killCard, err := c.TriggerKillSwitch(context.Background(), "partial", true)
	if err != nil {
		t.Fatalf("TriggerKillSwitch failed: %v", err)
	}
	raw, _ := json.Marshal(killCard)
	if !strings.Contains(string(raw), "pos-f1") {
		t.Fatalf("expected failedPositions in card, got %s", raw)
	}
}
