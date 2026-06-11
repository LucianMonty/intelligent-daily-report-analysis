// Package refresher fetches the latest content of stored messages from the
// Feishu API before report generation, so that edited messages are reflected
// in the output. Only messages with a non-empty message_id are refreshed.
package refresher

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"intelligent-daily-report-analysis/internal/storage"
)

const maxConcurrency = 10

// Refresher re-fetches message content from the Feishu API and updates the
// store when the message has been edited since it was first saved.
type Refresher struct {
	client *lark.Client
	store  storage.Store
}

func New(client *lark.Client, store storage.Store) *Refresher {
	return &Refresher{client: client, store: store}
}

// Refresh iterates over msgs, calls the Feishu GetMessage API for each entry
// that has a message_id, and writes back the updated content if the message
// has been edited. Errors per message are logged and do not abort the batch.
func (r *Refresher) Refresh(ctx context.Context, msgs []*storage.Message) {
	// Filter to only messages that have a Feishu message_id.
	var candidates []*storage.Message
	for _, m := range msgs {
		if m.MessageID != "" {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return
	}

	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup

	for _, m := range candidates {
		wg.Add(1)
		sem <- struct{}{}
		go func(m *storage.Message) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := r.refreshOne(ctx, m); err != nil {
				log.Printf("refresher: message %s: %v", m.MessageID, err)
			}
		}(m)
	}
	wg.Wait()
}

func (r *Refresher) refreshOne(ctx context.Context, m *storage.Message) error {
	resp, err := r.client.Im.Message.Get(ctx,
		larkim.NewGetMessageReqBuilder().
			MessageId(m.MessageID).
			Build())
	if err != nil {
		return fmt.Errorf("get message: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("get message: code=%d msg=%s", resp.Code, resp.Msg)
	}
	if resp.Data == nil || len(resp.Data.Items) == 0 {
		return nil
	}

	item := resp.Data.Items[0]
	// Skip if the message was not edited since it was first collected.
	if item.Updated == nil || !*item.Updated {
		return nil
	}
	if item.Body == nil || item.Body.Content == nil {
		return nil
	}

	msgType := m.MsgType
	if item.MsgType != nil {
		msgType = *item.MsgType
	}

	newText, err := extractText(msgType, *item.Body.Content)
	if err != nil {
		return fmt.Errorf("extract text: %w", err)
	}
	if newText == m.Content {
		return nil
	}

	log.Printf("refresher: updating message %s (was: %.60s)", m.MessageID, m.Content)
	return r.store.UpdateMessageContent(ctx, m.MessageID, newText)
}

// ---------- content extraction ----------

type textContent struct {
	Text string `json:"text"`
}

type postContent struct {
	ZhCn *postLang `json:"zh_cn"`
	EnUs *postLang `json:"en_us"`
	// Flat format (no language key).
	Title   string        `json:"title"`
	Content [][]postBlock `json:"content"`
}

type postLang struct {
	Title   string        `json:"title"`
	Content [][]postBlock `json:"content"`
}

type postBlock struct {
	Tag  string `json:"tag"`
	Text string `json:"text"`
}

func extractText(msgType, content string) (string, error) {
	switch msgType {
	case "text":
		var tc textContent
		if err := json.Unmarshal([]byte(content), &tc); err != nil {
			return "", fmt.Errorf("parse text: %w", err)
		}
		return tc.Text, nil
	case "post":
		return extractPostText(content)
	default:
		return "", fmt.Errorf("unsupported msg_type %q", msgType)
	}
}

func extractPostText(content string) (string, error) {
	var pc postContent
	if err := json.Unmarshal([]byte(content), &pc); err != nil {
		return "", fmt.Errorf("parse post: %w", err)
	}
	lang := pc.ZhCn
	if lang == nil {
		lang = pc.EnUs
	}
	if lang == nil && pc.Content != nil {
		lang = &postLang{Title: pc.Title, Content: pc.Content}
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
