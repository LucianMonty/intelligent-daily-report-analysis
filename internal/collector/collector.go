package collector

import (
	"context"
	"log"
	"strings"
	"time"

	"intelligent-daily-report-analysis/internal/storage"
)

// workKeywords are used to filter out non-work-related messages.
var workKeywords = []string{
	// 时间词（使用正式表述，避免"今天/昨天"在日常闲聊中误触发）
	"今日", "昨日", "本周",
	// 进度 / 状态
	"完成", "进行中", "进展", "搞定", "上线", "发版", "发布", "提交", "合并",
	"已完成", "已上线", "已发布", "已提交", "已修复", "待处理", "待确认",
	// 工作内容
	"开发", "修复", "优化", "部署", "联调", "测试", "回归", "排查", "调试",
	"设计", "需求", "方案", "评审", "对接", "跟进", "处理", "解决", "调研",
	"重构", "迁移", "接入", "集成", "封装", "适配", "升级", "切换",
	// 问题 / 障碍
	"问题", "故障", "报错", "异常", "阻塞", "延期", "风险", "事故",
	// 技术词
	"接口", "数据库", "缓存", "服务", "模块", "功能", "代码", "配置", "环境",
	// 英文
	"fix", "implement", "deploy", "review", "refactor", "bug", "feature",
	"pr", "merge", "release", "test", "debug", "hotfix", "rollback",
	"api", "service", "module", "config",
}

type IncomingMessage struct {
	MessageID  string // Feishu open-platform message ID (om_xxx)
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
		log.Printf("collector: skip non-work message from %s (chat=%s): %.60s", msg.AuthorName, msg.ChatID, msg.Content)
		return nil
	}
	log.Printf("collector: saving message from %s (chat=%s): %.60s", msg.AuthorName, msg.ChatID, msg.Content)
	return c.store.SaveMessage(ctx, &storage.Message{
		MessageID:  msg.MessageID,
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
