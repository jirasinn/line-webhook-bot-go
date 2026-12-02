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

// AlertField is one key-value metric row inside an AlertCard.
type AlertField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AlertCard renders a structured notification bubble (used for trading/system alerts).
type AlertCard struct {
	Event       string       `json:"event"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Color       string       `json:"color"` // "good" | "gold" | "bad" | "blue" or hex
	Fields      []AlertField `json:"fields"`
}

func resolveAlertColor(c string) string {
	switch c {
	case "good":
		return "#2D7A57"
	case "gold":
		return "#A8760C"
	case "bad":
		return "#B4442F"
	case "blue":
		return "#3A5A8C"
	default:
		if len(c) == 7 && c[0] == '#' {
			return c
		}
		return "#2D7A57"
	}
}

// NewAlertCard builds a clean Flex Bubble Card with structured key-value fields.
func NewAlertCard(c AlertCard) FlexMessage {
	accent := resolveAlertColor(c.Color)
	label := c.Event
	if label == "" {
		label = "ALERT"
	}

	contents := []any{
		Text{Type: "text", Text: "GOLD QUANT BOT · " + label, Weight: "bold", Size: "xs", Color: accent},
		Text{Type: "text", Text: c.Title, Weight: "bold", Size: "lg", Color: "#1D1F22", Wrap: true},
	}
	if c.Description != "" {
		contents = append(contents, Text{Type: "text", Text: c.Description, Size: "sm", Color: "#5D6166", Wrap: true})
	}
	if len(c.Fields) > 0 {
		contents = append(contents, Separator{Type: "separator", Margin: "md", Color: "#DDDCD5"})
		for _, f := range c.Fields {
			contents = append(contents, Box{
				Type:    "box",
				Layout:  "horizontal",
				Spacing: "sm",
				Contents: []any{
					Text{Type: "text", Text: f.Name, Size: "xs", Color: "#5D6166", Flex: 2, Wrap: true},
					Text{Type: "text", Text: f.Value, Size: "xs", Weight: "bold", Color: "#1D1F22", Align: "end", Flex: 3, Wrap: true},
				},
			})
		}
	}

	alt := c.Title
	if c.Description != "" {
		alt += " — " + c.Description
	}
	return FlexMessage{
		Type:    "flex",
		AltText: truncateRunes(alt, maxAltTextRunes),
		Contents: Bubble{
			Type: "bubble",
			Body: Box{
				Type:     "box",
				Layout:   "vertical",
				Spacing:  "sm",
				Contents: contents,
			},
		},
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
