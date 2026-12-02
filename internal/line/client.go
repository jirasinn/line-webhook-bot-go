package line

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultBaseURL is the LINE Messaging API host.
const DefaultBaseURL = "https://api.line.me"

// maxMessagesPerReply is LINE's limit for one reply call.
// (Check developers.line.biz if LINE changes it.)
const maxMessagesPerReply = 5

// Client sends messages through the LINE Messaging API.
type Client struct {
	// BaseURL can be overridden in tests to point at a fake server.
	BaseURL string

	token string
	http  *http.Client
}

// NewClient creates a client that authenticates with the channel access token.
func NewClient(channelAccessToken string) *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		token:   channelAccessToken,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

type replyRequest struct {
	ReplyToken string `json:"replyToken"`
	Messages   []any  `json:"messages"`
}

type pushRequest struct {
	To       string `json:"to"`
	Messages []any  `json:"messages"`
}

// Push proactively delivers messages to a LINE userId, groupId, or roomId.
func (c *Client) Push(ctx context.Context, to string, messages ...any) error {
	if to == "" {
		return errors.New("line: empty push target (to)")
	}
	if len(messages) == 0 || len(messages) > maxMessagesPerReply {
		return fmt.Errorf("line: need 1..%d messages, got %d", maxMessagesPerReply, len(messages))
	}

	body, err := json.Marshal(pushRequest{To: to, Messages: messages})
	if err != nil {
		return fmt.Errorf("line: marshal push: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v2/bot/message/push", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("line: build push request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("line: send push: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("line: push returned status %d: %s", resp.StatusCode, snippet)
	}
	return nil
}

// Reply answers an event using its one-time reply token.
// Reply tokens expire quickly and can only be used once, so call this promptly.
func (c *Client) Reply(ctx context.Context, replyToken string, messages ...any) error {
	if replyToken == "" {
		return errors.New("line: empty reply token")
	}
	if len(messages) == 0 || len(messages) > maxMessagesPerReply {
		return fmt.Errorf("line: need 1..%d messages, got %d", maxMessagesPerReply, len(messages))
	}

	body, err := json.Marshal(replyRequest{ReplyToken: replyToken, Messages: messages})
	if err != nil {
		return fmt.Errorf("line: marshal reply: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v2/bot/message/reply", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("line: build reply request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("line: send reply: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// Read a small slice of the body: LINE puts the reason there.
		// We never include the access token in errors.
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("line: reply returned status %d: %s", resp.StatusCode, snippet)
	}
	return nil
}
