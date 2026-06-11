package llm

import (
	"context"
	"fmt"

	"intelligent-daily-report-analysis/internal/config"
)

// Provider is the minimal LLM capability the analyzer needs.
type Provider interface {
	// Complete sends a single-turn chat and returns the assistant's text.
	Complete(ctx context.Context, system, user string) (string, error)
}

// New returns an OpenAI-compatible Provider.
// Set base_url to redirect to any compatible endpoint (DeepSeek, Qwen, Ollama, etc.).
func New(cfg config.LLMConfig) (Provider, error) {
	switch cfg.Provider {
	case "openai":
		return newOpenAI(cfg), nil
	default:
		return nil, fmt.Errorf("unsupported llm provider %q (want \"openai\")", cfg.Provider)
	}
}
