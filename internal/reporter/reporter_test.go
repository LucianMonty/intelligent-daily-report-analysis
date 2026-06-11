package reporter_test

import (
	"errors"
	"strings"
	"testing"

	"intelligent-daily-report-analysis/internal/analyzer"
	"intelligent-daily-report-analysis/internal/reporter"
	"intelligent-daily-report-analysis/internal/skill"
)

func TestRender_BasicReport(t *testing.T) {
	rep, err := reporter.New()
	if err != nil {
		t.Fatalf("reporter.New: %v", err)
	}

	report := &analyzer.Report{
		Projects: []analyzer.ProjectSummary{
			{
				Name:    "用户认证系统",
				Members: []string{"Alice", "Bob"},
				Items:   []string{"完成登录模块", "修复空指针异常", "部署到测试环境"},
			},
		},
		Glossary: []analyzer.GlossaryItem{
			{Term: "NPE", Definition: "Null Pointer Exception"},
		},
		Solutions: []analyzer.SolutionItem{
			{Problem: "空指针", Solution: "加了非空检查", MentionedBy: "Alice"},
		},
	}

	text, err := rep.Render(reporter.RenderInput{
		WeekRange: "2026-06-01 ~ 2026-06-07",
		Report:    report,
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	for _, want := range []string{
		"2026-06-01 ~ 2026-06-07",
		"用户认证系统",
		"Alice",
		"Bob",
		"完成登录模块",
		"部署到测试环境",
		"NPE",
		"Null Pointer Exception",
		"空指针",
		"加了非空检查",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered output missing %q", want)
		}
	}
}

func TestRenderUser_ProjectGrouped(t *testing.T) {
	rep, err := reporter.New()
	if err != nil {
		t.Fatalf("reporter.New: %v", err)
	}

	text, err := rep.RenderUser(reporter.UserRenderInput{
		WeekRange:  "2026-06-01 ~ 2026-06-07",
		AuthorName: "Alice",
		Projects: []analyzer.UserProjectGroup{
			{Name: "认证系统", Items: []string{"完成登录模块", "修复token验证"}},
			{Name: "订单服务", Items: []string{"优化查询性能"}},
		},
	})
	if err != nil {
		t.Fatalf("RenderUser: %v", err)
	}

	for _, want := range []string{
		"Alice", "2026-06-01 ~ 2026-06-07",
		"认证系统", "完成登录模块", "修复token验证",
		"订单服务", "优化查询性能",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered output missing %q", want)
		}
	}
}

func TestRender_SkillResultsAppended(t *testing.T) {
	rep, _ := reporter.New()

	text, err := rep.Render(reporter.RenderInput{
		WeekRange: "2026-06-01 ~ 2026-06-07",
		Report:    &analyzer.Report{},
		SkillResults: []skill.Result{
			{Name: "事故复盘", Output: "本周无事故"},
			{Name: "技术债务", Output: "## 债务清单\n- 旧的认证模块需要重写"},
		},
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(text, "事故复盘") {
		t.Error("skill section '事故复盘' not found in output")
	}
	if !strings.Contains(text, "本周无事故") {
		t.Error("skill output '本周无事故' not found")
	}
	if !strings.Contains(text, "技术债务") {
		t.Error("skill section '技术债务' not found")
	}
}

func TestRender_SkillErrorShown(t *testing.T) {
	rep, _ := reporter.New()

	text, err := rep.Render(reporter.RenderInput{
		WeekRange: "2026-06-01 ~ 2026-06-07",
		Report:    &analyzer.Report{},
		SkillResults: []skill.Result{
			{Name: "失败的技能", Err: errors.New("timeout")},
		},
	})
	if err != nil {
		t.Fatalf("Render should not error on skill failure: %v", err)
	}
	if !strings.Contains(text, "失败的技能") {
		t.Error("failed skill name not present in output")
	}
}
