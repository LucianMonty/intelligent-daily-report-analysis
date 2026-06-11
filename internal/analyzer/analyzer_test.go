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

// ---- Analyze ----

func TestAnalyze_EmptyMessages(t *testing.T) {
	ana := New(&mockProvider{})
	report, err := ana.Analyze(context.Background(), nil, func(string) string { return "unknown" })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Projects) != 0 || len(report.Glossary) != 0 || len(report.Solutions) != 0 {
		t.Error("expected empty report for empty message list")
	}
}

func TestAnalyze_ValidJSON(t *testing.T) {
	validJSON := `{
		"projects": [{"name":"认证系统","members":["Alice"],"items":["完成了接口开发"]}],
		"glossary": [{"term":"API","definition":"Application Programming Interface"}],
		"solutions": [{"problem":"登录慢","solution":"加了缓存","mentioned_by":"Alice"}]
	}`
	ana := New(&mockProvider{resp: validJSON})
	msgs := []*storage.Message{
		{AuthorID: "alice", AuthorName: "Alice", Content: "今日完成接口开发", CreatedAt: time.Now()},
	}
	nameFor := func(id string) string { return "Alice" }
	report, err := ana.Analyze(context.Background(), msgs, nameFor)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Projects) != 1 || report.Projects[0].Name != "认证系统" {
		t.Errorf("unexpected projects: %+v", report.Projects)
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
		{AuthorID: "alice", AuthorName: "Alice", Content: "deploy完成", CreatedAt: time.Now()},
	}
	_, err := ana.Analyze(context.Background(), msgs, func(string) string { return "Alice" })
	if err == nil {
		t.Error("expected error when LLM returns invalid JSON")
	}
}

func TestAnalyze_LLMError(t *testing.T) {
	ana := New(&mockProvider{err: context.DeadlineExceeded})
	msgs := []*storage.Message{{AuthorID: "bob", AuthorName: "Bob", Content: "fix bug", CreatedAt: time.Now()}}
	_, err := ana.Analyze(context.Background(), msgs, func(string) string { return "Bob" })
	if err == nil {
		t.Error("expected error when LLM fails")
	}
}

// ---- AnalyzeUser ----

func TestAnalyzeUser_EmptyMessages(t *testing.T) {
	ana := New(&mockProvider{})
	report, err := ana.AnalyzeUser(context.Background(), nil, "Alice")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(report.Projects) != 0 {
		t.Error("expected empty report for empty message list")
	}
}

func TestAnalyzeUser_ValidJSON(t *testing.T) {
	validJSON := `{"projects":[{"name":"认证系统","items":["完成登录模块","修复token验证bug"]}]}`
	ana := New(&mockProvider{resp: validJSON})
	msgs := []*storage.Message{
		{AuthorID: "alice", AuthorName: "Alice", Content: "完成登录模块开发", CreatedAt: time.Now()},
	}
	report, err := ana.AnalyzeUser(context.Background(), msgs, "Alice")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if report.AuthorName != "Alice" {
		t.Errorf("expected AuthorName Alice, got %q", report.AuthorName)
	}
	if len(report.Projects) != 1 || report.Projects[0].Name != "认证系统" {
		t.Errorf("unexpected projects: %+v", report.Projects)
	}
}

// ---- preprocessor integration: prompt contains message content ----

func TestAnalyze_PromptContainsMessages(t *testing.T) {
	var captured string
	ana := New(&captureProvider{out: &captured, resp: `{"projects":[],"glossary":[],"solutions":[]}`})

	msgs := []*storage.Message{
		{AuthorID: "alice", AuthorName: "Alice", Content: "完成了接口开发", CreatedAt: time.Date(2026, 6, 9, 10, 0, 0, 0, time.UTC)},
		{AuthorID: "bob", AuthorName: "Bob", Content: "fix: login bug", CreatedAt: time.Date(2026, 6, 9, 11, 0, 0, 0, time.UTC)},
	}
	nameFor := func(id string) string {
		switch id {
		case "alice":
			return "Alice"
		case "bob":
			return "Bob"
		}
		return id
	}
	_, _ = ana.Analyze(context.Background(), msgs, nameFor)
	for _, want := range []string{"Alice", "Bob", "完成了接口开发", "fix: login bug"} {
		if !strings.Contains(captured, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

type captureProvider struct {
	out  *string
	resp string
}

func (c *captureProvider) Complete(_ context.Context, _, user string) (string, error) {
	*c.out = user
	return c.resp, nil
}
