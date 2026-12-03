package line

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient_Reply_SendsExpectedRequest(t *testing.T) {
	var gotAuth, gotPath, gotCT string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := NewClient("tok123")
	c.BaseURL = srv.URL

	if err := c.Reply(context.Background(), "rt-1", NewTextMessage("hi")); err != nil {
		t.Fatalf("Reply() error = %v", err)
	}

	if gotPath != "/v2/bot/message/reply" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok123" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q", gotCT)
	}
	if gotBody["replyToken"] != "rt-1" {
		t.Errorf("replyToken = %v", gotBody["replyToken"])
	}
	msgs, _ := gotBody["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %v", gotBody["messages"])
	}
}

func TestClient_Reply_ErrorStatusIncludesBodyButNotToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Invalid reply token"}`))
	}))
	defer srv.Close()

	c := NewClient("secret-token-value")
	c.BaseURL = srv.URL

	err := c.Reply(context.Background(), "rt", NewTextMessage("x"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "Invalid reply token") {
		t.Errorf("error missing status/body: %v", err)
	}
	if strings.Contains(err.Error(), "secret-token-value") {
		t.Errorf("error leaks token: %v", err)
	}
}

func TestClient_Reply_ValidatesInput(t *testing.T) {
	c := NewClient("tok")
	c.BaseURL = "http://127.0.0.1:0" // never reached: validation fails first

	if err := c.Reply(context.Background(), "", NewTextMessage("x")); err == nil {
		t.Error("expected error for empty reply token")
	}
	if err := c.Reply(context.Background(), "rt"); err == nil {
		t.Error("expected error for zero messages")
	}
	six := make([]any, 6)
	for i := range six {
		six[i] = NewTextMessage("x")
	}
	if err := c.Reply(context.Background(), "rt", six...); err == nil {
		t.Error("expected error for more than 5 messages")
	}
}

func TestClient_Push_SendsExpectedRequest(t *testing.T) {
	var gotAuth, gotPath, gotCT string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := NewClient("push-tok-456")
	c.BaseURL = srv.URL

	if err := c.Push(context.Background(), "U12345", NewTextMessage("alert")); err != nil {
		t.Fatalf("Push() error = %v", err)
	}
	if gotPath != "/v2/bot/message/push" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer push-tok-456" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q", gotCT)
	}
	if gotBody["to"] != "U12345" {
		t.Errorf("to = %v", gotBody["to"])
	}
}

func TestClient_Push_ErrorStatusIncludesBodyButNotToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Monthly limit reached"}`))
	}))
	defer srv.Close()

	c := NewClient("super-secret-push-token")
	c.BaseURL = srv.URL

	err := c.Push(context.Background(), "U123", NewTextMessage("x"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "Monthly limit reached") {
		t.Errorf("error missing status/body: %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-push-token") {
		t.Errorf("error leaks token: %v", err)
	}
}

func TestClient_Push_ValidatesInput(t *testing.T) {
	c := NewClient("tok")
	c.BaseURL = "http://127.0.0.1:0"

	if err := c.Push(context.Background(), "", NewTextMessage("x")); err == nil {
		t.Error("expected error for empty push target")
	}
	if err := c.Push(context.Background(), "U123"); err == nil {
		t.Error("expected error for zero messages")
	}
	six := make([]any, 6)
	for i := range six {
		six[i] = NewTextMessage("x")
	}
	if err := c.Push(context.Background(), "U123", six...); err == nil {
		t.Error("expected error for more than 5 messages")
	}
}
