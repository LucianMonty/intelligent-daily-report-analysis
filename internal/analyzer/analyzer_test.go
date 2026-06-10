package analyzer

import (
	"context"
	"strings"
	"testing"
	"time"

	"intelligent-daily-report-analysis/internal/storage"
)

// ---- mock LLM provider ----

type mockProvider struct {
	resp string
	err  error
}

func (m *mockProvider) Complete(_ context.Context, _, _ string) (string, error) {
	return m.resp, m.err
}

// ---- buildPrompt ----

func TestBuildPrompt_ContainsMessages(t *testing.T) {
	msgs := []*storage.Message{
		{AuthorName: "Alice", Content: "完成了接口开发", CreatedAt: time.Date(2026, 6, 9, 10, 0, 0, 0, time.UTC)},
		{AuthorName: "Bob", Content: "fix: login bug", CreatedAt: time.Date(2026, 6, 9, 11, 0, 0, 0, time.UTC)},
	}
	prompt := buildPrompt(msgs)
	for _, want := range []string{"Alice", "Bob", "完成了接口开发", "fix: login bug"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("buildPrompt output missing %q", want)
		}
	}
}

// ---- Analyze ----

func TestAnalyze_EmptyMessages(t *testing.T) {
	ana := New(&mockProvider{})
	report, err := ana.Analyze(context.Background(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Members) != 0 || len(report.Glossary) != 0 || len(report.Solutions) != 0 {
		t.Error("expected empty report for empty message list")
	}
}

func TestAnalyze_ValidJSON(t *testing.T) {
	validJSON := `{
		"members": [{"name":"Alice","items":["完成了接口开发"]}],
		"glossary": [{"term":"API","definition":"Application Programming Interface"}],
		"solutions": [{"problem":"登录慢","solution":"加了缓存","mentioned_by":"Alice"}]
	}`
	ana := New(&mockProvider{resp: validJSON})
	msgs := []*storage.Message{
		{AuthorName: "Alice", Content: "今日完成接口开发", CreatedAt: time.Now()},
	}
	report, err := ana.Analyze(context.Background(), msgs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Members) != 1 || report.Members[0].Name != "Alice" {
		t.Errorf("unexpected members: %+v", report.Members)
	}
	if len(report.Glossary) != 1 || report.Glossary[0].Term != "API" {
		t.Errorf("unexpected glossary: %+v", report.Glossary)
	}
	if len(report.Solutions) != 1 || report.Solutions[0].MentionedBy != "Alice" {
		t.Errorf("unexpected solutions: %+v", report.Solutions)
	}
}

func TestAnalyze_InvalidJSONFromLLM(t *testing.T) {
	ana := New(&mockProvider{resp: "this is not json"})
	msgs := []*storage.Message{
		{AuthorName: "Alice", Content: "deploy完成", CreatedAt: time.Now()},
	}
	_, err := ana.Analyze(context.Background(), msgs)
	if err == nil {
		t.Error("expected error when LLM returns invalid JSON")
	}
}

func TestAnalyze_LLMError(t *testing.T) {
	ana := New(&mockProvider{err: context.DeadlineExceeded})
	msgs := []*storage.Message{{AuthorName: "Bob", Content: "fix bug", CreatedAt: time.Now()}}
	_, err := ana.Analyze(context.Background(), msgs)
	if err == nil {
		t.Error("expected error when LLM fails")
	}
}
