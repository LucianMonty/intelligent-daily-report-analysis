package llm

import (
	"context"
	"fmt"

	"github.com/sashabaranov/go-openai"

	"intelligent-daily-report-analysis/internal/config"
)

type openaiProvider struct {
	client    *openai.Client
	model     string
	maxTokens int
}

func newOpenAI(cfg config.LLMConfig) *openaiProvider {
	ocfg := openai.DefaultConfig(cfg.APIKey)
	if cfg.BaseURL != "" {
		ocfg.BaseURL = cfg.BaseURL
	}
	maxTokens := cfg.MaxTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}
	return &openaiProvider{
		client:    openai.NewClientWithConfig(ocfg),
		model:     cfg.Model,
		maxTokens: maxTokens,
	}
}

func (p *openaiProvider) Complete(ctx context.Context, system, user string) (string, error) {
	resp, err := p.client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model: p.model,
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: system},
			{Role: openai.ChatMessageRoleUser, Content: user},
		},
		MaxTokens: p.maxTokens,
	})
	if err != nil {
		return "", fmt.Errorf("openai: %w", err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("openai: empty choices")
	}
	return resp.Choices[0].Message.Content, nil
}
