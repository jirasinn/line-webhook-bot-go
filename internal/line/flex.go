package line

import "unicode/utf8"

// Flex Message = a message whose layout you describe as JSON (boxes, text, buttons).
// These structs are a small subset of the Flex schema: enough for a clean info card.
// Reference: https://developers.line.biz/en/docs/messaging-api/using-flex-messages/

// maxAltTextRunes: LINE requires altText (shown in notifications and chat list)
// and limits its length. Check developers.line.biz for the current limit.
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
	Body   Box    `json:"body"`
	Footer *Box   `json:"footer,omitempty"`
}

// Box lays out its children vertically or horizontally.
type Box struct {
	Type     string `json:"type"` // always "box"
	Layout   string `json:"layout"`
	Spacing  string `json:"spacing,omitempty"`
	Contents []any  `json:"contents"`
}

// Text is a text element.
type Text struct {
	Type   string `json:"type"` // always "text"
	Text   string `json:"text"`
	Weight string `json:"weight,omitempty"`
	Size   string `json:"size,omitempty"`
	Color  string `json:"color,omitempty"`
	Wrap   bool   `json:"wrap,omitempty"`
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
	Label       string // small coloured line on top, e.g. "ORDER UPDATE"
	Title       string
	Description string
	ButtonLabel string // leave empty for a card without a button
	ButtonURL   string // must be a valid https URL when ButtonLabel is set
	AccentColor string // hex like "#1DB446"; empty uses a default
}

// NewInfoCard builds a Flex card from InfoCard. altText is derived from the
// title and description so notifications still read well.
func NewInfoCard(c InfoCard) FlexMessage {
	accent := c.AccentColor
	if accent == "" {
		accent = "#1DB446"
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

// truncateRunes cuts s to at most n characters without splitting a UTF-8
// character (important for Thai text: cutting by bytes would corrupt it).
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
