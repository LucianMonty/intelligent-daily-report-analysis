package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkdispatcher "github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"

	"intelligent-daily-report-analysis/internal/collector"
	"intelligent-daily-report-analysis/internal/names"
)

// ---------- message content types ----------

type feishuTextContent struct {
	Text string `json:"text"`
}

// feishuPostContent is the content JSON for message_type == "post".
// Feishu sends either the language-wrapped format (zh_cn / en_us) or a flat
// format {"title":"...","content":[[...]]} depending on the client / API version.
type feishuPostContent struct {
	ZhCn *feishuPostLang `json:"zh_cn"`
	EnUs *feishuPostLang `json:"en_us"`
	// Flat format (seen when a bot is @mentioned; no language key).
	Title   string              `json:"title"`
	Content [][]feishuPostBlock `json:"content"`
}

type feishuPostLang struct {
	Title   string              `json:"title"`
	Content [][]feishuPostBlock `json:"content"`
}

type feishuPostBlock struct {
	Tag  string `json:"tag"`
	Text string `json:"text"`
}

// extractPostText extracts plain text from a Feishu rich-text (post) message.
// It handles both the language-wrapped format and the flat format that Feishu
// sends for @mention events.
func extractPostText(content string) (string, error) {
	var pc feishuPostContent
	if err := json.Unmarshal([]byte(content), &pc); err != nil {
		return "", fmt.Errorf("unmarshal post: %w", err)
	}

	// Prefer language-wrapped format; fall back to flat.
	lang := pc.ZhCn
	if lang == nil {
		lang = pc.EnUs
	}
	if lang == nil && pc.Content != nil {
		lang = &feishuPostLang{Title: pc.Title, Content: pc.Content}
	}
	if lang == nil {
		return "", fmt.Errorf("post content has no language variant (raw: %.200s)", content)
	}

	var sb strings.Builder
	if lang.Title != "" {
		sb.WriteString(lang.Title)
		sb.WriteString("\n")
	}
	for _, line := range lang.Content {
		for _, block := range line {
			if block.Tag == "text" || block.Tag == "a" {
				sb.WriteString(block.Text)
			}
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String()), nil
}

// ---------- Bot ----------

type Bot struct {
	appID     string
	appSecret string

	client         *lark.Client
	collector      *collector.Collector
	resolver       *names.Resolver
	monitoredChats map[string]struct{} // empty means monitor all chats
	disp           *larkdispatcher.EventDispatcher

	seenMu   sync.Mutex
	seenEvts map[string]time.Time // event_id → received_at (TTL: 10 min)
}

func New(appID, appSecret string, monitoredChatIDs []string, col *collector.Collector) *Bot {
	chats := make(map[string]struct{}, len(monitoredChatIDs))
	for _, id := range monitoredChatIDs {
		chats[id] = struct{}{}
	}
	client := lark.NewClient(appID, appSecret)
	b := &Bot{
		appID:          appID,
		appSecret:      appSecret,
		client:         client,
		collector:      col,
		resolver:       names.New(client),
		monitoredChats: chats,
		seenEvts:       make(map[string]time.Time),
	}
	// Long-connection mode: verification token and encrypt key are not used,
	// so both parameters must be empty strings per the SDK requirement.
	b.disp = larkdispatcher.NewEventDispatcher("", "").
		OnP2MessageReceiveV1(b.handleMessageReceive)
	return b
}

// Resolver exposes the bot's name resolver so callers (e.g. main) can use it
// as the single source of truth for openID → display name.
func (b *Bot) Resolver() *names.Resolver {
	return b.resolver
}

// Client exposes the underlying Feishu API client for use by other components
// (e.g. refresher) that share the same app credentials.
func (b *Bot) Client() *lark.Client {
	return b.client
}

// Start connects to Feishu via WebSocket long connection and blocks until ctx
// is cancelled or a non-recoverable error occurs. The SDK reconnects automatically.
func (b *Bot) Start(ctx context.Context) error {
	wsClient := larkws.NewClient(b.appID, b.appSecret,
		larkws.WithEventHandler(b.disp),
		larkws.WithLogLevel(larkcore.LogLevelInfo),
	)
	return wsClient.Start(ctx)
}

// handleMessageReceive is called by the SDK dispatcher for every
// im.message.receive_v1 event delivered over the WebSocket connection.
func (b *Bot) handleMessageReceive(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
	if event.Event == nil || event.Event.Message == nil || event.Event.Sender == nil {
		return nil
	}

	eventID := ""
	if event.EventV2Base != nil && event.EventV2Base.Header != nil {
		eventID = event.EventV2Base.Header.EventID
	}

	// Deduplicate: the SDK may re-deliver on reconnect.
	if eventID != "" && b.markSeen(eventID) {
		log.Printf("bot: duplicate event_id %s, skipping", eventID)
		return nil
	}

	msg := event.Event.Message
	sender := event.Event.Sender

	chatID := derefStr(msg.ChatId)
	msgType := derefStr(msg.MessageType)
	content := derefStr(msg.Content)

	log.Printf("bot: received message event_id=%s chat=%s type=%s", eventID, chatID, msgType)

	// Only collect from explicitly configured chats; empty list = accept all.
	if len(b.monitoredChats) > 0 {
		if _, ok := b.monitoredChats[chatID]; !ok {
			log.Printf("bot: skip message from unmonitored chat %s (monitored: %v)", chatID, monitoredKeys(b.monitoredChats))
			return nil
		}
	}

	// Extract plain text from supported message types.
	var text string
	var err error
	switch msgType {
	case "text":
		var tc feishuTextContent
		if err = json.Unmarshal([]byte(content), &tc); err != nil {
			return fmt.Errorf("parse text content: %w", err)
		}
		text = tc.Text
	case "post":
		text, err = extractPostText(content)
		if err != nil {
			return fmt.Errorf("parse post content: %w", err)
		}
	default:
		log.Printf("bot: skip unsupported message type %q in chat %s", msgType, chatID)
		return nil
	}

	openID := ""
	if sender.SenderId != nil && sender.SenderId.OpenId != nil {
		openID = *sender.SenderId.OpenId
	}

	// Warm the name cache for this chat in the background so the handler
	// returns quickly and the SDK ACK reaches Feishu before its retry window.
	// The first message from a new chat falls back to Contact API / open_id;
	// subsequent messages hit the cache once PreloadChat finishes.
	go b.resolver.PreloadChat(context.Background(), chatID)
	authorName := b.resolver.Resolve(ctx, openID)

	msgID := ""
	if msg.MessageId != nil {
		msgID = *msg.MessageId
	}
	if err := b.collector.Ingest(ctx, collector.IncomingMessage{
		MessageID:  msgID,
		AuthorID:   openID,
		AuthorName: authorName,
		Content:    text,
		ChatID:     chatID,
		MsgType:    msgType,
	}); err != nil {
		log.Printf("bot: ingest: %v", err)
	}
	return nil
}

// SendDirectMessage sends a text message directly to a user by open_id.
func (b *Bot) SendDirectMessage(ctx context.Context, openID, text string) error {
	content, _ := json.Marshal(map[string]string{"text": text})
	_, err := b.client.Im.Message.Create(ctx,
		larkim.NewCreateMessageReqBuilder().
			ReceiveIdType(larkim.CreateMessageV1ReceiveIDTypeOpenId).
			Body(larkim.NewCreateMessageReqBodyBuilder().
				ReceiveId(openID).
				MsgType(larkim.MsgTypeText).
				Content(string(content)).
				Build()).
			Build())
	if err != nil {
		return fmt.Errorf("send direct message: %w", err)
	}
	return nil
}

// SendMessage posts a text message to the given Feishu group chat.
func (b *Bot) SendMessage(ctx context.Context, chatID, text string) error {
	content, _ := json.Marshal(map[string]string{"text": text})
	_, err := b.client.Im.Message.Create(ctx,
		larkim.NewCreateMessageReqBuilder().
			ReceiveIdType(larkim.CreateMessageV1ReceiveIDTypeChatId).
			Body(larkim.NewCreateMessageReqBodyBuilder().
				ReceiveId(chatID).
				MsgType(larkim.MsgTypeText).
				Content(string(content)).
				Build()).
			Build())
	if err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	return nil
}

// ---------- helpers ----------

// markSeen returns true if the event_id was already processed.
// Old entries (>10 min) are evicted on each call.
func (b *Bot) markSeen(eventID string) bool {
	b.seenMu.Lock()
	defer b.seenMu.Unlock()

	if _, ok := b.seenEvts[eventID]; ok {
		return true
	}
	b.seenEvts[eventID] = time.Now()

	cutoff := time.Now().Add(-10 * time.Minute)
	for id, t := range b.seenEvts {
		if t.Before(cutoff) {
			delete(b.seenEvts, id)
		}
	}
	return false
}

// derefStr safely dereferences a *string, returning "" for nil.
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// monitoredKeys returns the keys of the monitored chats map as a slice (for logging).
func monitoredKeys(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
