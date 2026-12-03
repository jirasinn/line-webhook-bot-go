// Package gold provides a clean HTTP client that queries and controls
// gold-quant-terminal over an internal network (Docker or localhost) so the
// LINE bot can answer 2-way commands ("พอร์ต", "หยุดบอท", "เปิดบอท").
package gold

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

// Client talks to gold-quant-terminal's REST API.
type Client struct {
	// APIKey is sent as X-API-Key when configured (matches gold-quant-terminal API_KEY).
	APIKey string

	baseURL string
	http    *http.Client
}

// NewClient creates a Gold Quant Terminal API client.
func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http:    &http.Client{Timeout: 6 * time.Second},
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
	} `json:"account"`
	OpenPositions []any `json:"openPositions"`
}

type botStatusResponse struct {
	Macro struct {
		Regime string `json:"regime"`
	} `json:"macro"`
	R1 struct {
		State     string   `json:"state"`
		BuyLevel  *float64 `json:"buyLevel"`
		SellLevel *float64 `json:"sellLevel"`
	} `json:"r1"`
}

// GetPortfolioCard fetches live Dual-Wallet & R1 status and renders a LINE Flex Card.
func (c *Client) GetPortfolioCard(ctx context.Context) (line.FlexMessage, error) {
	var acc accountResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/trading/account", nil, &acc); err != nil {
		return line.FlexMessage{}, err
	}

	var status botStatusResponse
	_ = c.doJSON(ctx, http.MethodGet, "/api/trading/bot/status", nil, &status)

	a := acc.Account
	botState := "เปิดทำงาน (ON)"
	color := "good"
	if a.CircuitBreakerTripped {
		botState = "หยุดโดย Circuit Breaker"
		color = "bad"
	} else if !a.BotEnabled {
		botState = "พักชั่วคราว (PAUSED)"
		color = "gold"
	}

	r1Text := status.R1.State
	if status.R1.BuyLevel != nil && status.R1.SellLevel != nil {
		r1Text = fmt.Sprintf("B $%.0f / S $%.0f", *status.R1.BuyLevel, *status.R1.SellLevel)
	}
	if r1Text == "" {
		r1Text = "—"
	}
	macro := status.Macro.Regime
	if macro == "" {
		macro = "—"
	}

	return line.NewAlertCard(line.AlertCard{
		Event:       "PORTFOLIO",
		Title:       "สถานะพอร์ต · " + botState,
		Description: fmt.Sprintf("เงินรวม 2 กระเป๋า ฿%s · โหมด %s", a.TotalEquityThb, a.SkimMode),
		Color:       color,
		Fields: []line.AlertField{
			{Name: "ตู้เซฟ (Safe Vault)", Value: "฿" + a.VaultBalanceThb},
			{Name: "พอร์ตบอท (Bot Wallet)", Value: "฿" + a.BotEquityThb},
			{Name: "เป้าตัดกำไร +5%", Value: fmt.Sprintf("฿%s (%s%%)", a.SkimTargetThb, a.SkimProgressPct)},
			{Name: "Drawdown", Value: fmt.Sprintf("%s%% / %s%%", a.CurrentDrawdownPct, a.MaxDrawdownPct)},
			{Name: "แผน R1 / ภาพใหญ่ D1", Value: fmt.Sprintf("%s · %s", r1Text, macro)},
			{Name: "ไม้ที่เปิดอยู่", Value: fmt.Sprintf("%d ไม้", len(acc.OpenPositions))},
		},
	}), nil
}

// SetBotEnabled pauses or resumes automated entries on gold-quant-terminal.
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
			Description: "บอทกลับมาเฝ้าสัญญาณ R1/R3 ตามเวลาตลาดปกติ (พิมพ์ 'พอร์ต' เพื่อดูสถานะสด)",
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
		Description: "บอทจะไม่เปิดไม้ใหม่จนกว่าคุณจะพิมพ์ 'เปิดบอท' (ไม้ที่เปิดค้างอยู่ยังคุม SL/TP ตามปกติ)",
		Color:       "gold",
		Fields: []line.AlertField{
			{Name: "ตู้เซฟ (Safe Vault)", Value: "฿" + a.VaultBalanceThb},
			{Name: "พอร์ตบอท (Bot Wallet)", Value: "฿" + a.BotEquityThb},
		},
	}), nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, dst any) error {
	var reader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("gold: marshal request: %w", err)
		}
		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("gold: build request: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("X-API-Key", key)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("gold: request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("gold: %s %s returned %d: %s", method, path, resp.StatusCode, snippet)
	}

	if dst != nil {
		if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
			return fmt.Errorf("gold: decode response: %w", err)
		}
	}
	return nil
}
