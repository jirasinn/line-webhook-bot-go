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
			_, _ = w.Write([]byte(`{"account":{"vaultBalanceThb":"1057.66","botEquityThb":"1032.65","totalEquityThb":"2090.31","skimTargetThb":"1075.00","skimProgressPct":"42.0","skimMode":"HYBRID_50_50","currentDrawdownPct":"1.20","maxDrawdownPct":"15.0","botEnabled":true,"circuitBreakerTripped":false},"openPositions":[{}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/trading/bot/status":
			_, _ = w.Write([]byte(`{"macro":{"regime":"BULL"},"r1":{"state":"WATCHING","buyLevel":3700,"sellLevel":3600}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/trading/bot/config":
			var body struct {
				BotEnabled bool `json:"botEnabled"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			patchedEnabled = &body.BotEnabled
			_, _ = w.Write([]byte(`{"account":{"vaultBalanceThb":"1057.66","botEquityThb":"1032.65","totalEquityThb":"2090.31","botEnabled":false}}`))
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
	if card.Type != "flex" || !strings.Contains(card.AltText, "2090.31") {
		t.Fatalf("unexpected portfolio flex card: %#v", card)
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
