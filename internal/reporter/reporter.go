package reporter

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"intelligent-daily-report-analysis/internal/analyzer"
	"intelligent-daily-report-analysis/internal/skill"
)

const reportTemplate = `# 周报 {{.WeekRange}}
{{range .Report.Members}}
## {{.Name}}
{{range .Items}}- {{.}}
{{end}}{{end}}
## 技术词汇表

| 术语 | 说明 |
|---|---|
{{- range .Report.Glossary}}
| {{.Term}} | {{.Definition}} |
{{- end}}

## 解决方案汇总

| 问题 | 解决方案 | 提及人 |
|---|---|---|
{{- range .Report.Solutions}}
| {{.Problem}} | {{.Solution}} | {{.MentionedBy}} |
{{- end}}`

type RenderInput struct {
	WeekRange    string
	Report       *analyzer.Report
	SkillResults []skill.Result // custom skill outputs appended after the main report
}

type Reporter struct {
	tmpl *template.Template
}

func New() (*Reporter, error) {
	tmpl, err := template.New("report").Parse(reportTemplate)
	if err != nil {
		return nil, err
	}
	return &Reporter{tmpl: tmpl}, nil
}

func (r *Reporter) Render(input RenderInput) (string, error) {
	var buf bytes.Buffer
	if err := r.tmpl.Execute(&buf, input); err != nil {
		return "", err
	}

	// Append each successful custom skill result as a separate section.
	for _, res := range input.SkillResults {
		if res.Err != nil {
			fmt.Fprintf(&buf, "\n\n---\n\n## %s\n\n> ⚠️ 分析失败：%v", res.Name, res.Err)
			continue
		}
		fmt.Fprintf(&buf, "\n\n---\n\n## %s\n\n%s", res.Name, res.Output)
	}

	return strings.TrimSpace(buf.String()), nil
}
