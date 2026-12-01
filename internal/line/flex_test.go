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
