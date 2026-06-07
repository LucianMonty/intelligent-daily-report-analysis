package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	_ "modernc.org/sqlite"

	"intelligent-daily-report-analysis/internal/analyzer"
	"intelligent-daily-report-analysis/internal/bot"
	"intelligent-daily-report-analysis/internal/collector"
	"intelligent-daily-report-analysis/internal/config"
	"intelligent-daily-report-analysis/internal/llm"
	"intelligent-daily-report-analysis/internal/reporter"
	"intelligent-daily-report-analysis/internal/skill"
	"intelligent-daily-report-analysis/internal/storage"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "config file path")
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	store, err := storage.New(cfg.Storage.Driver, cfg.Storage.DSN)
	if err != nil {
		log.Fatalf("open storage: %v", err)
	}
	defer store.Close()

	col := collector.New(store)

	provider, err := llm.New(cfg.LLM)
	if err != nil {
		log.Fatalf("init llm: %v", err)
	}
	ana := analyzer.New(provider)

	// Build skill runner from config.
	skillRunner := skill.NewRunner(provider, configSkills(cfg.Skills))
	if n := len(cfg.Skills); n > 0 {
		log.Printf("loaded %d custom skill(s): %s", n, skillNames(cfg.Skills))
	}

	rep, err := reporter.New()
	if err != nil {
		log.Fatalf("init reporter: %v", err)
	}

	feishuBot := bot.New(
		cfg.Feishu.AppID,
		cfg.Feishu.AppSecret,
		cfg.Feishu.VerificationToken,
		cfg.Feishu.EncryptKey,
		cfg.Feishu.MonitoredChatIDs,
		col,
	)

	loc, err := time.LoadLocation(cfg.Schedule.Timezone)
	if err != nil {
		log.Fatalf("load timezone: %v", err)
	}

	c := cron.New(cron.WithLocation(loc))
	cronExpr := weekdayCron(cfg.Schedule.ReportDay, cfg.Schedule.ReportTime)
	c.AddFunc(cronExpr, func() {
		ctx := context.Background()
		now := time.Now().In(loc)
		weekStart := now.AddDate(0, 0, -7)

		msgs, err := store.ListMessages(ctx, weekStart, now)
		if err != nil {
			log.Printf("list messages: %v", err)
			return
		}

		// Built-in weekly report and custom skills run concurrently.
		type builtinResult struct {
			report *analyzer.Report
			err    error
		}
		builtinCh := make(chan builtinResult, 1)
		go func() {
			r, err := ana.Analyze(ctx, msgs)
			builtinCh <- builtinResult{r, err}
		}()

		skillResults := skillRunner.Run(ctx, msgs)
		builtin := <-builtinCh

		if builtin.err != nil {
			log.Printf("analyze: %v", builtin.err)
			return
		}

		text, err := rep.Render(reporter.RenderInput{
			WeekRange:    weekStart.Format("2006-01-02") + " ~ " + now.Format("2006-01-02"),
			Report:       builtin.report,
			SkillResults: skillResults,
		})
		if err != nil {
			log.Printf("render: %v", err)
			return
		}

		if cfg.Feishu.ReportChatID != "" {
			if err := feishuBot.SendMessage(ctx, cfg.Feishu.ReportChatID, text); err != nil {
				log.Printf("send report: %v", err)
			}
		} else {
			log.Printf("weekly report (no chat_id configured):\n%s", text)
		}
	})
	c.Start()
	defer c.Stop()

	mux := http.NewServeMux()
	mux.Handle("/webhook/feishu", feishuBot)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	log.Printf("server listening on %s", *addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatalf("server: %v", err)
	}
}

// configSkills converts config.SkillConfig slice to skill.Skill pointers.
func configSkills(cfgs []config.SkillConfig) []*skill.Skill {
	out := make([]*skill.Skill, len(cfgs))
	for i, c := range cfgs {
		out[i] = &skill.Skill{Name: c.Name, SystemPrompt: c.SystemPrompt}
	}
	return out
}

func skillNames(cfgs []config.SkillConfig) string {
	names := make([]string, len(cfgs))
	for i, c := range cfgs {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

// weekdayCron builds a cron expression from a weekday name and "HH:MM" time string.
func weekdayCron(day, t string) string {
	var hour, min int
	fmt.Sscanf(t, "%d:%d", &hour, &min)
	days := map[string]int{
		"sunday": 0, "monday": 1, "tuesday": 2, "wednesday": 3,
		"thursday": 4, "friday": 5, "saturday": 6,
	}
	return fmt.Sprintf("%d %d * * %d", min, hour, days[strings.ToLower(day)])
}
