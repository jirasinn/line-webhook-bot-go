// Package gold provides an HTTP client that queries and controls
// btc-quant-terminal (or gold-quant-terminal) over an internal network
// so the LINE bot can answer 2-way commands ("พอร์ต", "หยุดบอท", "เปิดบอท").
package gold

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

// Client talks to the trading terminal's REST API.
type Client struct {
	APIKey   string
	baseURL  string
	http     *http.Client
	longHTTP *http.Client
}

// NewClient creates a trading terminal API client.
func NewClient(baseURL string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http:     &http.Client{Timeout: 6 * time.Second},
		longHTTP: &http.Client{Timeout: 35 * time.Second},
	}
}

type accountResponse struct {
	Account struct {
		VaultBalanceThb       string `json:"vaultBalanceThb"`
		BotEquityThb          string `json:"botEquityThb"`
		TotalEquityThb        string `json:"totalEquityThb"`
		SkimTargetThb         string `json:"skimTargetThb"`
		SkimProgressPct       string `json:"skimProgressPct"`
		SkimMode              string `json:"skimMode"`
		CurrentDrawdownPct    string `json:"currentDrawdownPct"`
		MaxDrawdownPct        string `json:"maxDrawdownPct"`
		BotEnabled            bool   `json:"botEnabled"`
		CircuitBreakerTripped bool   `json:"circuitBreakerTripped"`
		StrategyTimeframe     string `json:"strategyTimeframe"`
	} `json:"account"`
	OpenPositions []struct {
		IsSimulated bool `json:"isSimulated"`
	} `json:"openPositions"`
}

type botStatusResponse struct {
	StrategyTimeframe string `json:"strategyTimeframe"`
	PlainStatusTh     string `json:"plainStatusTh"`
	Macro             struct {
		Regime string `json:"regime"`
	} `json:"macro"`
	Turtle struct {
		State          string   `json:"state"`
		DonchianHigh20 *float64 `json:"donchianHigh20"`
		DonchianLow20  *float64 `json:"donchianLow20"`
	} `json:"turtle"`
	R1 struct {
		State     string   `json:"state"`
		BuyLevel  *float64 `json:"buyLevel"`
		SellLevel *float64 `json:"sellLevel"`
	} `json:"r1"`
}

// GetPortfolioCard fetches live Dual-Wallet & Turtle status concurrently and renders a clean LINE Flex Card.
func (c *Client) GetPortfolioCard(ctx context.Context) (line.FlexMessage, error) {
	var (
		acc       accountResponse
		accErr    error
		status    botStatusResponse
		statusErr error
		wg        sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		accErr = c.doJSON(ctx, http.MethodGet, "/api/trading/account", nil, &acc)
	}()
	go func() {
		defer wg.Done()
		statusErr = c.doJSON(ctx, http.MethodGet, "/api/trading/bot/status", nil, &status)
	}()
	wg.Wait()

	if accErr != nil {
		return line.FlexMessage{}, accErr
	}
	_ = statusErr // Card degrades gracefully using account fields if status endpoint briefly fails

	a := acc.Account
	botState := "เปิดทำงาน (ON)"
	color := "good"
	if a.CircuitBreakerTripped {
		botState = "หยุดฉุกเฉิน (Circuit Breaker)"
		color = "bad"
	} else if !a.BotEnabled {
		botState = "พักชั่วคราว (PAUSED)"
		color = "gold"
	}

	tf := strings.ToUpper(strings.TrimSpace(status.StrategyTimeframe))
	if tf == "" {
		tf = strings.ToUpper(strings.TrimSpace(a.StrategyTimeframe))
	}
	if tf == "" {
		tf = "4H"
	}

	macroTh := "—"
	switch status.Macro.Regime {
	case "BULL":
		macroTh = "ขาขึ้น (เน้นซื้อ)"
	case "BEAR":
		macroTh = "ขาลง (เน้นขาย)"
	}

	buyLvl := status.Turtle.DonchianHigh20
	sellLvl := status.Turtle.DonchianLow20
	if buyLvl == nil {
		buyLvl = status.R1.BuyLevel
	}
	if sellLvl == nil {
		sellLvl = status.R1.SellLevel
	}

	levelsText := "—"
	if buyLvl != nil && sellLvl != nil {
		levelsText = fmt.Sprintf("$%.0f / $%.0f", *buyLvl, *sellLvl)
	}

	desc := strings.TrimSpace(status.PlainStatusTh)
	if desc == "" {
		desc = fmt.Sprintf("เงินรวม 2 กระเป๋า ฿%s · โหมด %s", a.TotalEquityThb, tf)
	}

	liveOpenCount := 0
	for _, p := range acc.OpenPositions {
		if !p.IsSimulated {
			liveOpenCount++
		}
	}

	return line.NewAlertCard(line.AlertCard{
		Event:       "PORTFOLIO",
		Title:       "สถานะพอร์ต · " + botState,
		Description: desc,
		Color:       color,
		Fields: []line.AlertField{
			{Name: "เงินรวม 2 กระเป๋า", Value: "฿" + a.TotalEquityThb},
			{Name: "ตู้เซฟ / พอร์ตบอท", Value: fmt.Sprintf("฿%s / ฿%s", a.VaultBalanceThb, a.BotEquityThb)},
			{Name: "โหมด / เทรนด์ใหญ่", Value: fmt.Sprintf("%s · %s", tf, macroTh)},
			{Name: "กรอบเข้า ซื้อ / ขาย", Value: levelsText},
			{Name: "เป้าตัดกำไร", Value: fmt.Sprintf("฿%s (%s%%)", a.SkimTargetThb, a.SkimProgressPct)},
			{Name: "Drawdown", Value: fmt.Sprintf("%s%% / %s%%", a.CurrentDrawdownPct, a.MaxDrawdownPct)},
			{Name: "ไม้ที่เปิดอยู่", Value: fmt.Sprintf("%d ไม้", liveOpenCount)},
		},
	}), nil
}

// SetBotEnabled pauses or resumes automated entries on the trading terminal.
func (c *Client) SetBotEnabled(ctx context.Context, enabled bool) (line.FlexMessage, error) {
	var acc accountResponse
	body := map[string]bool{"botEnabled": enabled}
	if err := c.doJSON(ctx, http.MethodPatch, "/api/trading/bot/config", body, &acc); err != nil {
		return line.FlexMessage{}, err
	}

	a := acc.Account
	if enabled {
		return line.NewAlertCard(line.AlertCard{
			Event:       "BOT_CONTROL",
			Title:       "เปิดบอทอัตโนมัติเรียบร้อยแล้ว",
			Description: "บอทกลับมาเฝ้ากราฟ BTC อัตโนมัติแล้ว (พิมพ์ 'พอร์ต' เพื่อดูสถานะสด)",
			Color:       "good",
			Fields: []line.AlertField{
				{Name: "ตู้เซฟ (Safe Vault)", Value: "฿" + a.VaultBalanceThb},
				{Name: "พอร์ตบอท (Bot Wallet)", Value: "฿" + a.BotEquityThb},
			},
		}), nil
	}

	return line.NewAlertCard(line.AlertCard{
		Event:       "BOT_CONTROL",
		Title:       "หยุดบอทชั่วคราวเรียบร้อยแล้ว",
		Description: "บอทจะไม่เปิดไม้ใหม่จนกว่าคุณจะพิมพ์ 'เปิดบอท' (ไม้ที่เปิดค้างอยู่ยังคุม SL ตามปกติ)",
		Color:       "gold",
		Fields: []line.AlertField{
			{Name: "ตู้เซฟ (Safe Vault)", Value: "฿" + a.VaultBalanceThb},
			{Name: "พอร์ตบอท (Bot Wallet)", Value: "฿" + a.BotEquityThb},
		},
	}), nil
}

type killSwitchResponse struct {
	Ok              bool     `json:"ok"`
	Mode            string   `json:"mode"`
	CanceledOrders  int      `json:"canceledOrders"`
	ClosedPositions int      `json:"closedPositions"`
	FailedPositions []string `json:"failedPositions"`
	Reason          string   `json:"reason"`
}

// TriggerKillSwitch trips the emergency kill switch on the trading terminal,
// cancels open entry orders, and optionally flattens open live positions.
func (c *Client) TriggerKillSwitch(ctx context.Context, reason string, flatten bool) (line.FlexMessage, error) {
	var res killSwitchResponse
	body := map[string]any{
		"reason":  strings.TrimSpace(reason),
		"flatten": flatten,
	}
	if err := c.doJSONWithClient(ctx, c.longHTTP, http.MethodPost, "/api/trading/execution/kill-switch", body, &res); err != nil {
		return line.FlexMessage{}, err
	}

	mode := strings.TrimSpace(res.Mode)
	if mode == "" {
		mode = "UNKNOWN"
	}
	desc := strings.TrimSpace(res.Reason)
	if desc == "" {
		desc = "ปิดบอทฉุกเฉินและยกเลิกออเดอร์ค้างบนกระดานแล้ว"
	}

	fields := []line.AlertField{
		{Name: "โหมด", Value: mode},
		{Name: "ยกเลิกออเดอร์ค้าง", Value: fmt.Sprintf("%d ออเดอร์", res.CanceledOrders)},
		{Name: "ปิดไม้ที่เปิดอยู่", Value: fmt.Sprintf("%d ไม้", res.ClosedPositions)},
	}
	if len(res.FailedPositions) > 0 {
		fields = append(fields, line.AlertField{
			Name:  "ปิดไม่สำเร็จ",
			Value: fmt.Sprintf("%d ไม้ (%s)", len(res.FailedPositions), strings.Join(res.FailedPositions, ", ")),
		})
	}

	return line.NewAlertCard(line.AlertCard{
		Event:       "CIRCUIT_BREAKER",
		Title:       "🛑 Emergency Kill Switch ทำงานแล้ว",
		Description: desc,
		Color:       "bad",
		Fields:      fields,
	}), nil
}

// ResetCircuitBreaker verifies exchange reconciliation and unlocks the Circuit Breaker.
func (c *Client) ResetCircuitBreaker(ctx context.Context) (line.FlexMessage, error) {
	var acc accountResponse
	body := map[string]bool{"enableBot": true}
	if err := c.doJSONWithClient(ctx, c.longHTTP, http.MethodPost, "/api/trading/execution/reset-circuit-breaker", body, &acc); err != nil {
		return line.FlexMessage{}, err
	}

	a := acc.Account
	return line.NewAlertCard(line.AlertCard{
		Event:       "BOT_CONTROL",
		Title:       "🔓 ปลดล็อก Circuit Breaker แล้ว",
		Description: "ตรวจสอบ Reconcile ผ่านเรียบร้อยและเปิดบอทอัตโนมัติแล้ว",
		Color:       "good",
		Fields: []line.AlertField{
			{Name: "ตู้เซฟ (Safe Vault)", Value: "฿" + a.VaultBalanceThb},
			{Name: "พอร์ตบอท (Bot Wallet)", Value: "฿" + a.BotEquityThb},
		},
	}), nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, dst any) error {
	return c.doJSONWithClient(ctx, c.http, method, path, reqBody, dst)
}

func (c *Client) doJSONWithClient(ctx context.Context, client *http.Client, method, path string, reqBody any, dst any) error {
	if client == nil {
		client = c.http
	}
	var reader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("terminal: marshal request: %w", err)
		}
		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("terminal: build request: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("X-API-Key", key)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("terminal: request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("terminal: %s %s returned %d: %s", method, path, resp.StatusCode, snippet)
	}

	if dst != nil {
		if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
			return fmt.Errorf("terminal: decode response: %w", err)
		}
	}
	return nil
}
