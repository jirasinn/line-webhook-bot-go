package line

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNewInfoCard_JSONShape(t *testing.T) {
	msg := NewInfoCard(InfoCard{
		Label:       "DEMO",
		Title:       "Title",
		Description: "Desc",
		ButtonLabel: "Open",
		ButtonURL:   "https://example.com",
	})

	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}

	if got["type"] != "flex" {
		t.Errorf("type = %v, want flex", got["type"])
	}
	if got["altText"] != "Title — Desc" {
		t.Errorf("altText = %v", got["altText"])
	}
	contents := got["contents"].(map[string]any)
	if contents["type"] != "bubble" {
		t.Errorf("contents.type = %v, want bubble", contents["type"])
	}
	if _, ok := contents["footer"]; !ok {
		t.Error("expected footer with button")
	}
	if !strings.Contains(string(raw), `"uri":"https://example.com"`) {
		t.Errorf("button uri missing in %s", raw)
	}
}

func TestNewInfoCard_NoButtonMeansNoFooter(t *testing.T) {
	raw, err := json.Marshal(NewInfoCard(InfoCard{Title: "T", Description: "D"}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "footer") {
		t.Errorf("did not expect footer: %s", raw)
	}
}

func TestNewInfoCard_AltTextTruncatedOnRuneBoundary(t *testing.T) {
	msg := NewInfoCard(InfoCard{Title: "หัวข้อ", Description: strings.Repeat("ก", 1000)})

	if n := utf8.RuneCountInString(msg.AltText); n != maxAltTextRunes {
		t.Fatalf("altText has %d runes, want %d", n, maxAltTextRunes)
	}
	if !utf8.ValidString(msg.AltText) {
		t.Fatal("altText is not valid UTF-8")
	}
}

func TestNewAlertCard_HeaderColorsBrandAndTruncation(t *testing.T) {
	cases := []struct {
		color string
		want  string
	}{
		{"good", "#15803D"},
		{"gold", "#D97706"},
		{"bad", "#BE123C"},
		{"blue", "#1D4ED8"},
		{"#123456", "#123456"},
		{"unknown", "#15803D"},
	}
	for _, tc := range cases {
		if got := resolveAlertColor(tc.color); got != tc.want {
			t.Errorf("resolveAlertColor(%q) = %q, want %q", tc.color, got, tc.want)
		}
	}

	t.Setenv("BOT_BRAND_NAME", "CUSTOM BTC BOT")

	msg := NewAlertCard(AlertCard{
		Event:       "",
		Title:       "ปิดไม้ BTC LONG",
		Description: strings.Repeat("ข", 500),
		Color:       "good",
		Fields: []AlertField{
			{Name: "ตู้เซฟ", Value: "฿1,050.00"},
			{Name: "พอร์ตบอท", Value: "฿2,050.00"},
		},
	})
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != "flex" {
		t.Errorf("type = %q, want flex", msg.Type)
	}
	if msg.Contents.Header == nil || msg.Contents.Header.BackgroundColor != "#15803D" {
		t.Fatalf("expected coloured header box, got %#v", msg.Contents.Header)
	}
	if !strings.Contains(string(raw), "CUSTOM BTC BOT · ALERT") {
		t.Errorf("expected custom brand ALERT label in %s", raw)
	}
	if !strings.Contains(string(raw), "฿1,050.00") {
		t.Errorf("expected field values in %s", raw)
	}
	if n := utf8.RuneCountInString(msg.AltText); n != maxAltTextRunes {
		t.Errorf("altText has %d runes, want %d", n, maxAltTextRunes)
	}
	if !utf8.ValidString(msg.AltText) {
		t.Fatal("altText is not valid UTF-8")
	}
}
