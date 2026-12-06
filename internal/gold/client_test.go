package gold

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
