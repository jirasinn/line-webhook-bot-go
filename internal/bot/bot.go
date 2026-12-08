// Package bot is the "what do we do with each LINE event" logic.
package bot

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jirasinn/line-webhook-bot-go/internal/line"
)

// Replier sends a reply. *line.Client satisfies it.
type Replier interface {
	Reply(ctx context.Context, replyToken string, messages ...any) error
}

// Deduper remembers event IDs so a redelivered webhook is not processed twice.
type Deduper interface {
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

// GoldController lets the LINE bot query and pause/resume/kill the trading terminal.
type GoldController interface {
	GetPortfolioCard(ctx context.Context) (line.FlexMessage, error)
	SetBotEnabled(ctx context.Context, enabled bool) (line.FlexMessage, error)
	TriggerKillSwitch(ctx context.Context, reason string, flatten bool) (line.FlexMessage, error)
}

// Config holds optional trading terminal integration settings.
type Config struct {
	CardButtonURL string
	Gold          GoldController
	OwnerUserID   string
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

// HandleEvents processes events one by one.
func (b *Bot) HandleEvents(ctx context.Context, events []line.Event) {
	for _, ev := range events {
		b.handleEvent(ctx, ev)
	}
}

func (b *Bot) handleEvent(ctx context.Context, ev line.Event) {
	if ev.WebhookEventID != "" {
		first, err := b.dedupe.FirstTime(ctx, ev.WebhookEventID)
		if err != nil {
			b.log.Warn("dedupe check failed, processing anyway", "event_id", ev.WebhookEventID, "err", err)
		} else if !first {
			b.log.Info("duplicate event skipped", "event_id", ev.WebhookEventID, "redelivery", ev.DeliveryContext.IsRedelivery)
			return
		}
	}

	if ev.Type != "message" || ev.Message == nil || ev.Message.Type != "text" {
		b.log.Debug("event ignored", "type", ev.Type)
		return
	}

	rec := MessageRecord{UserID: ev.Source.UserID, Text: ev.Message.Text, At: time.Now()}
	if err := b.store.SaveMessage(ctx, rec); err != nil {
		b.log.Error("save message failed", "event_id", ev.WebhookEventID, "err", err)
	}

	if err := b.replier.Reply(ctx, ev.ReplyToken, b.buildReply(ctx, ev.Message.Text, ev.Source.UserID)); err != nil {
		b.log.Error("reply failed", "event_id", ev.WebhookEventID, "err", err)
	}
}

func (b *Bot) isAuthorizedOwner(userID string) bool {
	owner := strings.TrimSpace(b.cfg.OwnerUserID)
	return owner != "" && owner == strings.TrimSpace(userID)
}

// buildReply routes clean 2-way LINE commands:
//   - "พอร์ต" / "status" / "port"      -> Live portfolio & bot status Flex Card
//   - "หยุดบอท" / "pause" / "stop"      -> Pause automated entries
//   - "เปิดบอท" / "resume" / "start"    -> Resume automated entries
//   - "/kill" / "kill" / "ฆ่าบอท"       -> Emergency kill switch (add "flatten" to close open positions)
//   - "คำสั่ง" / "help" / "เมนู"         -> Clean command menu Flex Card
//   - "myid" / "ไอดี"                   -> Silent utility to show LINE User ID
//   - anything else                     -> Helpful 1-line Thai hint (no noisy echo)
func (b *Bot) buildReply(ctx context.Context, text, userID string) any {
	cmd := strings.ToLower(strings.TrimSpace(text))
	switch cmd {
	case "myid", "ไอดี":
		if userID == "" {
			return line.NewTextMessage("ไม่พบ LINE User ID จากแชทนี้ (ลองทักในแชทส่วนตัว 1:1)")
		}
		return line.NewTextMessage("LINE User ID ของคุณคือ:\n" + userID)
	case "help", "คำสั่ง", "เมนู":
		return line.NewAlertCard(line.AlertCard{
			Event:       "เมนูคำสั่ง",
			Title:       "คำสั่งควบคุมบอทผ่าน LINE",
			Description: "พิมพ์คำสั่งด้านล่างเพื่อเช็กพอร์ตหรือสั่งงานบอทได้ทันที",
			Color:       "blue",
			Fields: []line.AlertField{
				{Name: "พอร์ต", Value: "ดูเงิน 2 กระเป๋า · สถานะบอท · กรอบเข้าซื้อ/ขาย"},
				{Name: "หยุดบอท", Value: "พักการเปิดไม้ใหม่ชั่วคราว (SL ยังทำงานปกติ)"},
				{Name: "เปิดบอท", Value: "ให้บอทกลับมาเฝ้ากราฟและเปิดไม้อัตโนมัติ"},
				{Name: "/kill", Value: "หยุดฉุกเฉิน + ยกเลิกออเดอร์ค้าง (พิมพ์ '/kill flatten' เพื่อปิดไม้ทันที)"},
				{Name: "คำสั่ง", Value: "แสดงเมนูคำสั่งนี้"},
			},
		})
	case "พอร์ต", "status", "port":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ API ของบอทในระบบ")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		card, err := b.cfg.Gold.GetPortfolioCard(ctx)
		if err != nil {
			b.log.Error("portfolio status fetch failed", "err", err)
			return line.NewTextMessage("ดึงข้อมูลพอร์ตไม่สำเร็จ (ตรวจสอบว่าเซิร์ฟเวอร์บอทเปิดอยู่)")
		}
		return card
	case "หยุดบอท", "pause", "stop":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ API ของบอทในระบบ")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		card, err := b.cfg.Gold.SetBotEnabled(ctx, false)
		if err != nil {
			b.log.Error("bot pause failed", "err", err)
			return line.NewTextMessage("สั่งหยุดบอทไม่สำเร็จ กรุณาลองใหม่")
		}
		return card
	case "เปิดบอท", "resume", "start":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ API ของบอทในระบบ")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		card, err := b.cfg.Gold.SetBotEnabled(ctx, true)
		if err != nil {
			b.log.Error("bot resume failed", "err", err)
			return line.NewTextMessage("สั่งเปิดบอทไม่สำเร็จ กรุณาลองใหม่")
		}
		return card
	case "/kill", "kill", "kill-switch", "ฆ่าบอท", "/kill flatten", "kill flatten":
		if b.cfg.Gold == nil {
			return line.NewTextMessage("ยังไม่ได้เชื่อมต่อ API ของบอทในระบบ")
		}
		if !b.isAuthorizedOwner(userID) {
			return line.NewTextMessage("บัญชีนี้สงวนสิทธิ์เฉพาะเจ้าของพอร์ตเท่านั้น")
		}
		flatten := strings.HasSuffix(cmd, "flatten")
		card, err := b.cfg.Gold.TriggerKillSwitch(ctx, "Emergency Kill Switch via LINE ("+cmd+")", flatten)
		if err != nil {
			b.log.Error("kill switch failed", "err", err)
			return line.NewTextMessage("สั่ง Emergency Kill Switch ไม่สำเร็จ กรุณาเช็กหน้าเว็บทันที")
		}
		return card
	default:
		return line.NewTextMessage("พิมพ์ 'พอร์ต' เพื่อดูสถานะ · 'หยุดบอท' / 'เปิดบอท' หรือ 'คำสั่ง'")
	}
}
