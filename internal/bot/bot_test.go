package bot

import (
	"testing"
	"time"
)

// ---- markSeen ----

func TestMarkSeen_Deduplication(t *testing.T) {
	b := &Bot{seenEvts: make(map[string]time.Time)}
	// first call: not seen
	if b.markSeen("evt-001") {
		t.Error("first call should return false (not a duplicate)")
	}
	// second call: already seen
	if !b.markSeen("evt-001") {
		t.Error("second call should return true (duplicate)")
	}
}

func TestMarkSeen_DifferentEvents(t *testing.T) {
	b := &Bot{seenEvts: make(map[string]time.Time)}
	b.markSeen("evt-001")
	if b.markSeen("evt-002") {
		t.Error("different event should not be a duplicate")
	}
}

// ---- extractPostText ----

func TestExtractPostText(t *testing.T) {
	content := `{
		"zh_cn": {
			"title": "今日工作汇报",
			"content": [
				[{"tag":"text","text":"修复了登录 bug "},{"tag":"a","text":"PR#42","href":"http://example.com"}],
				[{"tag":"text","text":"完成了接口文档编写"}]
			]
		}
	}`
	got, err := extractPostText(content)
	if err != nil {
		t.Fatalf("extractPostText: %v", err)
	}
	for _, want := range []string{"今日工作汇报", "修复了登录 bug", "PR#42", "完成了接口文档编写"} {
		if !containsStr(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestExtractPostText_FallsBackToEnUs(t *testing.T) {
	content := `{"en_us":{"title":"","content":[[{"tag":"text","text":"deployed to prod"}]]}}`
	got, err := extractPostText(content)
	if err != nil {
		t.Fatalf("extractPostText: %v", err)
	}
	if !containsStr(got, "deployed to prod") {
		t.Errorf("expected en_us fallback, got %q", got)
	}
}

func TestExtractPostText_NoLanguage(t *testing.T) {
	_, err := extractPostText(`{}`)
	if err == nil {
		t.Error("expected error when no language variant present")
	}
}

func containsStr(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && stringContains(s, substr))
}

func stringContains(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
