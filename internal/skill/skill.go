// Package skill runs user-defined analysis tasks over the collected messages.
// Each skill has a name and a system prompt; the message list is injected as
// the user turn. Skills run concurrently and return free-form text (Markdown,
// JSON, plain text — whatever the system prompt asks for).
package skill

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"intelligent-daily-report-analysis/internal/llm"
	"intelligent-daily-report-analysis/internal/storage"
)

// Skill is a single user-defined analysis task.
type Skill struct {
	Name         string
	SystemPrompt string
}

// Result holds the output of one skill execution.
type Result struct {
	Name   string
	Output string
	Err    error
}

// Runner executes a set of skills against a message list.
type Runner struct {
	provider llm.Provider
	skills   []*Skill
}

// NewRunner creates a Runner from the given provider and skill list.
// Skills with an empty name or system_prompt are silently skipped.
func NewRunner(provider llm.Provider, skills []*Skill) *Runner {
	valid := make([]*Skill, 0, len(skills))
	for _, s := range skills {
		if s.Name != "" && s.SystemPrompt != "" {
			valid = append(valid, s)
		}
	}
	return &Runner{provider: provider, skills: valid}
}

// Run executes all skills concurrently and returns one Result per skill.
// A failed skill records the error in Result.Err and does not block others.
func (r *Runner) Run(ctx context.Context, messages []*storage.Message) []Result {
	if len(r.skills) == 0 || len(messages) == 0 {
		return nil
	}

	input := formatMessages(messages)
	results := make([]Result, len(r.skills))
	var wg sync.WaitGroup

	for i, s := range r.skills {
		wg.Add(1)
		go func(i int, s *Skill) {
			defer wg.Done()
			output, err := r.provider.Complete(ctx, s.SystemPrompt, input)
			results[i] = Result{Name: s.Name, Output: output, Err: err}
		}(i, s)
	}

	wg.Wait()
	return results
}

// formatMessages renders the message list into a plain-text user turn that is
// fed to every skill prompt.
func formatMessages(messages []*storage.Message) string {
	var sb strings.Builder
	sb.WriteString("以下是团队本周的工作消息：\n\n")
	for _, m := range messages {
		fmt.Fprintf(&sb, "[%s] %s: %s\n",
			m.CreatedAt.Format("2006-01-02 15:04"), m.AuthorName, m.Content)
	}
	return sb.String()
}
