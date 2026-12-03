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

	// Decode into a generic map so the test checks the real JSON LINE would receive.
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
	// Thai characters are 3 bytes each in UTF-8; cutting by bytes would corrupt them.
	msg := NewInfoCard(InfoCard{Title: "หัวข้อ", Description: strings.Repeat("ก", 1000)})

	if n := utf8.RuneCountInString(msg.AltText); n != maxAltTextRunes {
		t.Fatalf("altText has %d runes, want %d", n, maxAltTextRunes)
	}
	if !utf8.ValidString(msg.AltText) {
		t.Fatal("altText is not valid UTF-8")
	}
}

func TestNewAlertCard_ColorsFieldsAndTruncation(t *testing.T) {
	cases := []struct {
		color string
		want  string
	}{
		{"good", "#2D7A57"},
		{"gold", "#A8760C"},
		{"bad", "#B4442F"},
		{"blue", "#3A5A8C"},
		{"#123456", "#123456"},
		{"unknown", "#2D7A57"},
	}
	for _, tc := range cases {
		if got := resolveAlertColor(tc.color); got != tc.want {
			t.Errorf("resolveAlertColor(%q) = %q, want %q", tc.color, got, tc.want)
		}
	}

	msg := NewAlertCard(AlertCard{
		Event:       "",
		Title:       "ปิดไม้ R1 LONG",
		Description: strings.Repeat("ข", 500),
		Color:       "good",
		Fields: []AlertField{
			{Name: "ตู้เซฟ", Value: "฿1,050.00"},
			{Name: "พอร์ตบอท", Value: "฿1,050.00"},
		},
	})
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != "flex" {
		t.Errorf("type = %q, want flex", msg.Type)
	}
	if !strings.Contains(string(raw), "GOLD QUANT BOT · ALERT") {
		t.Errorf("expected default ALERT label in %s", raw)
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
