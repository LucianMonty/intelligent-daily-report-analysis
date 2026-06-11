// Package preprocessor structures raw chat messages into annotated day blocks
// before they are handed to the LLM. It adds temporal context, classifies
// content intent, and groups messages by day and author so the model receives
// a compact, well-organized prompt.
package preprocessor

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"intelligent-daily-report-analysis/internal/storage"
)

var weekdayCN = map[time.Weekday]string{
	time.Monday:    "周一",
	time.Tuesday:   "周二",
	time.Wednesday: "周三",
	time.Thursday:  "周四",
	time.Friday:    "周五",
	time.Saturday:  "周六",
	time.Sunday:    "周日",
}

type contentLabel string

const (
	labelProgress contentLabel = "进展"
	labelProblem  contentLabel = "问题"
	labelSolution contentLabel = "方案"
	labelPlan     contentLabel = "计划"
)

// keyword sets ordered by specificity — plan and problem are checked before
// solution/progress to avoid misclassification of messages like "解决了问题".
var planKW = []string{"下周", "下一步", "计划", "待处理", "待确认", "预计", "安排", "todo"}
var problemKW = []string{"问题", "故障", "报错", "异常", "阻塞", "排查", "调试", "debug", "error"}
var solutionKW = []string{"解决", "修复", "hotfix", "fix:", "fix "}

func classifyContent(content string) contentLabel {
	lower := strings.ToLower(content)
	if containsAny(lower, planKW) {
		return labelPlan
	}
	if containsAny(lower, problemKW) {
		return labelProblem
	}
	if containsAny(lower, solutionKW) {
		return labelSolution
	}
	return labelProgress
}

func containsAny(s string, kws []string) bool {
	for _, kw := range kws {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

type dayKey struct{ year, month, day int }

func toDayKey(t time.Time) dayKey {
	return dayKey{t.Year(), int(t.Month()), t.Day()}
}

// FormatTeam structures messages as a team-view annotated block for LLM input.
// Output is grouped by day (oldest → newest), then by author within each day.
// nameFor maps author_id → display name; it is called once per unique author.
func FormatTeam(msgs []*storage.Message, nameFor func(string) string) string {
	if len(msgs) == 0 {
		return ""
	}
	sorted := sortedCopy(msgs)
	loc := sorted[0].CreatedAt.Location()

	dayOrder, byDay := groupByDay(sorted)

	var sb strings.Builder
	for _, dk := range dayOrder {
		date := time.Date(dk.year, time.Month(dk.month), dk.day, 0, 0, 0, 0, loc)
		fmt.Fprintf(&sb, "### %s（%s）\n\n", date.Format("2006-01-02"), weekdayCN[date.Weekday()])

		authorOrder, byAuthor := groupByAuthor(byDay[dk])
		for _, aid := range authorOrder {
			name := nameFor(aid)
			fmt.Fprintf(&sb, "**%s**\n", name)
			for _, m := range byAuthor[aid] {
				label := classifyContent(m.Content)
				fmt.Fprintf(&sb, "- [%s][%s] %s\n", m.CreatedAt.Format("15:04"), label, m.Content)
			}
			sb.WriteString("\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

// FormatUser structures messages as a personal-view annotated block for LLM input.
// Output is grouped by day (oldest → newest).
func FormatUser(msgs []*storage.Message, authorName string) string {
	if len(msgs) == 0 {
		return ""
	}
	sorted := sortedCopy(msgs)
	loc := sorted[0].CreatedAt.Location()

	dayOrder, byDay := groupByDay(sorted)

	var sb strings.Builder
	fmt.Fprintf(&sb, "成员：%s\n\n", authorName)
	for _, dk := range dayOrder {
		date := time.Date(dk.year, time.Month(dk.month), dk.day, 0, 0, 0, 0, loc)
		fmt.Fprintf(&sb, "### %s（%s）\n\n", date.Format("2006-01-02"), weekdayCN[date.Weekday()])
		for _, m := range byDay[dk] {
			label := classifyContent(m.Content)
			fmt.Fprintf(&sb, "- [%s][%s] %s\n", m.CreatedAt.Format("15:04"), label, m.Content)
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String())
}

func sortedCopy(msgs []*storage.Message) []*storage.Message {
	out := make([]*storage.Message, len(msgs))
	copy(out, msgs)
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func groupByDay(msgs []*storage.Message) ([]dayKey, map[dayKey][]*storage.Message) {
	order := []dayKey{}
	byDay := map[dayKey][]*storage.Message{}
	for _, m := range msgs {
		dk := toDayKey(m.CreatedAt)
		if _, ok := byDay[dk]; !ok {
			order = append(order, dk)
		}
		byDay[dk] = append(byDay[dk], m)
	}
	return order, byDay
}

func groupByAuthor(msgs []*storage.Message) ([]string, map[string][]*storage.Message) {
	order := []string{}
	byAuthor := map[string][]*storage.Message{}
	for _, m := range msgs {
		if _, ok := byAuthor[m.AuthorID]; !ok {
			order = append(order, m.AuthorID)
		}
		byAuthor[m.AuthorID] = append(byAuthor[m.AuthorID], m)
	}
	return order, byAuthor
}
