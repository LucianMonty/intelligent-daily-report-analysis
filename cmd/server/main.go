package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	_ "github.com/lib/pq" // Postgres driver
	"github.com/robfig/cron/v3"
	_ "modernc.org/sqlite" // SQLite driver

	"intelligent-daily-report-analysis/internal/analyzer"
	"intelligent-daily-report-analysis/internal/bot"
	"intelligent-daily-report-analysis/internal/collector"
	"intelligent-daily-report-analysis/internal/config"
	"intelligent-daily-report-analysis/internal/llm"
	"intelligent-daily-report-analysis/internal/reporter"
	"intelligent-daily-report-analysis/internal/skill"
	"intelligent-daily-report-analysis/internal/storage"
	"intelligent-daily-report-analysis/internal/web"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "config file path")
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

	// runReport generates the team weekly report for [from, to], saves it, and returns the text.
	runReport := func(ctx context.Context, from, to time.Time) (string, error) {
		weekRange := from.Format("2006-01-02") + " ~ " + to.Format("2006-01-02")

		msgs, err := store.ListMessages(ctx, from, to)
		if err != nil {
			return "", fmt.Errorf("list messages: %w", err)
		}

		type builtinResult struct {
			report *analyzer.Report
			err    error
		}
		builtinCh := make(chan builtinResult, 1)
		go func() {
			r, e := ana.Analyze(ctx, msgs)
			builtinCh <- builtinResult{r, e}
		}()

		skillResults := skillRunner.Run(ctx, msgs)
		builtin := <-builtinCh

		if builtin.err != nil {
			return "", fmt.Errorf("analyze: %w", builtin.err)
		}

		text, err := rep.Render(reporter.RenderInput{
			WeekRange:    weekRange,
			Report:       builtin.report,
			SkillResults: skillResults,
		})
		if err != nil {
			return "", fmt.Errorf("render: %w", err)
		}

		if saveErr := store.SaveReport(ctx, &storage.StoredReport{
			WeekStart: from,
			WeekEnd:   to,
			Content:   text,
			CreatedAt: time.Now().In(loc),
		}); saveErr != nil {
			log.Printf("save report: %v", saveErr)
		}

		return text, nil
	}

	// runUserReports generates and sends per-user reports for [from, to].
	runUserReports := func(ctx context.Context, from, to time.Time) error {
		weekRange := from.Format("2006-01-02") + " ~ " + to.Format("2006-01-02")
		now := time.Now().In(loc)

		msgs, err := store.ListMessages(ctx, from, to)
		if err != nil {
			return fmt.Errorf("list messages: %w", err)
		}

		var wg sync.WaitGroup
		for authorID, authorMsgs := range groupByAuthor(msgs) {
			wg.Add(1)
			go func(aid string, aMsgs []*storage.Message) {
				defer wg.Done()
				userReport, err := ana.AnalyzeUser(ctx, aMsgs)
				if err != nil {
					log.Printf("analyze user %s: %v", aid, err)
					return
				}
				userText, err := rep.RenderUser(reporter.UserRenderInput{
					WeekRange:  weekRange,
					AuthorName: userReport.AuthorName,
					Items:      userReport.Items,
				})
				if err != nil {
					log.Printf("render user report %s: %v", aid, err)
					return
				}
				if saveErr := store.SaveUserReport(ctx, &storage.StoredUserReport{
					AuthorID:   aid,
					AuthorName: userReport.AuthorName,
					WeekStart:  from,
					WeekEnd:    to,
					Content:    userText,
					CreatedAt:  now,
				}); saveErr != nil {
					log.Printf("save user report %s: %v", aid, saveErr)
				}
				if err := feishuBot.SendDirectMessage(ctx, aid, userText); err != nil {
					log.Printf("send user report to %s: %v", aid, err)
				}
			}(authorID, authorMsgs)
		}
		wg.Wait()
		return nil
	}

	// Scheduled weekly report.
	c := cron.New(cron.WithLocation(loc))
	cronExpr := weekdayCron(cfg.Schedule.ReportDay, cfg.Schedule.ReportTime)
	c.AddFunc(cronExpr, func() {
		ctx := context.Background()
		now := time.Now().In(loc)
		weekStart := now.AddDate(0, 0, -7)

		text, err := runReport(ctx, weekStart, now)
		if err != nil {
			log.Printf("generate report: %v", err)
			return
		}
		if cfg.Feishu.ReportChatID != "" {
			if err := feishuBot.SendMessage(ctx, cfg.Feishu.ReportChatID, text); err != nil {
				log.Printf("send report: %v", err)
			}
		} else {
			log.Printf("weekly report (no chat_id configured):\n%s", text)
		}

		if err := runUserReports(ctx, weekStart, now); err != nil {
			log.Printf("user reports: %v", err)
		}
	})
	c.Start()
	defer c.Stop()

	mux := http.NewServeMux()
	mux.Handle("/webhook/feishu", feishuBot)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	webHandler := web.New(store, runReport, runUserReports, loc)
	webHandler.RegisterRoutes(mux)

	addr := cfg.Server.Addr
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("server listening on %s  (UI: http://localhost%s/ui)", addr, addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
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

// groupByAuthor partitions messages into per-author slices keyed by author_id.
func groupByAuthor(msgs []*storage.Message) map[string][]*storage.Message {
	m := make(map[string][]*storage.Message)
	for _, msg := range msgs {
		m[msg.AuthorID] = append(m[msg.AuthorID], msg)
	}
	return m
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
