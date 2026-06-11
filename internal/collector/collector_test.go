package collector

import (
	"context"
	"testing"
	"time"

	"intelligent-daily-report-analysis/internal/storage"
)

// ---- mock store ----

type mockStore struct {
	saved []*storage.Message
}

func (m *mockStore) SaveMessage(_ context.Context, msg *storage.Message) error {
	m.saved = append(m.saved, msg)
	return nil
}
func (m *mockStore) UpdateMessageContent(_ context.Context, _, _ string) error { return nil }
func (m *mockStore) ListMessages(_ context.Context, _, _ time.Time) ([]*storage.Message, error) {
	return m.saved, nil
}
func (m *mockStore) SaveReport(_ context.Context, _ *storage.StoredReport) error { return nil }
func (m *mockStore) ListReports(_ context.Context, _ int) ([]*storage.StoredReport, error) {
	return nil, nil
}
func (m *mockStore) GetReport(_ context.Context, _ int64) (*storage.StoredReport, error) {
	return nil, nil
}
func (m *mockStore) SaveUserReport(_ context.Context, _ *storage.StoredUserReport) error { return nil }
func (m *mockStore) ListUserReports(_ context.Context, _ string, _ int) ([]*storage.StoredUserReport, error) {
	return nil, nil
}
func (m *mockStore) ListAllUserReports(_ context.Context, _ int) ([]*storage.StoredUserReport, error) {
	return nil, nil
}
func (m *mockStore) GetUserReport(_ context.Context, _ int64) (*storage.StoredUserReport, error) {
	return nil, nil
}
func (m *mockStore) DeleteReport(_ context.Context, _ int64) error     { return nil }
func (m *mockStore) DeleteUserReport(_ context.Context, _ int64) error { return nil }
func (m *mockStore) Close() error                                      { return nil }

// ---- isWorkRelated ----

func TestIsWorkRelated(t *testing.T) {
	cases := []struct {
		content string
		want    bool
	}{
		{"今日完成了用户登录功能", true},
		{"修复了一个 bug", true},
		{"deploy to production", true},
		{"fix: null pointer in handler", true},
		{"implement new feature", true},
		{"merged the PR", true},
		{"早上好大家！", false},
		{"今天天气不错", false},
		{"谁有空帮我看一下这个事", false},
		{"", false},
	}
	for _, tc := range cases {
		got := isWorkRelated(tc.content)
		if got != tc.want {
			t.Errorf("isWorkRelated(%q) = %v, want %v", tc.content, got, tc.want)
		}
	}
}

// ---- Ingest ----

func TestIngest_WorkRelated_Saved(t *testing.T) {
	store := &mockStore{}
	col := New(store)

	err := col.Ingest(context.Background(), IncomingMessage{
		AuthorID:   "uid1",
		AuthorName: "Alice",
		Content:    "今日完成了接口开发",
		ChatID:     "chat1",
		MsgType:    "text",
	})
	if err != nil {
		t.Fatalf("Ingest returned error: %v", err)
	}
	if len(store.saved) != 1 {
		t.Fatalf("expected 1 saved message, got %d", len(store.saved))
	}
	if store.saved[0].AuthorName != "Alice" {
		t.Errorf("unexpected author: %q", store.saved[0].AuthorName)
	}
}

func TestIngest_NonWorkRelated_Discarded(t *testing.T) {
	store := &mockStore{}
	col := New(store)

	err := col.Ingest(context.Background(), IncomingMessage{
		Content: "早上好！",
		MsgType: "text",
	})
	if err != nil {
		t.Fatalf("Ingest returned error: %v", err)
	}
	if len(store.saved) != 0 {
		t.Fatalf("expected 0 saved messages, got %d", len(store.saved))
	}
}
