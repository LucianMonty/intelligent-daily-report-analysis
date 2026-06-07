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

// New returns a Provider based on the config.
// provider: "anthropic" uses the Anthropic Messages API.
// provider: "openai"    uses any OpenAI-compatible Chat Completions API;
//
//	set base_url to redirect to DeepSeek, Qwen, Ollama, etc.
func New(cfg config.LLMConfig) (Provider, error) {
	switch cfg.Provider {
	case "anthropic":
		return newAnthropic(cfg), nil
	case "openai":
		return newOpenAI(cfg), nil
	default:
		return nil, fmt.Errorf("unsupported llm provider %q (want \"anthropic\" or \"openai\")", cfg.Provider)
	}
}
