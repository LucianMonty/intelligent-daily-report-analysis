package reporter

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"intelligent-daily-report-analysis/internal/analyzer"
	"intelligent-daily-report-analysis/internal/skill"
)

var funcMap = template.FuncMap{
	"join": strings.Join,
}

const reportTemplate = `# 周报 {{.WeekRange}}
{{range .Report.Projects}}
## {{.Name}}{{if .Members}}（{{join .Members "、"}}）{{end}}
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

const userReportTemplate = `# {{.AuthorName}} 个人周报 {{.WeekRange}}
{{range .Projects}}
## {{.Name}}
{{range .Items}}- {{.}}
{{end}}{{end}}`

type RenderInput struct {
	WeekRange    string
	Report       *analyzer.Report
	SkillResults []skill.Result
}

type UserRenderInput struct {
	WeekRange  string
	AuthorName string
	Projects   []analyzer.UserProjectGroup
}

type Reporter struct {
	tmpl     *template.Template
	userTmpl *template.Template
}

func New() (*Reporter, error) {
	tmpl, err := template.New("report").Funcs(funcMap).Parse(reportTemplate)
	if err != nil {
		return nil, err
	}
	userTmpl, err := template.New("user-report").Funcs(funcMap).Parse(userReportTemplate)
	if err != nil {
		return nil, err
	}
	return &Reporter{tmpl: tmpl, userTmpl: userTmpl}, nil
}

func (r *Reporter) Render(input RenderInput) (string, error) {
	var buf bytes.Buffer
	if err := r.tmpl.Execute(&buf, input); err != nil {
		return "", err
	}

	for _, res := range input.SkillResults {
		if res.Err != nil {
			fmt.Fprintf(&buf, "\n\n---\n\n## %s\n\n> ⚠️ 分析失败：%v", res.Name, res.Err)
			continue
		}
		fmt.Fprintf(&buf, "\n\n---\n\n## %s\n\n%s", res.Name, res.Output)
	}

	return strings.TrimSpace(buf.String()), nil
}

func (r *Reporter) RenderUser(input UserRenderInput) (string, error) {
	var buf bytes.Buffer
	if err := r.userTmpl.Execute(&buf, input); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}
