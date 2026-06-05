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
      │
      ▼
  Feishu Bot  ──── listens for daily reports & work messages
      │
      ▼
  Collector   ──── filters, attributes, and stores messages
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

## Features

| Feature | Description |
|---|---|
| Daily report ingestion | Captures structured standup messages from Feishu group chats |
| Ad-hoc message filtering | Identifies work-relevant messages outside the formal standup format |
| Per-member attribution | Associates each message with its author for individual summaries |
| Weekly rollup | Aggregates a full week of data into one coherent report |
| Term extraction | Detects technical terms, tools, and domain vocabulary |
| Solution extraction | Identifies problem → solution pairs mentioned in context |
| Auto-delivery | Posts the finished report back to Feishu on a schedule |

## Getting Started

### Prerequisites

- Go 1.21+
- A Feishu developer account with a bot application
- Claude API key (for LLM-assisted analysis)

### Installation

```bash
git clone https://github.com/your-org/intelligent-daily-report-analysis.git
cd intelligent-daily-report-analysis
go mod tidy
```

### Configuration

Copy the example config and fill in your credentials:

```bash
cp config.example.yaml config.yaml
```

```yaml
feishu:
  app_id: "cli_xxxxxxxxxxxxxxxx"
  app_secret: "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
  verification_token: "xxxxxxxxxxxxxxxxxxxxxxxx"
  encrypt_key: ""           # optional

claude:
  api_key: "sk-ant-..."
  model: "claude-opus-4-7"

schedule:
  report_day: "friday"      # day of week to generate and post the weekly report
  report_time: "18:00"      # local time (24h)
  timezone: "Asia/Shanghai"

storage:
  driver: "sqlite"          # sqlite | postgres
  dsn: "./data/reports.db"
```

### Running

```bash
go run ./cmd/server          # start the webhook server + scheduler
```

## Project Structure

```
.
├── cmd/
│   └── server/             # entry point
├── internal/
│   ├── bot/                # Feishu event subscription & message sending
│   ├── collector/          # message ingestion and filtering
│   ├── analyzer/           # LLM-assisted entity and term extraction
│   ├── reporter/           # weekly report + glossary + solution catalog rendering
│   └── storage/            # persistence layer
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
