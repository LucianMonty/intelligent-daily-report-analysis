package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Feishu   FeishuConfig   `yaml:"feishu"`
	LLM      LLMConfig      `yaml:"llm"`
	Skills   []SkillConfig  `yaml:"skills"`
	Schedule ScheduleConfig `yaml:"schedule"`
	Storage  StorageConfig  `yaml:"storage"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"` // default: ":8080"
}

type FeishuConfig struct {
	AppID             string   `yaml:"app_id"`
	AppSecret         string   `yaml:"app_secret"`
	VerificationToken string   `yaml:"verification_token"`
	EncryptKey        string   `yaml:"encrypt_key"`
	ReportChatID      string   `yaml:"report_chat_id"`
	MonitoredChatIDs  []string `yaml:"monitored_chat_ids"` // groups to collect from; empty = all
}

// LLMConfig configures the language model backend.
// provider "anthropic" uses the Anthropic Messages API.
// provider "openai"    uses the OpenAI Chat Completions API or any compatible endpoint
//
//	(DeepSeek, Qwen, Ollama, …) — set base_url accordingly.
type LLMConfig struct {
	Provider  string `yaml:"provider"` // "anthropic" | "openai"
	APIKey    string `yaml:"api_key"`
	Model     string `yaml:"model"`
	BaseURL   string `yaml:"base_url"`   // optional: override for OpenAI-compatible endpoints
	MaxTokens int    `yaml:"max_tokens"` // default: 4096
}

// SkillConfig defines a custom analysis task.
// system_prompt tells the LLM what to produce; the message list is always
// injected as the user turn automatically.
type SkillConfig struct {
	Name         string `yaml:"name"`
	SystemPrompt string `yaml:"system_prompt"`
}

type ScheduleConfig struct {
	ReportDay  string `yaml:"report_day"`
	ReportTime string `yaml:"report_time"`
	Timezone   string `yaml:"timezone"`
}

type StorageConfig struct {
	Driver string `yaml:"driver"`
	DSN    string `yaml:"dsn"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
