package bot

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcontact "github.com/larksuite/oapi-sdk-go/v3/service/contact/v3"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"intelligent-daily-report-analysis/internal/collector"
)

// ---------- Feishu event payload (schema 2.0) ----------

type feishuEvent struct {
	Schema string         `json:"schema"`
	Header feishuHeader   `json:"header"`
	Event  feishuMsgEvent `json:"event"`
}

type feishuHeader struct {
	EventID   string `json:"event_id"`
	EventType string `json:"event_type"`
	Token     string `json:"token"`
}

// feishuMsgEvent matches the `event` body of im.message.receive_v1.
type feishuMsgEvent struct {
	Sender  feishuSender  `json:"sender"`
	Message feishuMessage `json:"message"`
}

type feishuSender struct {
	SenderID struct {
		OpenID  string `json:"open_id"`
		UserID  string `json:"user_id"`
		UnionID string `json:"union_id"`
	} `json:"sender_id"`
	SenderType string `json:"sender_type"`
}

type feishuMessage struct {
	MessageID   string `json:"message_id"`
	ChatID      string `json:"chat_id"`
	ChatType    string `json:"chat_type"`
	MessageType string `json:"message_type"`
	Content     string `json:"content"` // inner JSON, e.g. {"text":"..."} or post body
	CreateTime  string `json:"create_time"`
}

// ---------- message content types ----------

type feishuTextContent struct {
	Text string `json:"text"`
}

// feishuPostContent is the content JSON for message_type == "post".
// Feishu sends either zh_cn or en_us (or both); we prefer zh_cn.
type feishuPostContent struct {
	ZhCn *feishuPostLang `json:"zh_cn"`
	EnUs *feishuPostLang `json:"en_us"`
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
// It concatenates text/link blocks line by line, prefixed by the title if present.
func extractPostText(content string) (string, error) {
	var pc feishuPostContent
	if err := json.Unmarshal([]byte(content), &pc); err != nil {
		return "", fmt.Errorf("unmarshal post: %w", err)
	}
	lang := pc.ZhCn
	if lang == nil {
		lang = pc.EnUs
	}
	if lang == nil {
		return "", fmt.Errorf("post content has no language variant")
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
	client         *lark.Client
	collector      *collector.Collector
	verToken       string
	encryptKey     string
	monitoredChats map[string]struct{} // empty means monitor all chats

	nameCache nameCache

	seenMu   sync.Mutex
	seenEvts map[string]time.Time // event_id → received_at (TTL: 10 min)
}

func New(appID, appSecret, verificationToken, encryptKey string, monitoredChatIDs []string, col *collector.Collector) *Bot {
	chats := make(map[string]struct{}, len(monitoredChatIDs))
	for _, id := range monitoredChatIDs {
		chats[id] = struct{}{}
	}
	return &Bot{
		client:         lark.NewClient(appID, appSecret),
		collector:      col,
		verToken:       verificationToken,
		encryptKey:     encryptKey,
		monitoredChats: chats,
		nameCache:      nameCache{names: make(map[string]string)},
		seenEvts:       make(map[string]time.Time),
	}
}

// ServeHTTP handles Feishu webhook events pushed via Event Subscription.
// It acknowledges with 200 immediately to prevent retries, then processes asynchronously.
func (b *Bot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}

	// Decrypt if encrypt_key is configured.
	if b.encryptKey != "" {
		body, err = b.decryptPayload(body)
		if err != nil {
			log.Printf("bot: decrypt: %v", err)
			http.Error(w, "decrypt failed", http.StatusBadRequest)
			return
		}
	}

	// URL verification handshake (sent once when registering the webhook).
	var challenge struct {
		Challenge string `json:"challenge"`
		Token     string `json:"token"`
		Type      string `json:"type"`
	}
	if json.Unmarshal(body, &challenge) == nil && challenge.Type == "url_verification" {
		if b.verToken != "" && challenge.Token != b.verToken {
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"challenge": challenge.Challenge})
		return
	}

	var event feishuEvent
	if err := json.Unmarshal(body, &event); err != nil {
		http.Error(w, "parse event", http.StatusBadRequest)
		return
	}

	// Verify token on every event.
	if b.verToken != "" && event.Header.Token != b.verToken {
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}

	// ACK immediately — Feishu retries if it doesn't see 200 within 3 s.
	w.WriteHeader(http.StatusOK)

	if event.Header.EventType != "im.message.receive_v1" {
		return
	}

	// Deduplicate: Feishu may deliver the same event_id more than once on retry.
	if b.markSeen(event.Header.EventID) {
		return
	}

	msg := event.Event.Message

	// Only collect from explicitly configured chats; empty list = accept all.
	if len(b.monitoredChats) > 0 {
		if _, ok := b.monitoredChats[msg.ChatID]; !ok {
			return
		}
	}

	// Extract plain text from supported message types.
	var text string
	switch msg.MessageType {
	case "text":
		var tc feishuTextContent
		if err := json.Unmarshal([]byte(msg.Content), &tc); err != nil {
			log.Printf("bot: parse text content: %v", err)
			return
		}
		text = tc.Text
	case "post":
		text, err = extractPostText(msg.Content)
		if err != nil {
			log.Printf("bot: parse post content: %v", err)
			return
		}
	default:
		return
	}

	// Resolve display name from open_id via Contact API (cached).
	openID := event.Event.Sender.SenderID.OpenID
	authorName := b.resolveName(r.Context(), openID)

	if err := b.collector.Ingest(r.Context(), collector.IncomingMessage{
		AuthorID:   openID,
		AuthorName: authorName,
		Content:    text,
		ChatID:     msg.ChatID,
		MsgType:    msg.MessageType,
	}); err != nil {
		log.Printf("bot: ingest: %v", err)
	}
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

// resolveName looks up the display name for an open_id via the Contact API.
// Falls back to the open_id itself on any error.
func (b *Bot) resolveName(ctx context.Context, openID string) string {
	if openID == "" {
		return "unknown"
	}
	if name, ok := b.nameCache.get(openID); ok {
		return name
	}

	resp, err := b.client.Contact.User.Get(ctx,
		larkcontact.NewGetUserReqBuilder().
			UserId(openID).
			UserIdType(larkcontact.UserIdTypeOpenId).
			Build())
	if err != nil || resp.Code != 0 || resp.Data == nil || resp.Data.User == nil || resp.Data.User.Name == nil {
		return openID
	}

	name := *resp.Data.User.Name
	b.nameCache.set(openID, name)
	return name
}

// decryptPayload decrypts a Feishu AES-256-CBC encrypted event body.
// Feishu key derivation: key = sha256(encryptKey), IV = first 16 bytes of ciphertext.
func (b *Bot) decryptPayload(body []byte) ([]byte, error) {
	var ep struct {
		Encrypt string `json:"encrypt"`
	}
	if err := json.Unmarshal(body, &ep); err != nil || ep.Encrypt == "" {
		return nil, fmt.Errorf("expected {\"encrypt\":\"...\"} payload")
	}

	raw, err := base64.StdEncoding.DecodeString(ep.Encrypt)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	if len(raw) < aes.BlockSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	hash := sha256.Sum256([]byte(b.encryptKey))
	block, err := aes.NewCipher(hash[:])
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}

	iv, ciphertext := raw[:aes.BlockSize], raw[aes.BlockSize:]
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(ciphertext, ciphertext)

	// Remove PKCS7 padding.
	if len(ciphertext) == 0 {
		return nil, fmt.Errorf("empty plaintext")
	}
	padLen := int(ciphertext[len(ciphertext)-1])
	if padLen == 0 || padLen > aes.BlockSize || padLen > len(ciphertext) {
		return nil, fmt.Errorf("invalid PKCS7 padding")
	}
	return ciphertext[:len(ciphertext)-padLen], nil
}

// ---------- name cache ----------

type nameCache struct {
	mu    sync.RWMutex
	names map[string]string
}

func (c *nameCache) get(id string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	n, ok := c.names[id]
	return n, ok
}

func (c *nameCache) set(id, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.names[id] = name
}
