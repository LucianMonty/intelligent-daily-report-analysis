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

const systemPrompt = "你是一个工程团队的周报助手，擅长从工作消息中提取关键信息并整理成结构化报告。只返回 JSON，不要任何其他文字。"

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
