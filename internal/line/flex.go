package line

import (
	"os"
	"strings"
	"unicode/utf8"
)

// Flex Message = a message whose layout you describe as JSON (boxes, text, buttons).
// Reference: https://developers.line.biz/en/docs/messaging-api/using-flex-messages/

const maxAltTextRunes = 400

// FlexMessage is the outgoing message wrapper.
type FlexMessage struct {
	Type     string `json:"type"` // always "flex"
	AltText  string `json:"altText"`
	Contents Bubble `json:"contents"`
}

// Bubble is a single card.
type Bubble struct {
	Type   string `json:"type"` // always "bubble"
	Header *Box   `json:"header,omitempty"`
	Body   Box    `json:"body"`
	Footer *Box   `json:"footer,omitempty"`
}

// Box lays out its children vertically or horizontally.
type Box struct {
	Type            string `json:"type"` // always "box"
	Layout          string `json:"layout"`
	Spacing         string `json:"spacing,omitempty"`
	Margin          string `json:"margin,omitempty"`
	PaddingAll      string `json:"paddingAll,omitempty"`
	BackgroundColor string `json:"backgroundColor,omitempty"`
	Contents        []any  `json:"contents"`
}

// Text is a text element.
type Text struct {
	Type   string `json:"type"` // always "text"
	Text   string `json:"text"`
	Weight string `json:"weight,omitempty"`
	Size   string `json:"size,omitempty"`
	Color  string `json:"color,omitempty"`
	Align  string `json:"align,omitempty"`
	Flex   int    `json:"flex,omitempty"`
	Wrap   bool   `json:"wrap,omitempty"`
}

// Separator draws a thin divider line inside a Flex box.
type Separator struct {
	Type   string `json:"type"` // always "separator"
	Margin string `json:"margin,omitempty"`
	Color  string `json:"color,omitempty"`
}

// Button is a tappable button.
type Button struct {
	Type   string    `json:"type"` // always "button"
	Style  string    `json:"style,omitempty"`
	Color  string    `json:"color,omitempty"`
	Action URIAction `json:"action"`
}

// URIAction opens a URL when tapped.
type URIAction struct {
	Type  string `json:"type"` // always "uri"
	Label string `json:"label"`
	URI   string `json:"uri"`
}

// InfoCard is the data for a simple notification-style card.
type InfoCard struct {
	Label       string
	Title       string
	Description string
	ButtonLabel string
	ButtonURL   string
	AccentColor string
}

// NewInfoCard builds a Flex card from InfoCard.
func NewInfoCard(c InfoCard) FlexMessage {
	accent := c.AccentColor
	if accent == "" {
		accent = "#15803D"
	}

	body := Box{
		Type:    "box",
		Layout:  "vertical",
		Spacing: "md",
		Contents: []any{
			Text{Type: "text", Text: c.Label, Weight: "bold", Size: "xs", Color: accent},
			Text{Type: "text", Text: c.Title, Weight: "bold", Size: "xl", Wrap: true},
			Text{Type: "text", Text: c.Description, Size: "sm", Color: "#666666", Wrap: true},
		},
	}

	bubble := Bubble{Type: "bubble", Body: body}
	if c.ButtonLabel != "" && c.ButtonURL != "" {
		bubble.Footer = &Box{
			Type:   "box",
			Layout: "vertical",
			Contents: []any{
				Button{
					Type:   "button",
					Style:  "primary",
					Color:  accent,
					Action: URIAction{Type: "uri", Label: c.ButtonLabel, URI: c.ButtonURL},
				},
			},
		}
	}

	return FlexMessage{
		Type:     "flex",
		AltText:  truncateRunes(c.Title+" — "+c.Description, maxAltTextRunes),
		Contents: bubble,
	}
}

// AlertField is one key-value metric row inside an AlertCard.
type AlertField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AlertCard renders a structured notification bubble with coloured header + clean metric rows.
type AlertCard struct {
	Brand       string       `json:"brand,omitempty"`
	Event       string       `json:"event"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Color       string       `json:"color"` // "good" | "gold" | "bad" | "blue" or hex
	Fields      []AlertField `json:"fields"`
}

func resolveAlertColor(c string) string {
	switch c {
	case "good":
		return "#15803D"
	case "gold":
		return "#D97706"
	case "bad":
		return "#BE123C"
	case "blue":
		return "#1D4ED8"
	default:
		if len(c) == 7 && c[0] == '#' {
			return c
		}
		return "#15803D"
	}
}

func resolveBrand(explicit string) string {
	if b := strings.TrimSpace(explicit); b != "" {
		return b
	}
	if env := strings.TrimSpace(os.Getenv("BOT_BRAND_NAME")); env != "" {
		return env
	}
	return "BTC QUANT BOT"
}

// NewAlertCard builds a modern LINE Flex Bubble with a solid coloured header and clean metric rows.
func NewAlertCard(c AlertCard) FlexMessage {
	accent := resolveAlertColor(c.Color)
	brand := resolveBrand(c.Brand)
	label := strings.TrimSpace(c.Event)
	if label == "" {
		label = "ALERT"
	}

	header := &Box{
		Type:            "box",
		Layout:          "vertical",
		Spacing:         "xs",
		PaddingAll:      "14px",
		BackgroundColor: accent,
		Contents: []any{
			Text{Type: "text", Text: brand + " · " + label, Weight: "bold", Size: "xxs", Color: "#E2E8F0"},
			Text{Type: "text", Text: c.Title, Weight: "bold", Size: "md", Color: "#FFFFFF", Wrap: true},
		},
	}

	var bodyContents []any
	if c.Description != "" {
		bodyContents = append(bodyContents, Text{
			Type:  "text",
			Text:  c.Description,
			Size:  "sm",
			Color: "#475569",
			Wrap:  true,
		})
	}
	if len(c.Fields) > 0 {
		if len(bodyContents) > 0 {
			bodyContents = append(bodyContents, Separator{Type: "separator", Margin: "md", Color: "#E2E8F0"})
		}
		for _, f := range c.Fields {
			bodyContents = append(bodyContents, Box{
				Type:    "box",
				Layout:  "horizontal",
				Spacing: "sm",
				Margin:  "sm",
				Contents: []any{
					Text{Type: "text", Text: f.Name, Size: "sm", Color: "#64748B", Flex: 2, Wrap: true},
					Text{Type: "text", Text: f.Value, Size: "sm", Weight: "bold", Color: "#0F172A", Align: "end", Flex: 3, Wrap: true},
				},
			})
		}
	}
	if len(bodyContents) == 0 {
		bodyContents = append(bodyContents, Text{Type: "text", Text: "—", Size: "sm", Color: "#64748B"})
	}

	alt := c.Title
	if c.Description != "" {
		alt += " — " + c.Description
	}
	return FlexMessage{
		Type:    "flex",
		AltText: truncateRunes(alt, maxAltTextRunes),
		Contents: Bubble{
			Type:   "bubble",
			Header: header,
			Body: Box{
				Type:       "box",
				Layout:     "vertical",
				Spacing:    "xs",
				PaddingAll: "16px",
				Contents:   bodyContents,
			},
		},
	}
}

// truncateRunes cuts s to at most n characters without splitting a UTF-8 character.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
