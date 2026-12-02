// Package bot is the "what do we do with each LINE event" logic.
// It depends only on small interfaces, so it can be tested without LINE,
// MongoDB or Redis. Real MongoDB/Redis adapters can be added later by
// implementing Store and Deduper.
package bot

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

// Replier sends a reply. *line.Client satisfies it.
type Replier interface {
	Reply(ctx context.Context, replyToken string, messages ...any) error
}

// Deduper remembers event IDs so a redelivered webhook is not processed twice.
type Deduper interface {
	// FirstTime returns true the first time it sees id, false afterwards.
	// A non-nil error means "could not tell" (e.g. Redis is down).
	FirstTime(ctx context.Context, id string) (bool, error)
}

// MessageRecord is what we keep about an incoming text message.
type MessageRecord struct {
	UserID string
	Text   string
	At     time.Time
}

// Store persists incoming messages.
type Store interface {
	SaveMessage(ctx context.Context, rec MessageRecord) error
}

// GoldController lets the LINE bot query and pause/resume gold-quant-terminal.
// Optional: leave nil when running the LINE webhook bot standalone.
type GoldController interface {
	GetPortfolioCard(ctx context.Context) (line.FlexMessage, error)
	SetBotEnabled(ctx context.Context, enabled bool) (line.FlexMessage, error)
}

// Config holds the demo card and optional Gold Quant Bot integration settings.
type Config struct {
	CardButtonURL string         // https URL the Flex card's button opens
	Gold          GoldController // optional 2-way client to gold-quant-terminal
	OwnerUserID   string         // if set, restricts Gold bot commands to this LINE userId
}

// Bot handles LINE events.
type Bot struct {
	replier Replier
	dedupe  Deduper
	store   Store
	cfg     Config
	log     *slog.Logger
}

// New creates a Bot.
func New(r Replier, d Deduper, s Store, cfg Config, log *slog.Logger) *Bot {
	return &Bot{replier: r, dedupe: d, store: s, cfg: cfg, log: log}
}

// maxEchoRunes keeps the echo reply well under LINE's text length limit.
const maxEchoRunes = 1000

// HandleEvents processes events one by one. A failure on one event is logged
// and does not stop the others.
func (b *Bot) HandleEvents(ctx context.Context, events []line.Event) {
	for _, ev := range events {
		b.handleEvent(ctx, ev)
	}
}

func (b *Bot) handleEvent(ctx context.Context, ev line.Event) {
	// 1. Dedupe: LINE may resend an event (e.g. after a timeout). If we already
	//    handled this webhookEventId, do nothing. Events without an ID cannot be deduped.
	if ev.WebhookEventID != "" {
		first, err := b.dedupe.FirstTime(ctx, ev.WebhookEventID)
		if err != nil {
			// Fail open: if we cannot tell, answer anyway. A rare duplicate
			// reply is better than silently dropping a user's message.
			b.log.Warn("dedupe check failed, processing anyway", "event_id", ev.WebhookEventID, "err", err)
		} else if !first {
			b.log.Info("duplicate event skipped", "event_id", ev.WebhookEventID, "redelivery", ev.DeliveryContext.IsRedelivery)
			return
		}
	}

	// 2. This demo only reacts to text messages. Other event types are ignored.
	if ev.Type != "message" || ev.Message == nil || ev.Message.Type != "text" {
		b.log.Debug("event ignored", "type", ev.Type)
		return
	}

	// 3. Save the message. If saving fails we still reply: the user should not
	//    be punished for our storage problem.
	rec := MessageRecord{UserID: ev.Source.UserID, Text: ev.Message.Text, At: time.Now()}
	if err := b.store.SaveMessage(ctx, rec); err != nil {
		b.log.Error("save message failed", "event_id", ev.WebhookEventID, "err", err)
	}

	// 4. Reply. We log event IDs, never message text (it may be personal data).
	if err := b.replier.Reply(ctx, ev.ReplyToken, b.buildReply(ctx, ev.Message.Text, ev.Source.UserID)); err != nil {
		b.log.Error("reply failed", "event_id", ev.WebhookEventID, "err", err)
	}
}

func (b *Bot) isAuthorizedOwner(userID string) bool {
	owner := strings.TrimSpace(b.cfg.OwnerUserID)
	return owner == "" || owner == strings.TrimSpace(userID)
}

// buildReply routes LINE chat commands:
//   - "พอร์ต" / "status" / "port"      -> Live Gold Quant portfolio Flex Card
//   - "หยุดบอท" / "pause" / "stop"      -> Pause automated trading on Gold Quant Bot
//   - "เปิดบอท" / "resume" / "start"    -> Resume automated trading on Gold Quant Bot
//   - "help" / "คำสั่ง"                 -> Command menu Flex Card
//   - "myid" / "ไอดี"                   -> Reply with sender's LINE User ID
//   - "card" / "flex" / "การ์ด"         -> Demo Flex card
//   - anything else                     -> Echo back as plain text
func (b *Bot) buildReply(ctx context.Context, text, userID string) any {
	cmd := strings.ToLower(strings.TrimSpace(text))
	switch cmd {
	case "card", "flex", "การ์ด":
		return line.NewInfoCard(line.InfoCard{
			Label:       "DEMO",
			Title:       "Flex Message card",
			Description: "This card is built in Go and replied through the LINE Messaging API.",
			ButtonLabel: "Open details",
			ButtonURL:   b.cfg.CardButtonURL,
		})
	case "myid", "ไอดี":
		if userID == "" {
			return line.NewTextMessage("ไม่พบ LINE User ID จากแชทนี้ (ลองทักในแชทส่วนตัว 1:1 กับบอท)")
		}
		return line.NewTextMessage("LINE User ID ของคุณคือ:\n" + userID)
	case "help", "คำสั่ง":
		return line.NewAlertCard(line.AlertCard{
			Event:       "COMMANDS",
			Title:       "คำสั่งควบคุม Gold Quant Bot",
			Description: "พิมพ์คำสั่งด้านล่างเพื่อดูยอดหรือคุมบอทจาก LINE ได้ทันที",
			Color:       "blue",
			Fields: []line.AlertField{
				{Name: "พอร์ต / status", Value: "ดูยอดตู้เซฟ พอร์ตบอท และแนว R1 สด"},
				{Name: "หยุดบอท / pause", Value: "หยุดเปิดไม้ใหม่อัตโนมัติชั่วคราว"},
				{Name: "เปิดบอท / resume", Value: "เปิดการทำงานบอทอัตโนมัติใหม่"},
				{Name: "myid / ไอดี", Value: "ดู LINE User ID ของคุณ"},
			},
		})
	case "พอร์ต", "status", "port":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ GOLD_API_BASE_URL ใน .env ของ Go Bot")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		card, err := b.cfg.Gold.GetPortfolioCard(ctx)
		if err != nil {
			b.log.Error("gold status fetch failed", "err", err)
			return line.NewTextMessage("ดึงข้อมูลจาก Gold Quant Bot ไม่สำเร็จ (ตรวจสอบว่าเซิร์ฟเวอร์ NestJS เปิดอยู่)")
		}
		return card
	case "หยุดบอท", "pause", "stop":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ GOLD_API_BASE_URL ใน .env ของ Go Bot")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		card, err := b.cfg.Gold.SetBotEnabled(ctx, false)
		if err != nil {
			b.log.Error("gold pause failed", "err", err)
			return line.NewTextMessage("สั่งหยุดบอทไม่สำเร็จ กรุณาลองใหม่")
		}
		return card
	case "เปิดบอท", "resume", "start":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ GOLD_API_BASE_URL ใน .env ของ Go Bot")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		card, err := b.cfg.Gold.SetBotEnabled(ctx, true)
		if err != nil {
			b.log.Error("gold resume failed", "err", err)
			return line.NewTextMessage("สั่งเปิดบอทไม่สำเร็จ กรุณาลองใหม่")
		}
		return card
	default:
		return line.NewTextMessage("You said: " + truncate(text, maxEchoRunes))
	}
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
