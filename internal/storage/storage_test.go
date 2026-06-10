package storage_test

import (
	"context"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"intelligent-daily-report-analysis/internal/storage"
)

func newTestStore(t *testing.T) storage.Store {
	t.Helper()
	store, err := storage.New("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// ---- messages ----

func TestSaveAndListMessages(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	now := time.Now().Truncate(time.Second)
	msgs := []*storage.Message{
		{AuthorID: "uid1", AuthorName: "Alice", Content: "完成登录", ChatID: "c1", MsgType: "text", CreatedAt: now},
		{AuthorID: "uid2", AuthorName: "Bob", Content: "fix bug", ChatID: "c1", MsgType: "text", CreatedAt: now.Add(time.Minute)},
	}
	for _, m := range msgs {
		if err := store.SaveMessage(ctx, m); err != nil {
			t.Fatalf("SaveMessage: %v", err)
		}
	}

	got, err := store.ListMessages(ctx, now.Add(-time.Second), now.Add(time.Hour))
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d messages, want 2", len(got))
	}
	if got[0].AuthorName != "Alice" {
		t.Errorf("got author %q, want Alice", got[0].AuthorName)
	}
	if got[1].AuthorName != "Bob" {
		t.Errorf("got author %q, want Bob", got[1].AuthorName)
	}
}

func TestListMessages_TimeRange(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	base := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	_ = store.SaveMessage(ctx, &storage.Message{AuthorName: "Old", Content: "fix old", CreatedAt: base.Add(-48 * time.Hour), ChatID: "c", MsgType: "text", AuthorID: "u"})
	_ = store.SaveMessage(ctx, &storage.Message{AuthorName: "New", Content: "fix new", CreatedAt: base, ChatID: "c", MsgType: "text", AuthorID: "u"})

	got, _ := store.ListMessages(ctx, base.Add(-time.Second), base.Add(time.Hour))
	if len(got) != 1 || got[0].AuthorName != "New" {
		t.Errorf("time range filter failed: got %d messages", len(got))
	}
}

// ---- reports ----

func TestSaveAndListReports(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	now := time.Now().Truncate(time.Second)
	r := &storage.StoredReport{
		WeekStart: now.AddDate(0, 0, -7),
		WeekEnd:   now,
		Content:   "# 周报\n\n## Alice\n- 完成登录",
		CreatedAt: now,
	}
	if err := store.SaveReport(ctx, r); err != nil {
		t.Fatalf("SaveReport: %v", err)
	}

	reports, err := store.ListReports(ctx, 10)
	if err != nil {
		t.Fatalf("ListReports: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("got %d reports, want 1", len(reports))
	}
	if reports[0].Content != r.Content {
		t.Errorf("content mismatch")
	}
}

func TestListReports_OrderDesc(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for i, label := range []string{"first", "second", "third"} {
		_ = store.SaveReport(ctx, &storage.StoredReport{
			WeekStart: base.AddDate(0, 0, i*7-7),
			WeekEnd:   base.AddDate(0, 0, i*7),
			Content:   label,
			CreatedAt: base.AddDate(0, 0, i),
		})
	}

	reports, _ := store.ListReports(ctx, 10)
	if len(reports) != 3 {
		t.Fatalf("got %d reports, want 3", len(reports))
	}
	// most recent first
	if reports[0].Content != "third" {
		t.Errorf("expected most recent first, got %q", reports[0].Content)
	}
}

func TestGetReport(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	now := time.Now().Truncate(time.Second)
	_ = store.SaveReport(ctx, &storage.StoredReport{
		WeekStart: now.AddDate(0, 0, -7),
		WeekEnd:   now,
		Content:   "report content",
		CreatedAt: now,
	})

	all, _ := store.ListReports(ctx, 1)
	id := all[0].ID

	r, err := store.GetReport(ctx, id)
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if r == nil {
		t.Fatal("GetReport returned nil for existing report")
	}
	if r.Content != "report content" {
		t.Errorf("content mismatch: got %q", r.Content)
	}
}

func TestGetReport_NotFound(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	r, err := store.GetReport(ctx, 99999)
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if r != nil {
		t.Error("expected nil for non-existent report")
	}
}

func TestListReports_Limit(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		_ = store.SaveReport(ctx, &storage.StoredReport{
			WeekStart: base, WeekEnd: base, Content: "r", CreatedAt: base.Add(time.Duration(i) * time.Hour),
		})
	}

	reports, _ := store.ListReports(ctx, 3)
	if len(reports) != 3 {
		t.Errorf("limit not respected: got %d, want 3", len(reports))
	}
}
