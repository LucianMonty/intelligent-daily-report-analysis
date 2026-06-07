# Intelligent Daily Report Analysis

A Feishu (Lark) bot-powered tool that collects team members' daily standups and work-related messages, then automatically generates structured weekly reports with technical term glossaries and solution summaries.

## Overview

Engineering teams often communicate valuable technical insights through daily reports and ad-hoc work discussions. This tool captures that knowledge at the source — the Feishu group chat — and turns the raw stream of messages into actionable artifacts every week:

- **Weekly Report** — a consolidated summary of what each team member worked on
- **Glossary** — technical terms, acronyms, and concepts mentioned across the week
- **Solution Catalog** — recurring problems and the approaches used to solve them

## How It Works

```
Feishu Group Chat
      │  (all messages, real-time)
      ▼
  Event Subscription ──── Feishu pushes im.message.receive_v1 to your webhook
      │
      ▼
  Feishu Bot  ──── verifies signature, decrypts payload, deduplicates events
      │
      ▼
  Collector   ──── filters work-relevant messages, attributes to authors
      │
      ▼
  Analyzer    ──── extracts entities, terms, and patterns (LLM-assisted)
      │
      ▼
  Reporter    ──── renders weekly report + glossary + solution catalog
      │
      ▼
  Feishu Bot  ──── posts the report back to the group / DMs manager
```

### Real-time collection via Event Subscription

The bot uses Feishu's **Event Subscription** (事件订阅) mechanism, not polling. When anyone in a monitored group sends a message, Feishu immediately pushes an `im.message.receive_v1` event to your configured webhook URL. The bot ACKs within 3 seconds to suppress retries, deduplicates by `event_id`, and forwards work-relevant messages to the collector.

> **Important:** By default a bot in a group only receives events when it is @mentioned. To receive **all** messages from a group you must grant the `im:message` permission scope (not the narrower `im:message.group_at_msg:readonly`). See [Required Permissions](#required-permissions) below.

## Features

| Feature | Description |
|---|---|
| Real-time ingestion | Feishu pushes `im.message.receive_v1` events; no polling required |
| Work-message filtering | Heuristic keyword filter keeps signal-to-noise high |
| Per-member attribution | Resolves open_id → display name via Contact API |
| Group allow-list | Only collect from explicitly configured chat IDs |
| Event deduplication | Ignores duplicate event_id re-deliveries from Feishu |
| Encrypted events | Decrypts AES-256-CBC payloads when encrypt_key is configured |
| Weekly rollup | Aggregates a full week of data into one coherent report |
| Term extraction | Detects technical terms, tools, and domain vocabulary |
| Solution extraction | Identifies problem → solution pairs mentioned in context |
| Auto-delivery | Posts the finished report back to Feishu on a schedule |

## Getting Started

### Prerequisites

- Go 1.21+
- A Feishu developer account with a bot application
- An LLM API key — Anthropic, OpenAI, or any OpenAI-compatible provider (DeepSeek, Qwen, Ollama, …)
- A publicly reachable HTTPS URL for the webhook (e.g. via ngrok during development)

### Required Permissions

In the Feishu developer console, add the following **permission scopes** to your app:

| Scope | Why |
|---|---|
| `im:message` | Receive all messages in groups where the bot is a member |
| `contact:user.base:readonly` | Resolve open_id to display name |
| `im:message:send_as_bot` | Post the weekly report back to the group |

> Without `im:message` the bot only sees messages where it is @mentioned, which breaks silent standup collection.

### Installation

```bash
git clone https://github.com/your-org/intelligent-daily-report-analysis.git
cd intelligent-daily-report-analysis
go mod tidy
```

### Configuration

```bash
cp config.example.yaml config.yaml
```

```yaml
feishu:
  app_id: "cli_xxxxxxxxxxxxxxxx"
  app_secret: "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
  verification_token: "xxxxxxxxxxxxxxxxxxxxxxxx"
  encrypt_key: ""                  # must match the value in the developer console
  report_chat_id: "oc_xxxxxxxxxx"  # group to post weekly reports to
  monitored_chat_ids:              # collect from these chats only; empty = all chats the bot is in
    - "oc_xxxxxxxxxx"

# provider: "anthropic" or "openai" (covers any OpenAI-compatible endpoint)
llm:
  provider: "anthropic"
  api_key: "sk-ant-..."
  model: "claude-sonnet-4-6"
  base_url: ""      # leave empty for default; set for DeepSeek / Qwen / Ollama / etc.
  max_tokens: 4096

schedule:
  report_day: "friday"      # day of week to generate and post the weekly report
  report_time: "18:00"      # local time (24h)
  timezone: "Asia/Shanghai"

storage:
  driver: "sqlite"
  dsn: "./data/reports.db"
```

**OpenAI-compatible provider examples:**

| Provider | `provider` | `base_url` | `model` |
|---|---|---|---|
| Anthropic | `anthropic` | _(empty)_ | `claude-sonnet-4-6` |
| OpenAI | `openai` | _(empty)_ | `gpt-4o` |
| DeepSeek | `openai` | `https://api.deepseek.com/v1` | `deepseek-chat` |
| Qwen | `openai` | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `qwen-plus` |
| Ollama (local) | `openai` | `http://localhost:11434/v1` | `llama3` |

### Feishu Developer Console Setup

1. **Create the app** at [open.feishu.cn](https://open.feishu.cn), enable Bot capability.
2. **Add permissions**: `im:message`, `contact:user.base:readonly`, `im:message:send_as_bot`.
3. **Configure Event Subscription**:
   - URL: `https://<your-domain>/webhook/feishu`
   - Subscribe to the event: `im.message.receive_v1`
   - (Optional) Enable message encryption and set an Encrypt Key; copy it to `config.yaml`.
4. **Publish the app** and install it to your workspace.
5. **Add the bot to target group chats** — the bot must be a group member to receive events from it.

#### How to get a chat_id

Send any message to the group, then call the [Get Chat Info](https://open.feishu.cn/document/server-docs/group/chat/get) API, or run:

```bash
# list all groups the bot is in
curl -H "Authorization: Bearer <tenant_access_token>" \
  "https://open.feishu.cn/open-apis/im/v1/chats?page_size=20"
```

The `chat_id` field (e.g. `oc_xxxxxxxxxx`) is what you put in `monitored_chat_ids`.

### Running

```bash
go run ./cmd/server          # start the webhook server + scheduler
go run ./cmd/server -config /path/to/config.yaml -addr :9090
```

## Custom Skills

In addition to the built-in weekly report, you can define any number of custom analysis tasks in `config.yaml`. Each skill runs **concurrently** with the main analysis and its output is appended as a separate section.

```yaml
skills:
  - name: "事故复盘"
    system_prompt: |
      分析以下工作消息，识别本周发生的故障、事故或严重 Bug。
      以 Markdown 表格返回，列：事故描述 | 影响范围 | 处理结果 | 负责人。
      如果本周没有事故，返回"本周无事故"。

  - name: "技术债务"
    system_prompt: |
      识别消息中提到的技术债务、待优化项、TODO 或 FIXME。
      以 Markdown 列表返回，每条格式：**描述** — 提及人。
```

| Field | Description |
|---|---|
| `name` | Section title in the final report |
| `system_prompt` | Instructions for the LLM; the message list is injected automatically |

Skills use the same LLM provider as the main analysis. To disable a skill, remove its entry from the list.

## Project Structure

```
.
├── cmd/
│   └── server/             # entry point: wires all components, starts HTTP + cron
├── internal/
│   ├── bot/                # Feishu webhook receiver (event verify, decrypt, dedup) + sender
│   ├── collector/          # message ingestion and work-relevance filtering
│   ├── analyzer/           # built-in weekly report analysis (LLM → Report struct)
│   ├── skill/              # custom user-defined analysis tasks (concurrent, free-form output)
│   ├── llm/                # LLM provider abstraction (Anthropic + OpenAI-compatible)
│   ├── reporter/           # Markdown report renderer (built-in + skill sections)
│   ├── storage/            # SQLite/Postgres persistence (Store interface)
│   └── config/             # YAML config loader
├── config.example.yaml
└── README.md
```

## Output Example

### Weekly Report (excerpt)

> **Week of 2026-06-01**
>
> **Alice**
> - Migrated the auth service from JWT to PASETO; resolved clock-skew issues in the token validation middleware.
> - Investigated P95 latency regression in the recommendation API — root cause was N+1 query in the tag loader.
>
> **Bob**
> - Shipped the CSV export feature with streaming response to avoid memory pressure on large datasets.

### Glossary (excerpt)

| Term | Definition |
|---|---|
| PASETO | Platform-Agnostic Security Tokens — a safer alternative to JWT |
| N+1 query | A database anti-pattern where one query spawns N child queries |
| P95 latency | The 95th-percentile response time; a common SLO metric |

### Solution Catalog (excerpt)

| Problem | Solution | Mentioned by |
|---|---|---|
| Clock-skew in token validation | Added a configurable leeway window (±30 s) in the validator | Alice |
| Memory pressure on large CSV exports | Switched to chunked streaming response | Bob |

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feat/your-feature`)
3. Commit your changes
4. Open a pull request

## License

MIT
