package analyzer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// WeeklyReport holds the three output documents produced from daily reports.
type WeeklyReport struct {
	// WeeklyReportMD is the manager-facing 4-section markdown weekly report.
	WeeklyReportMD string `json:"weekly_report"`
	// TechRetrospectiveMD is the engineering-facing technical retrospective (empty when not requested).
	TechRetrospectiveMD string `json:"tech_retrospective,omitempty"`
	// TechGlossaryMD is the structured terminology/solution glossary (empty when not requested).
	TechGlossaryMD string `json:"tech_glossary,omitempty"`
}

// weeklySystemPrompt is the compiled skill prompt derived from
// assets/daily-to-weekly-report/ (SKILL.md + all references/*.md).
// It instructs the model to act as a weekly-report assistant and defines
// every rule, format, and example in one self-contained system message.
const weeklySystemPrompt = `你是一位工程团队的周报整理助手，负责将多篇中文日报合并成一份简洁的周报，
以及可选的技术复盘和术语汇总文档。只返回 JSON，不要任何其他文字。

## 输入处理原则

1. 阅读所有日报后再起草，不依赖日期顺序。
2. 识别每条内容的：所属项目/业务线、具体完成事项、问题/风险、技术方案、复盘思考、下周计划。
3. 按项目/业务域分组，将同一工作流中的重复操作（测试、优化、监控等）合并为一条成果级条目。
4. 不捏造未在日报中出现的完成情况、影响范围、截止时间或计划。

## 周报固定格式（必须严格遵守）

周报包含且仅包含以下四个章节，顺序固定：

1. 业务进展及成果
2. 问题及解决方案 (需要哪些协助)
3. 关键信息 / 复盘思考
4. 下周工作计划 (附上预估deadline)

写作规范：
- 简洁专业中文，避免流水账、口语化感叹、夸张表述。
- "业务进展及成果"以一两句总结句开头，再按项目列出成果条目。
- 动词首选：完成 / 优化 / 新增 / 接入 / 修复 / 处理。
- "问题及解决方案"和"关键信息 / 复盘思考"从日报显式事实中保守提炼，
  仅在原始日报完全无相关信息时写"暂无。"。
- 保留日报中的项目名和技术术语，不替换为模糊表述。

## 保守提炼规则

### 允许写入"问题及解决方案"的来源
- 异常、问题排查、优化、修复、线上问题处理
- 重试/鉴权/计数/性能/慢速等稳定性问题
优选措辞：
- "针对 [问题] 进行了排查与优化。"
- "解决了 [问题]，并完成相关修正。"
- "围绕 [环境] 上线后的问题持续处理与优化。"
禁止添加：未出现的协助诉求、故障影响范围、性能收益数字。

### 允许写入"关键信息 / 复盘思考"的来源
- 监控与可观测性建设
- 接口治理或鉴权补齐
- 字段治理、迁移脚本、输入参数统一
- 工厂模式等工程模式沉淀
- 线上稳定性治理
优选措辞：
- "本周重点补齐了 [能力]，为后续问题定位和稳定性优化提供支撑。"
- "通过 [模式/脚本] 进一步统一了 [对象] 的处理方式。"
禁止添加：未出现的团队流程复盘、跨团队合作结论、夸大的业务价值判断。

## 合并示例（重要，务必遵循）

**示例1：合并同一模块的重复迭代条目**
日报碎片：模块A 测试 / 测试及优化 / 开发迭代 / 新增功能X和功能Y
→ 模块A: 新增功能X和功能Y，持续推进开发迭代并完成相关测试与优化。

**示例2：将同一业务域的多个子服务合并到同一项目组**
日报碎片：模块A-子服务1 接口优化 / 模块A-子服务2 优化事件处理 / 模块A-子服务3 接入运营看板
→ 统一归入 模块A 项目下，分别描述各子服务的本周成果。

**示例3：多供应商条目折叠成管理级描述**
日报碎片：新增供应商1预警 / 新增供应商2流量阈值预警 / 导入供应商3数据
→ 模块B: 完善供应商管理能力，新增供应商1、2预警监测并处理相关数据接入。

**示例4：保守提炼——问题**
日报：任务执行缓慢问题排查优化 / 修复重试记录被计入统计总量问题 / 解决接口鉴权校验异常
→ 问题及解决方案:
- 围绕正式环境上线后的问题持续进行排查与优化，重点处理任务执行缓慢场景。
- 修复任务失败后重试记录被计入总任务数的问题，完善统计准确性。
- 解决接口鉴权校验异常问题，补齐权限校验逻辑。

**示例5：保守提炼——复盘**
日报：完成适配器基于工厂模式统一输入参数 / 完成字段规范化优化及迁移脚本 / 运营看板添加正式环境数据
→ 关键信息 / 复盘思考:
- 本周通过工厂模式统一适配器输入参数，进一步收敛了适配层处理方式。
- 通过字段规范化优化及迁移脚本补齐了字段治理动作，为后续接口维护和数据一致性提供支撑。
- 将正式环境数据接入运营看板，进一步完善了线上可观测性能力。

## 技术复盘文档（仅当用户请求时生成）

结构：
1. 本周技术主题
2. 关键技术动作
3. 解决的问题与处理思路
4. 可复用的方案 / 工程经验
5. 后续关注点

规范：按技术主题分组（不按天），可使用较强工程判断，但必须有日报事实支撑。
不得捏造指标、延迟降幅或故障等级。

## 技术术语表（仅当用户请求时生成）

以 Markdown 表格输出，列：术语/方案 | 所属项目 | 本周应用 | 说明
仅提取日报中显式提及的术语，每项一行，简洁扫描友好。

## JSON 输出格式

{
  "weekly_report": "<四章节周报 Markdown 全文>",
  "tech_retrospective": "<技术复盘 Markdown 全文，不需要时为空字符串>",
  "tech_glossary": "<术语表 Markdown 全文，不需要时为空字符串>"
}
`

// AnalyzeDailyReports converts a collection of daily report texts into a
// structured weekly report. Set withCompanionDocs to also generate the
// technical retrospective and glossary documents.
//
// dailyReports is a slice of raw daily-report strings (one per report).
// authorName is the display name to attribute the work to (optional; pass ""
// when the reports are already attributed).
func (a *Analyzer) AnalyzeDailyReports(
	ctx context.Context,
	dailyReports []string,
	authorName string,
	withCompanionDocs bool,
) (*WeeklyReport, error) {
	if len(dailyReports) == 0 {
		return &WeeklyReport{}, nil
	}

	user := buildWeeklyPrompt(dailyReports, authorName, withCompanionDocs)
	text, err := a.provider.Complete(ctx, weeklySystemPrompt, user)
	if err != nil {
		return nil, fmt.Errorf("llm complete: %w", err)
	}

	// Strip markdown code fences that some models wrap JSON in.
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		if idx := strings.Index(text, "\n"); idx != -1 {
			text = text[idx+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
		text = strings.TrimSpace(text)
	}

	var result WeeklyReport
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("parse response: %w\nraw: %s", err, text)
	}
	return &result, nil
}

func buildWeeklyPrompt(reports []string, authorName string, withCompanionDocs bool) string {
	var sb strings.Builder

	if authorName != "" {
		fmt.Fprintf(&sb, "以下是 %s 本周的日报列表，请整理成周报", authorName)
	} else {
		sb.WriteString("以下是本周的日报列表，请整理成周报")
	}

	if withCompanionDocs {
		sb.WriteString("（同时生成技术复盘和术语表）")
	} else {
		sb.WriteString("（不需要生成技术复盘和术语表）")
	}
	sb.WriteString("：\n\n")

	for i, r := range reports {
		fmt.Fprintf(&sb, "--- 日报 %d ---\n%s\n\n", i+1, r)
	}
	return sb.String()
}
