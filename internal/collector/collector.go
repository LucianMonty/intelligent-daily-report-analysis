package collector

import (
	"context"
	"strings"
	"time"

	"intelligent-daily-report-analysis/internal/storage"
)

// workKeywords are used to filter out non-work-related messages.
var workKeywords = []string{
	"今日", "昨日", "完成", "进行中", "问题", "解决", "优化", "开发", "修复", "部署",
	"fix", "implement", "deploy", "review", "refactor", "bug", "feature", "pr", "merge",
}

type IncomingMessage struct {
	AuthorID   string
	AuthorName string
	Content    string
	ChatID     string
	MsgType    string
}

type Collector struct {
	store storage.Store
}

func New(store storage.Store) *Collector {
	return &Collector{store: store}
}

func (c *Collector) Ingest(ctx context.Context, msg IncomingMessage) error {
	if !isWorkRelated(msg.Content) {
		return nil
	}
	return c.store.SaveMessage(ctx, &storage.Message{
		AuthorID:   msg.AuthorID,
		AuthorName: msg.AuthorName,
		Content:    msg.Content,
		ChatID:     msg.ChatID,
		MsgType:    msg.MsgType,
		CreatedAt:  time.Now(),
	})
}

func isWorkRelated(content string) bool {
	lower := strings.ToLower(content)
	for _, kw := range workKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}
