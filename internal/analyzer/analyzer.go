package analyzer

import (
	"context"
	"encoding/json"
	"fmt"

	"intelligent-daily-report-analysis/internal/llm"
	"intelligent-daily-report-analysis/internal/preprocessor"
	"intelligent-daily-report-analysis/internal/storage"
)

// ProjectSummary is one project/business-line entry in the team weekly report.
type ProjectSummary struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
	Items   []string `json:"items"`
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

// Report is the team weekly report output from Analyze.
type Report struct {
	Projects  []ProjectSummary `json:"projects"`
	Glossary  []GlossaryItem   `json:"glossary"`
	Solutions []SolutionItem   `json:"solutions"`
}

// UserProjectGroup is one project's work items within a personal report.
type UserProjectGroup struct {
	Name  string   `json:"name"`
	Items []string `json:"items"`
}

// UserReport is the personal weekly report output from AnalyzeUser.
type UserReport struct {
	AuthorID   string
	AuthorName string
	Projects   []UserProjectGroup `json:"projects"`
}

// teamSystemPrompt instructs the model to produce a project-first, time-ordered team report.
const teamSystemPrompt = `你是一位工程团队的周报整理助手。输入消息已按日期（由远到近）和成员预分组，并标注了内容类型（进展/问题/方案/计划）。
请按以下要求生成团队周报：
1. 以项目/业务线为单位归组，识别服务名称、模块名称等作为项目依据；多人协作同一项目时合并到同一条目，不按人分组
2. 每个项目内的成果按时间线由远到近排列
3. 提取本周出现的技术术语和解决方案
只返回 JSON，不要任何其他文字。
JSON 格式：{"projects":[{"name":"...","members":["..."],"items":["..."]}],"glossary":[{"term":"...","definition":"..."}],"solutions":[{"problem":"...","solution":"...","mentioned_by":"..."}]}`

// userSystemPrompt instructs the model to produce a project-first, time-ordered personal report.
const userSystemPrompt = `你是一位工程团队的周报整理助手。输入消息是该成员本周的工作记录，已按日期（由远到近）预分组，并标注了内容类型（进展/问题/方案/计划）。
请按以下要求生成个人周报：
1. 识别并按项目/业务线分组（不同项目分别列出；若无明显项目特征则归入"综合工作"）
2. 每个项目内的成果按时间线由远到近排列
3. 内容简洁专业，优先使用"完成/优化/修复/新增/接入"等动词
只返回 JSON，不要任何其他文字。
JSON 格式：{"projects":[{"name":"...","items":["..."]}]}`

type Analyzer struct {
	provider llm.Provider
}

func New(provider llm.Provider) *Analyzer {
	return &Analyzer{provider: provider}
}

// Analyze generates the team weekly report from raw messages.
// nameFor maps author_id → display name and is used during pre-formatting;
// pass resolver.Resolve or a pre-built lookup function.
func (a *Analyzer) Analyze(ctx context.Context, messages []*storage.Message, nameFor func(string) string) (*Report, error) {
	if len(messages) == 0 {
		return &Report{}, nil
	}

	formatted := preprocessor.FormatTeam(messages, nameFor)
	prompt := fmt.Sprintf("以下是团队本周工作消息（已按日期和成员预分组）：\n\n%s\n\n请按规定格式整理成团队周报。", formatted)

	text, err := a.provider.Complete(ctx, teamSystemPrompt, prompt)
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
// authorName is the freshly-resolved display name (not the stored fallback).
func (a *Analyzer) AnalyzeUser(ctx context.Context, msgs []*storage.Message, authorName string) (*UserReport, error) {
	if len(msgs) == 0 {
		return &UserReport{}, nil
	}

	formatted := preprocessor.FormatUser(msgs, authorName)
	prompt := fmt.Sprintf("以下是 %s 本周的工作消息（已按日期预分组）：\n\n%s\n\n请按规定格式整理成个人周报。", authorName, formatted)

	text, err := a.provider.Complete(ctx, userSystemPrompt, prompt)
	if err != nil {
		return nil, fmt.Errorf("llm complete: %w", err)
	}

	var result struct {
		Projects []UserProjectGroup `json:"projects"`
	}
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("parse response: %w\nraw: %s", err, text)
	}
	return &UserReport{
		AuthorID:   msgs[0].AuthorID,
		AuthorName: authorName,
		Projects:   result.Projects,
	}, nil
}
