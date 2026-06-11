// Package web serves the management UI and the manual-trigger API endpoint.
package web

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"intelligent-daily-report-analysis/internal/storage"
)

// Generator produces a team weekly report for the given time range.
// It should persist the report to the store itself and return the rendered text.
type Generator func(ctx context.Context, from, to time.Time) (string, error)

// UserGenerator generates per-user reports for the given time range.
type UserGenerator func(ctx context.Context, from, to time.Time) error

// Handler serves the web management UI and the trigger/report endpoints.
type Handler struct {
	store         storage.Store
	generator     Generator
	userGenerator UserGenerator
	loc           *time.Location
}

func New(store storage.Store, generator Generator, userGenerator UserGenerator, loc *time.Location) *Handler {
	return &Handler{store: store, generator: generator, userGenerator: userGenerator, loc: loc}
}

// parseTimeRange reads optional "from" and "to" form values (format: 2006-01-02).
// Falls back to the last 7 days when either value is absent or unparseable.
func parseTimeRange(r *http.Request, loc *time.Location) (from, to time.Time) {
	to = time.Now().In(loc)
	from = to.AddDate(0, 0, -7)
	if s := r.FormValue("from"); s != "" {
		if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
			from = t
		}
	}
	if s := r.FormValue("to"); s != "" {
		if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
			to = t.Add(24*time.Hour - time.Second) // inclusive end of day
		}
	}
	return
}

// RegisterRoutes wires all UI and API routes into mux.
// Requires Go 1.22+ ServeMux (method-prefixed patterns, PathValue).
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ui", h.dashboard)
	mux.HandleFunc("GET /ui/messages", h.messages)
	mux.HandleFunc("GET /ui/reports", h.reportsList)
	mux.HandleFunc("GET /ui/reports/{id}", h.reportDetail)
	mux.HandleFunc("POST /ui/reports/{id}/delete", h.deleteReport)
	mux.HandleFunc("GET /ui/user-reports", h.userReportsList)
	mux.HandleFunc("GET /ui/user-reports/{id}", h.userReportDetail)
	mux.HandleFunc("POST /ui/user-reports/{id}/delete", h.deleteUserReport)
	mux.HandleFunc("POST /trigger/report", h.triggerReport)
	mux.HandleFunc("POST /trigger/user-reports", h.triggerUserReports)
}

// ---------- shared CSS & nav ----------

const sharedCSS = `
* { box-sizing: border-box; margin: 0; padding: 0; }
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; color: #24292f; background: #f6f8fa; }
nav { background: #24292f; color: #fff; padding: 12px 24px; display: flex; align-items: center; gap: 20px; }
nav .brand { font-weight: 600; font-size: 15px; color: #fff; text-decoration: none; }
nav a { color: #adbac7; text-decoration: none; font-size: 14px; }
nav a:hover { color: #fff; }
.container { max-width: 1100px; margin: 28px auto; padding: 0 24px; }
.card { background: #fff; border: 1px solid #d0d7de; border-radius: 6px; padding: 20px; margin-bottom: 16px; }
h1 { font-size: 22px; margin-bottom: 16px; }
h2 { font-size: 15px; margin-bottom: 12px; color: #57606a; font-weight: 600; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th { padding: 8px 12px; text-align: left; font-weight: 600; background: #f6f8fa; border-bottom: 1px solid #d0d7de; }
td { padding: 8px 12px; border-bottom: 1px solid #eaeef2; vertical-align: top; }
tr:last-child td { border-bottom: none; }
.btn { display: inline-block; padding: 6px 16px; background: #2da44e; color: #fff; border: none; border-radius: 6px; cursor: pointer; font-size: 13px; text-decoration: none; font-family: inherit; line-height: 1.5; }
.btn:hover { background: #2c974b; }
.btn-sm { padding: 3px 10px; font-size: 12px; }
.btn-ghost { background: #f6f8fa; color: #24292f; border: 1px solid #d0d7de; }
.btn-ghost:hover { background: #eaeef2; }
.btn-danger { background: #cf222e; color: #fff; border: none; }
.btn-danger:hover { background: #a40e26; }
.date-input { padding: 5px 10px; border: 1px solid #d0d7de; border-radius: 6px; font-size: 13px; font-family: inherit; }
.stat-row { display: flex; gap: 16px; margin-bottom: 20px; flex-wrap: wrap; }
.stat { flex: 1; min-width: 120px; background: #fff; border: 1px solid #d0d7de; border-radius: 6px; padding: 16px; text-align: center; }
.stat-val { font-size: 28px; font-weight: 700; color: #0969da; }
.stat-lbl { font-size: 12px; color: #57606a; margin-top: 4px; }
.tag { display: inline-block; padding: 1px 6px; border-radius: 2em; font-size: 11px; background: #ddf4ff; color: #0550ae; }
.truncate { max-width: 500px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; display: block; }
pre { white-space: pre-wrap; word-break: break-word; font-size: 13px; line-height: 1.6; font-family: "SF Mono", Consolas, monospace; }
.alert { padding: 12px 16px; border-radius: 6px; margin-bottom: 16px; font-size: 14px; }
.alert-ok  { background: #dafbe1; color: #1a7f37; border: 1px solid #aceebb; }
.alert-err { background: #ffebe9; color: #cf222e; border: 1px solid #ff818266; }
.empty { text-align: center; color: #57606a; padding: 32px; font-size: 14px; }
`

const sharedNav = `<nav>
  <a class="brand" href="/ui">📊 日报分析系统</a>
  <a href="/ui/messages">消息记录</a>
  <a href="/ui/reports">团队报告</a>
  <a href="/ui/user-reports">个人报告</a>
</nav>`

// ---------- dashboard ----------

var tmplDashboard = template.Must(template.New("dashboard").Parse(`<!DOCTYPE html>
<html lang="zh"><head><meta charset="UTF-8"><title>首页 - 日报分析</title>
<style>` + sharedCSS + `</style></head>
<body>` + sharedNav + `
<div class="container">
  {{if .Error}}<div class="alert alert-err">⚠ {{.Error}}</div>{{end}}
  <h1>控制面板</h1>
  <div class="stat-row">
    <div class="stat"><div class="stat-val">{{.MsgCount7d}}</div><div class="stat-lbl">近 7 天消息</div></div>
    <div class="stat"><div class="stat-val">{{.ReportCount}}</div><div class="stat-lbl">团队报告</div></div>
    <div class="stat"><div class="stat-val">{{.UserReportCount}}</div><div class="stat-lbl">个人报告</div></div>
  </div>
  <div class="card">
    <h2>手动生成团队报告</h2>
    <p style="margin-bottom:12px;font-size:13px;color:#57606a">
      留空则默认取近 7 天消息；指定日期范围可生成任意时段报告。
    </p>
    <form action="/trigger/report" method="post" style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
      <input class="date-input" type="date" name="from" value="{{.DefaultFrom}}">
      <span style="font-size:13px;color:#57606a">至</span>
      <input class="date-input" type="date" name="to" value="{{.DefaultTo}}">
      <button class="btn" type="submit">生成团队报告</button>
    </form>
  </div>
  {{if .RecentReports}}
  <div class="card">
    <h2>最近报告</h2>
    <table>
      <thead><tr><th>报告周期</th><th>生成时间</th><th></th></tr></thead>
      <tbody>
      {{range .RecentReports}}
      <tr>
        <td>{{.WeekStart.Format "2006-01-02"}} ~ {{.WeekEnd.Format "2006-01-02"}}</td>
        <td>{{.CreatedAt.Format "2006-01-02 15:04"}}</td>
        <td><a class="btn btn-ghost btn-sm" href="/ui/reports/{{.ID}}">查看</a></td>
      </tr>
      {{end}}
      </tbody>
    </table>
  </div>
  {{end}}
</div></body></html>`))

type dashboardData struct {
	MsgCount7d      int
	ReportCount     int
	UserReportCount int
	RecentReports   []*storage.StoredReport
	DefaultFrom     string
	DefaultTo       string
	Error           string
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().In(h.loc)
	data := dashboardData{
		Error:       r.URL.Query().Get("error"),
		DefaultFrom: now.AddDate(0, 0, -7).Format("2006-01-02"),
		DefaultTo:   now.Format("2006-01-02"),
	}

	msgs, _ := h.store.ListMessages(ctx, now.AddDate(0, 0, -7), now)
	data.MsgCount7d = len(msgs)

	reports, _ := h.store.ListReports(ctx, 5)
	data.RecentReports = reports
	data.ReportCount = len(reports)
	if len(reports) == 5 {
		all, _ := h.store.ListReports(ctx, 10000)
		data.ReportCount = len(all)
	}

	userReports, _ := h.store.ListAllUserReports(ctx, 10000)
	data.UserReportCount = len(userReports)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmplDashboard.Execute(w, data)
}

// ---------- messages ----------

var tmplMessages = template.Must(template.New("messages").Parse(`<!DOCTYPE html>
<html lang="zh"><head><meta charset="UTF-8"><title>消息记录 - 日报分析</title>
<style>` + sharedCSS + `</style></head>
<body>` + sharedNav + `
<div class="container">
  <h1>消息记录 <small style="font-size:13px;font-weight:normal;color:#57606a">近 7 天工作相关消息（共 {{len .Messages}} 条）</small></h1>
  <div class="card">
    {{if .Messages}}
    <table>
      <thead><tr><th>时间</th><th>成员</th><th>类型</th><th>内容</th></tr></thead>
      <tbody>
      {{range .Messages}}
      <tr>
        <td style="white-space:nowrap;color:#57606a">{{.CreatedAt.Format "01-02 15:04"}}</td>
        <td style="white-space:nowrap;font-weight:500">{{.AuthorName}}</td>
        <td><span class="tag">{{.MsgType}}</span></td>
        <td><span class="truncate">{{.Content}}</span></td>
      </tr>
      {{end}}
      </tbody>
    </table>
    {{else}}<div class="empty">近 7 天暂无工作相关消息</div>{{end}}
  </div>
</div></body></html>`))

func (h *Handler) messages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().In(h.loc)
	msgs, _ := h.store.ListMessages(ctx, now.AddDate(0, 0, -7), now)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmplMessages.Execute(w, struct{ Messages []*storage.Message }{msgs})
}

// ---------- reports list ----------

var tmplReports = template.Must(template.New("reports").Parse(`<!DOCTYPE html>
<html lang="zh"><head><meta charset="UTF-8"><title>团队报告 - 日报分析</title>
<style>` + sharedCSS + `</style></head>
<body>` + sharedNav + `
<div class="container">
  {{if .Success}}<div class="alert alert-ok">✓ {{.Success}}</div>{{end}}
  <h1>团队报告</h1>
  <div class="card">
    {{if .Reports}}
    <table>
      <thead><tr><th>报告周期</th><th>生成时间</th><th></th></tr></thead>
      <tbody>
      {{range .Reports}}
      <tr>
        <td>{{.WeekStart.Format "2006-01-02"}} ~ {{.WeekEnd.Format "2006-01-02"}}</td>
        <td style="color:#57606a">{{.CreatedAt.Format "2006-01-02 15:04:05"}}</td>
        <td style="display:flex;gap:6px">
          <a class="btn btn-ghost btn-sm" href="/ui/reports/{{.ID}}">查看详情</a>
          <form action="/ui/reports/{{.ID}}/delete" method="post" onsubmit="return confirm('确认删除此报告？')">
            <button class="btn btn-danger btn-sm" type="submit">删除</button>
          </form>
        </td>
      </tr>
      {{end}}
      </tbody>
    </table>
    {{else}}<div class="empty">
      暂无历史报告，点击 <a href="/ui">首页</a> 的「生成本周报告」按钮创建第一份报告。
    </div>{{end}}
  </div>
</div></body></html>`))

func (h *Handler) reportsList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	reports, _ := h.store.ListReports(ctx, 50)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmplReports.Execute(w, struct {
		Reports []*storage.StoredReport
		Success string
	}{reports, r.URL.Query().Get("ok")})
}

// ---------- report detail ----------

var tmplReportDetail = template.Must(template.New("report-detail").Parse(`<!DOCTYPE html>
<html lang="zh"><head><meta charset="UTF-8"><title>报告详情 - 日报分析</title>
<style>` + sharedCSS + `.report-wrap{background:#fff;border:1px solid #d0d7de;border-radius:6px;padding:28px}</style></head>
<body>` + sharedNav + `
<div class="container">
  <div style="margin-bottom:16px;display:flex;align-items:center;gap:12px;flex-wrap:wrap">
    <a href="/ui/reports" class="btn btn-ghost btn-sm">← 返回</a>
    <span style="font-size:13px;color:#57606a">
      {{.WeekStart.Format "2006-01-02"}} ~ {{.WeekEnd.Format "2006-01-02"}}
      &nbsp;·&nbsp; 生成于 {{.CreatedAt.Format "2006-01-02 15:04:05"}}
    </span>
  </div>
  <div class="report-wrap"><pre>{{.Content}}</pre></div>
</div></body></html>`))

func (h *Handler) reportDetail(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid report id", http.StatusBadRequest)
		return
	}

	report, err := h.store.GetReport(r.Context(), id)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	if report == nil {
		http.Error(w, "report not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmplReportDetail.Execute(w, report)
}

// ---------- user reports list ----------

// userReportGroup groups a member's reports together for the UI.
type userReportGroup struct {
	AuthorName string
	Reports    []*storage.StoredUserReport
}

var tmplUserReports = template.Must(template.New("user-reports").Parse(`<!DOCTYPE html>
<html lang="zh"><head><meta charset="UTF-8"><title>个人报告 - 日报分析</title>
<style>` + sharedCSS + `
.member-section { margin-bottom: 24px; }
.member-header { font-size: 14px; font-weight: 600; color: #24292f; padding: 8px 12px;
  background: #f6f8fa; border: 1px solid #d0d7de; border-radius: 6px 6px 0 0;
  border-bottom: none; }
.member-header .count { font-weight: 400; color: #57606a; margin-left: 6px; font-size: 12px; }
.member-table { border: 1px solid #d0d7de; border-radius: 0 0 6px 6px; overflow: hidden; }
</style></head>
<body>` + sharedNav + `
<div class="container">
  {{if .Success}}<div class="alert alert-ok">✓ {{.Success}}</div>{{end}}
  {{if .Error}}<div class="alert alert-err">⚠ {{.Error}}</div>{{end}}
  <h1>个人报告</h1>
  <div class="card">
    <h2>手动生成个人报告</h2>
    <p style="margin-bottom:12px;font-size:13px;color:#57606a">
      留空则默认取近 7 天消息；指定日期范围可生成任意时段报告。生成后仅保存至数据库，不会主动发送飞书消息。
    </p>
    <form action="/trigger/user-reports" method="post" style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
      <input class="date-input" type="date" name="from" value="{{.DefaultFrom}}">
      <span style="font-size:13px;color:#57606a">至</span>
      <input class="date-input" type="date" name="to" value="{{.DefaultTo}}">
      <button class="btn" type="submit">生成个人报告</button>
    </form>
  </div>
  {{if .Groups}}
  {{range .Groups}}
  <div class="member-section">
    <div class="member-header">{{.AuthorName}}<span class="count">{{len .Reports}} 份报告</span></div>
    <div class="member-table">
    <table>
      <thead><tr><th>报告周期</th><th>生成时间</th><th></th></tr></thead>
      <tbody>
      {{range .Reports}}
      <tr>
        <td>{{.WeekStart.Format "2006-01-02"}} ~ {{.WeekEnd.Format "2006-01-02"}}</td>
        <td style="color:#57606a">{{.CreatedAt.Format "2006-01-02 15:04:05"}}</td>
        <td style="display:flex;gap:6px">
          <a class="btn btn-ghost btn-sm" href="/ui/user-reports/{{.ID}}">查看详情</a>
          <form action="/ui/user-reports/{{.ID}}/delete" method="post" onsubmit="return confirm('确认删除此报告？')">
            <button class="btn btn-danger btn-sm" type="submit">删除</button>
          </form>
        </td>
      </tr>
      {{end}}
      </tbody>
    </table>
    </div>
  </div>
  {{end}}
  {{else}}<div class="card"><div class="empty">暂无个人报告，点击上方按钮生成。</div></div>{{end}}
</div></body></html>`))

func (h *Handler) userReportsList(w http.ResponseWriter, r *http.Request) {
	reports, _ := h.store.ListAllUserReports(r.Context(), 200)
	now := time.Now().In(h.loc)

	// Group by author, preserving insertion order (reports are desc by created_at).
	groupIndex := make(map[string]int)
	var groups []userReportGroup
	for _, rpt := range reports {
		idx, ok := groupIndex[rpt.AuthorName]
		if !ok {
			idx = len(groups)
			groupIndex[rpt.AuthorName] = idx
			groups = append(groups, userReportGroup{AuthorName: rpt.AuthorName})
		}
		groups[idx].Reports = append(groups[idx].Reports, rpt)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmplUserReports.Execute(w, struct {
		Groups      []userReportGroup
		DefaultFrom string
		DefaultTo   string
		Success     string
		Error       string
	}{
		Groups:      groups,
		DefaultFrom: now.AddDate(0, 0, -7).Format("2006-01-02"),
		DefaultTo:   now.Format("2006-01-02"),
		Success:     r.URL.Query().Get("ok"),
		Error:       r.URL.Query().Get("error"),
	})
}

// ---------- user report detail ----------

var tmplUserReportDetail = template.Must(template.New("user-report-detail").Parse(`<!DOCTYPE html>
<html lang="zh"><head><meta charset="UTF-8"><title>个人报告详情 - 日报分析</title>
<style>` + sharedCSS + `.report-wrap{background:#fff;border:1px solid #d0d7de;border-radius:6px;padding:28px}</style></head>
<body>` + sharedNav + `
<div class="container">
  <div style="margin-bottom:16px;display:flex;align-items:center;gap:12px;flex-wrap:wrap">
    <a href="/ui/user-reports" class="btn btn-ghost btn-sm">← 返回</a>
    <span style="font-size:13px;color:#57606a">
      {{.AuthorName}}
      &nbsp;·&nbsp; {{.WeekStart.Format "2006-01-02"}} ~ {{.WeekEnd.Format "2006-01-02"}}
      &nbsp;·&nbsp; 生成于 {{.CreatedAt.Format "2006-01-02 15:04:05"}}
    </span>
  </div>
  <div class="report-wrap"><pre>{{.Content}}</pre></div>
</div></body></html>`))

func (h *Handler) userReportDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid report id", http.StatusBadRequest)
		return
	}
	report, err := h.store.GetUserReport(r.Context(), id)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	if report == nil {
		http.Error(w, "report not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tmplUserReportDetail.Execute(w, report)
}

// ---------- trigger ----------

// triggerReport generates a team report on demand.
// HTML form POSTs get a redirect; JSON clients get a JSON response.
func (h *Handler) triggerReport(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	from, to := parseTimeRange(r, h.loc)
	_, err := h.generator(ctx, from, to)

	wantsJSON := r.Header.Get("Accept") == "application/json"
	if wantsJSON {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}
	if err != nil {
		http.Redirect(w, r, "/ui?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/ui/reports?ok="+url.QueryEscape("团队报告已成功生成"), http.StatusSeeOther)
}

func (h *Handler) triggerUserReports(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()

	from, to := parseTimeRange(r, h.loc)
	err := h.userGenerator(ctx, from, to)

	wantsJSON := r.Header.Get("Accept") == "application/json"
	if wantsJSON {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		return
	}
	if err != nil {
		http.Redirect(w, r, "/ui/user-reports?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/ui/user-reports?ok="+url.QueryEscape("个人报告已成功生成"), http.StatusSeeOther)
}

func (h *Handler) deleteReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := h.store.DeleteReport(r.Context(), id); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/ui/reports?ok="+url.QueryEscape("报告已删除"), http.StatusSeeOther)
}

func (h *Handler) deleteUserReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := h.store.DeleteUserReport(r.Context(), id); err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/ui/user-reports?ok="+url.QueryEscape("报告已删除"), http.StatusSeeOther)
}
