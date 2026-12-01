package line

// WebhookRequest is the JSON body LINE POSTs to our webhook.
// Only the fields this demo uses are declared; unknown fields are ignored.
type WebhookRequest struct {
	Destination string  `json:"destination"`
	Events      []Event `json:"events"`
}

// Event is one thing that happened (a message, a follow, an unfollow, ...).
type Event struct {
	Type            string          `json:"type"`
	WebhookEventID  string          `json:"webhookEventId"`
	Timestamp       int64           `json:"timestamp"`
	ReplyToken      string          `json:"replyToken"`
	Source          Source          `json:"source"`
	Message         *Message        `json:"message"`
	DeliveryContext DeliveryContext `json:"deliveryContext"`
}

// Source says who triggered the event.
type Source struct {
	Type   string `json:"type"`
	UserID string `json:"userId"`
}

// Message is the payload of a "message" event. Text is only set when Type == "text".
type Message struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Text string `json:"text"`
}

// DeliveryContext tells us if LINE is re-sending an event it already sent.
type DeliveryContext struct {
	IsRedelivery bool `json:"isRedelivery"`
}

// TextMessage is an outgoing plain text message.
type TextMessage struct {
	Type string `json:"type"` // always "text"
	Text string `json:"text"`
}

// NewTextMessage builds an outgoing text message.
func NewTextMessage(text string) TextMessage {
	return TextMessage{Type: "text", Text: text}
}
