package bot

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"testing"
	"time"
)

// ---- decryptPayload ----

// encrypt produces a Feishu-style AES-256-CBC encrypted payload for testing.
func encrypt(key, plaintext string) (string, error) {
	hash := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(hash[:])
	if err != nil {
		return "", err
	}
	// PKCS7 pad
	padLen := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := make([]byte, len(plaintext)+padLen)
	copy(padded, plaintext)
	for i := len(plaintext); i < len(padded); i++ {
		padded[i] = byte(padLen)
	}

	raw := make([]byte, aes.BlockSize+len(padded))
	iv := raw[:aes.BlockSize]
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(raw[aes.BlockSize:], padded)
	return base64.StdEncoding.EncodeToString(raw), nil
}

func TestDecryptPayload(t *testing.T) {
	const key = "test-encrypt-key"
	const want = `{"schema":"2.0","header":{},"event":{}}`

	ciphertext, err := encrypt(key, want)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}

	payload, _ := json.Marshal(map[string]string{"encrypt": ciphertext})
	b := &Bot{encryptKey: key}
	got, err := b.decryptPayload(payload)
	if err != nil {
		t.Fatalf("decryptPayload: %v", err)
	}
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDecryptPayload_InvalidBase64(t *testing.T) {
	b := &Bot{encryptKey: "key"}
	payload, _ := json.Marshal(map[string]string{"encrypt": "!!!not-base64!!!"})
	_, err := b.decryptPayload(payload)
	if err == nil {
		t.Error("expected error for invalid base64")
	}
}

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
