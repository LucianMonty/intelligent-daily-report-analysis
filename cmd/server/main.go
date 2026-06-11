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
	"intelligent-daily-report-analysis/internal/refresher"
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
		cfg.Feishu.MonitoredChatIDs,
		col,
	)
	// resolver is the single source of truth for openID → display name.
	resolver := feishuBot.Resolver()
	ref := refresher.New(feishuBot.Client(), store)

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

		// Seed the resolver from stored names so it can resolve IDs that
		// haven't been seen in the current process lifetime.
		for _, m := range msgs {
			resolver.Seed(m.AuthorID, m.AuthorName)
		}

		// Refresh content for any messages edited since they were collected.
		ref.Refresh(ctx, msgs)

		nameFor := func(id string) string { return resolver.Resolve(ctx, id) }

		type builtinResult struct {
			report *analyzer.Report
			err    error
		}
		builtinCh := make(chan builtinResult, 1)
		go func() {
			r, e := ana.Analyze(ctx, msgs, nameFor)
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

	// runUserReports generates and saves per-user reports for [from, to].
	// When send is true the report is also delivered to the user via Feishu DM
	// (used by the scheduled cron job). Manual web-triggered calls pass false.
	runUserReports := func(ctx context.Context, from, to time.Time, send bool) error {
		weekRange := from.Format("2006-01-02") + " ~ " + to.Format("2006-01-02")
		now := time.Now().In(loc)

		msgs, err := store.ListMessages(ctx, from, to)
		if err != nil {
			return fmt.Errorf("list messages: %w", err)
		}

		// Seed stored names so the resolver has a warm starting point.
		for _, m := range msgs {
			resolver.Seed(m.AuthorID, m.AuthorName)
		}

		// Refresh content for any messages edited since they were collected.
		ref.Refresh(ctx, msgs)

		var wg sync.WaitGroup
		for authorID, authorMsgs := range groupByAuthor(msgs) {
			wg.Add(1)
			go func(aid string, aMsgs []*storage.Message) {
				defer wg.Done()
				// Re-resolve at generation time so stale fallback names stored
				// in the database are not used in the report.
				authorName := resolver.Resolve(ctx, aid)
				userReport, err := ana.AnalyzeUser(ctx, aMsgs, authorName)
				if err != nil {
					log.Printf("analyze user %s: %v", aid, err)
					return
				}
				userText, err := rep.RenderUser(reporter.UserRenderInput{
					WeekRange:  weekRange,
					AuthorName: userReport.AuthorName,
					Projects:   userReport.Projects,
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
				if send {
					if err := feishuBot.SendDirectMessage(ctx, aid, userText); err != nil {
						log.Printf("send user report to %s: %v", aid, err)
					}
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

		if err := runUserReports(ctx, weekStart, now, true); err != nil {
			log.Printf("user reports: %v", err)
		}
	})
	c.Start()
	defer c.Stop()

	// Start Feishu long connection in background; reconnects automatically.
	go func() {
		if err := feishuBot.Start(context.Background()); err != nil {
			log.Printf("feishu bot: %v", err)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Web-triggered user-report generation does not send via Feishu DM;
	// reports are saved to the database and visible in the UI only.
	webUserGenerator := func(ctx context.Context, from, to time.Time) error {
		return runUserReports(ctx, from, to, false)
	}
	webHandler := web.New(store, runReport, webUserGenerator, loc)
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
