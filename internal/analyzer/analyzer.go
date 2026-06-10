package analyzer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"intelligent-daily-report-analysis/internal/llm"
	"intelligent-daily-report-analysis/internal/storage"
)

type Report struct {
	Members   []MemberSummary `json:"members"`
	Glossary  []GlossaryItem  `json:"glossary"`
	Solutions []SolutionItem  `json:"solutions"`
}

type MemberSummary struct {
	Name  string   `json:"name"`
	Items []string `json:"items"`
}

type GlossaryItem struct {
	Term       string `json:"term"`
	Definition string `json:"definition"`
}

type SolutionItem struct {
	Problem     string `json:"problem"`
	Solution    string `json:"solution"`
	MentionedBy string `json:"mentioned_by"`
}

// UserReport holds a single member's personal weekly summary.
type UserReport struct {
	AuthorID   string
	AuthorName string
	Items      []string `json:"items"`
}

const systemPrompt = "你是一个工程团队的周报助手，擅长从工作消息中提取关键信息并整理成结构化报告。只返回 JSON，不要任何其他文字。"

const userSystemPrompt = "你是工程团队的周报助手。请从以下消息中提取该成员本周的工作内容，整理成简洁条目列表。只返回 JSON，不要任何其他文字。"

type Analyzer struct {
	provider llm.Provider
}

func New(provider llm.Provider) *Analyzer {
	return &Analyzer{provider: provider}
}

func (a *Analyzer) Analyze(ctx context.Context, messages []*storage.Message) (*Report, error) {
	if len(messages) == 0 {
		return &Report{}, nil
	}

	text, err := a.provider.Complete(ctx, systemPrompt, buildPrompt(messages))
	if err != nil {
		return nil, fmt.Errorf("llm complete: %w", err)
	}

	var report Report
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		return nil, fmt.Errorf("parse response: %w\nraw: %s", err, text)
	}
	return &report, nil
}

// AnalyzeUser generates a personal weekly summary for a single author.
// All messages in msgs must belong to the same author.
func (a *Analyzer) AnalyzeUser(ctx context.Context, msgs []*storage.Message) (*UserReport, error) {
	if len(msgs) == 0 {
		return &UserReport{}, nil
	}
	text, err := a.provider.Complete(ctx, userSystemPrompt, buildUserPrompt(msgs))
	if err != nil {
		return nil, fmt.Errorf("llm complete: %w", err)
	}
	var result struct {
		Items []string `json:"items"`
	}
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("parse response: %w\nraw: %s", err, text)
	}
	return &UserReport{
		AuthorID:   msgs[0].AuthorID,
		AuthorName: msgs[0].AuthorName,
		Items:      result.Items,
	}, nil
}

func buildUserPrompt(msgs []*storage.Message) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "以下是 %s 本周发送的工作消息，请整理成个人周报条目：\n\n", msgs[0].AuthorName)
	sb.WriteString(`{"items":["..."]}`)
	sb.WriteString("\n\n消息列表：\n")
	for _, m := range msgs {
		fmt.Fprintf(&sb, "[%s] %s\n", m.CreatedAt.Format("2006-01-02 15:04"), m.Content)
	}
	return sb.String()
}

func buildPrompt(messages []*storage.Message) string {
	var sb strings.Builder
	sb.WriteString("以下是团队本周的工作消息，请分析并返回如下 JSON 格式的周报：\n\n")
	sb.WriteString(`{"members":[{"name":"...","items":["..."]}],"glossary":[{"term":"...","definition":"..."}],"solutions":[{"problem":"...","solution":"...","mentioned_by":"..."}]}`)
	sb.WriteString("\n\n消息列表：\n")
	for _, m := range messages {
		fmt.Fprintf(&sb, "[%s] %s: %s\n", m.CreatedAt.Format("2006-01-02 15:04"), m.AuthorName, m.Content)
	}
	return sb.String()
}
