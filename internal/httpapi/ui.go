package httpapi

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TanSayHuan1999/buildscope/internal/classify"
	"github.com/TanSayHuan1999/buildscope/internal/store"
)

// Server-rendered UI: dashboard, repo page, run drill-down, flaky board.
// House style: dark slate + teal, matching settle/doclens.

const styleCSS = `
  body { margin: 0; font-family: system-ui, -apple-system, "Segoe UI", sans-serif;
         background: #0b1220; color: #e2e8f0; }
  main { max-width: 1020px; margin: 0 auto; padding: 28px 20px 60px; }
  h1 { font-size: 30px; margin: 0 0 4px; }
  h1 .accent { color: #2dd4bf; }
  h2 { font-size: 19px; margin: 26px 0 10px; }
  .tagline { color: #94a3b8; margin: 0 0 8px; }
  a { color: #2dd4bf; text-decoration: none; }
  a:hover { text-decoration: underline; }
  section { background: #111c30; border: 1px solid #1e293b; border-radius: 12px; padding: 18px; margin-top: 16px; }
  table { width: 100%; border-collapse: collapse; font-size: 14px; }
  th, td { text-align: left; padding: 8px 10px; border-bottom: 1px solid #1e293b; vertical-align: top; }
  th { color: #94a3b8; font-weight: 600; }
  .chip { display: inline-block; padding: 1px 9px; border-radius: 999px; font-size: 12px; font-weight: 700; }
  .ok { background: #134e4a; color: #5eead4; }
  .bad { background: #450a0a; color: #fca5a5; }
  .warn { background: #451a03; color: #fdba74; }
  .neutral { background: #1e293b; color: #cbd5e1; }
  .sample { background: #713f12; color: #fde68a; }
  .muted { color: #94a3b8; font-size: 13px; }
  .evidence { background: #0b1220; border-left: 3px solid #2dd4bf; border-radius: 6px;
              padding: 10px 12px; font-family: ui-monospace, monospace; font-size: 12.5px;
              white-space: pre-wrap; word-break: break-word; margin: 8px 0 4px; }
  .verdict { border: 1px solid #334155; border-radius: 10px; padding: 12px 14px; margin-top: 10px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 12px; }
  .stat { background: #0b1220; border: 1px solid #1e293b; border-radius: 10px; padding: 12px 14px; }
  .stat .n { font-size: 24px; font-weight: 800; color: #2dd4bf; }
  .stat .l { color: #94a3b8; font-size: 12.5px; }
  code { font-family: ui-monospace, monospace; font-size: 12.5px; color: #cbd5e1; }
`

type pageData struct {
	Title string
	Body  template.HTML
}

var pageTmpl = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · buildscope</title><style>` + styleCSS + `</style></head>
<body><main>{{.Body}}</main></body></html>`))

func (s *Server) render(w http.ResponseWriter, title string, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTmpl.Execute(w, pageData{Title: title, Body: template.HTML(body)})
}

func chip(conclusion string) string {
	cls := "neutral"
	switch conclusion {
	case "success":
		cls = "ok"
	case "failure":
		cls = "bad"
	case "cancelled", "timed_out":
		cls = "warn"
	}
	return fmt.Sprintf(`<span class="chip %s">%s</span>`, cls, template.HTMLEscapeString(conclusion))
}

func catChip(category string) string {
	cls := "warn"
	switch category {
	case classify.TestFailure:
		cls = "bad"
	case classify.InfraOrRunner, classify.Unknown:
		cls = "neutral"
	}
	return fmt.Sprintf(`<span class="chip %s">%s</span>`, cls, template.HTMLEscapeString(category))
}

func esc(s string) string { return template.HTMLEscapeString(s) }

func pct(v float64) string {
	if v < 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", v*100)
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// repoSummary is the dashboard roll-up for one repo.
type repoSummary struct {
	Repo          store.Repo
	Runs          int
	SuccessRate7  float64 // -1 when no completed runs in window
	SuccessRate30 float64
	TopCategory   string
	Flakiest      *classify.FlakyStat
}

func successRate(runs []store.Run, window time.Duration) float64 {
	cutoff := time.Now().Add(-window)
	completed, ok := 0, 0
	for _, r := range runs {
		if r.CreatedAt.Before(cutoff) {
			continue
		}
		if r.Conclusion == "success" {
			completed++
			ok++
		} else if r.Conclusion == "failure" {
			completed++
		}
	}
	if completed == 0 {
		return -1
	}
	return float64(ok) / float64(completed)
}

func (s *Server) summarize(ctx context.Context, repo store.Repo) (repoSummary, error) {
	sum := repoSummary{Repo: repo, SuccessRate7: -1, SuccessRate30: -1}
	runs, err := s.Store.ListRuns(ctx, repo.ID, 500)
	if err != nil {
		return sum, err
	}
	sum.Runs = len(runs)
	sum.SuccessRate7 = successRate(runs, 7*24*time.Hour)
	sum.SuccessRate30 = successRate(runs, 30*24*time.Hour)
	cats := map[string]int{}
	for _, run := range runs {
		jcs, err := s.Store.ListJobClassifications(ctx, run.ID, run.RunAttempt)
		if err != nil {
			return sum, err
		}
		for _, jc := range jcs {
			if jc.Classification != nil {
				cats[jc.Classification.Category]++
			}
		}
	}
	best, bestN := "", 0
	for c, n := range cats {
		if n > bestN {
			best, bestN = c, n
		}
	}
	sum.TopCategory = best
	flaky, err := classify.FlakyForRepo(ctx, s.Store, repo.ID)
	if err != nil {
		return sum, err
	}
	if len(flaky) > 0 {
		f := flaky[0]
		sum.Flakiest = &f
	}
	return sum, nil
}

func (s *Server) registerUI(mux *http.ServeMux) {
	mux.HandleFunc("GET /", s.handleDashboard)
	mux.HandleFunc("GET /repo/{owner}/{name}", s.handleRepoPage)
	mux.HandleFunc("GET /run/{id}", s.handleRunPage)
	mux.HandleFunc("GET /flaky", s.handleFlakyPage)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	repos, err := s.Store.ListRepos(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var b strings.Builder
	b.WriteString(`<h1>build<span class="accent">scope</span></h1>
<p class="tagline">Know why your CI is red. Every failure classified, with the log lines that prove it.</p><section>`)
	if len(repos) == 0 {
		b.WriteString(`<p class="muted">No repos tracked yet. Run a sync to get started.</p>`)
	}
	b.WriteString(`<table><tr><th>Repo</th><th>Runs</th><th>Success 7d</th><th>Success 30d</th><th>Top failure</th><th>Flakiest job</th><th>Synced</th></tr>`)
	for _, repo := range repos {
		sum, err := s.summarize(r.Context(), repo)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		name := esc(repo.FullName())
		if repo.IsSample {
			name += ` <span class="chip sample">SAMPLE</span>`
		}
		top := `<span class="muted">—</span>`
		if sum.TopCategory != "" {
			top = catChip(sum.TopCategory)
		}
		flakiest := `<span class="muted">—</span>`
		if sum.Flakiest != nil && sum.Flakiest.Flips > 0 {
			flakiest = fmt.Sprintf(`%s <span class="muted">(%d flips)</span>`, esc(sum.Flakiest.JobName), sum.Flakiest.Flips)
		}
		synced := "never"
		if repo.LastSyncedAt != nil {
			synced = ago(*repo.LastSyncedAt)
		}
		fmt.Fprintf(&b, `<tr><td><a href="/repo/%s/%s">%s</a></td><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td class="muted">%s</td></tr>`,
			esc(repo.Owner), esc(repo.Name), name, sum.Runs, pct(sum.SuccessRate7), pct(sum.SuccessRate30), top, flakiest, synced)
	}
	b.WriteString(`</table></section>
<p class="muted" style="margin-top:14px"><a href="/flaky">Flaky board</a> · <a href="/api/repos">JSON API</a></p>`)
	s.render(w, "Dashboard", b.String())
}

func (s *Server) handleRepoPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	repo, err := s.Store.GetRepo(ctx, r.PathValue("owner"), r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sum, err := s.summarize(ctx, repo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	runs, err := s.Store.ListRuns(ctx, repo.ID, 30)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<p class="muted"><a href="/">← all repos</a></p><h1>%s`, esc(repo.FullName()))
	if repo.IsSample {
		b.WriteString(` <span class="chip sample">SAMPLE</span>`)
	}
	b.WriteString(`</h1>`)
	fmt.Fprintf(&b, `<div class="grid">
<div class="stat"><div class="n">%d</div><div class="l">runs tracked</div></div>
<div class="stat"><div class="n">%s</div><div class="l">success rate, 7d</div></div>
<div class="stat"><div class="n">%s</div><div class="l">success rate, 30d</div></div>`,
		sum.Runs, pct(sum.SuccessRate7), pct(sum.SuccessRate30))
	if sum.TopCategory != "" {
		fmt.Fprintf(&b, `<div class="stat"><div class="n" style="font-size:17px;padding-top:5px">%s</div><div class="l">most common failure</div></div>`, esc(sum.TopCategory))
	}
	b.WriteString(`</div>`)

	flaky, err := classify.FlakyForRepo(ctx, s.Store, repo.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(flaky) > 0 {
		b.WriteString(`<section><h2 style="margin-top:0">Flaky &amp; failing jobs</h2>` + flakyTable(flaky) + `</section>`)
	}

	b.WriteString(`<section><h2 style="margin-top:0">Recent runs</h2><table><tr><th>Run</th><th>Workflow</th><th>Branch</th><th>Result</th><th>Verdict</th><th>When</th></tr>`)
	for _, run := range runs {
		jcs, err := s.Store.ListJobClassifications(ctx, run.ID, run.RunAttempt)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		var verdicts []string
		seen := map[string]bool{}
		for _, jc := range jcs {
			if jc.Classification != nil && !seen[jc.Classification.Category] {
				seen[jc.Classification.Category] = true
				verdicts = append(verdicts, catChip(jc.Classification.Category))
			}
		}
		verdict := `<span class="muted">—</span>`
		if len(verdicts) > 0 {
			verdict = strings.Join(verdicts, " ")
		}
		title := esc(run.DisplayTitle)
		if title == "" {
			title = esc(run.WorkflowName)
		}
		fmt.Fprintf(&b, `<tr><td><a href="/run/%d">#%d %s</a></td><td>%s</td><td><code>%s</code></td><td>%s</td><td>%s</td><td class="muted">%s</td></tr>`,
			run.ID, run.RunNumber, title, esc(run.WorkflowName), esc(run.HeadBranch), chip(run.Conclusion), verdict, ago(run.CreatedAt))
	}
	b.WriteString(`</table></section>`)
	s.render(w, repo.FullName(), b.String())
}

func flakyTable(stats []classify.FlakyStat) string {
	var b strings.Builder
	b.WriteString(`<table><tr><th>Job</th><th>Executions</th><th>Failures</th><th>Failure rate</th><th>Retried runs</th><th>Flips</th><th>Flip rate</th></tr>`)
	for _, f := range stats {
		fmt.Fprintf(&b, `<tr><td>%s <span class="muted">(%s)</span></td><td>%d</td><td>%d</td><td>%s</td><td>%d</td><td>%d</td><td>%s</td></tr>`,
			esc(f.JobName), esc(f.WorkflowName), f.Attempts, f.Failures, pct(f.FailureRate), f.RetriedRuns, f.Flips, pct(f.FlipRate))
	}
	b.WriteString(`</table>`)
	return b.String()
}

func (s *Server) handleFlakyPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	repos, err := s.Store.ListRepos(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	type row struct {
		repo string
		stat classify.FlakyStat
	}
	var rows []row
	for _, repo := range repos {
		stats, err := classify.FlakyForRepo(ctx, s.Store, repo.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for _, f := range stats {
			rows = append(rows, row{repo.FullName(), f})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].stat.Flips != rows[j].stat.Flips {
			return rows[i].stat.Flips > rows[j].stat.Flips
		}
		return rows[i].stat.FailureRate > rows[j].stat.FailureRate
	})
	var b strings.Builder
	b.WriteString(`<p class="muted"><a href="/">← dashboard</a></p><h1>Flaky board</h1>
<p class="tagline">A flip = the same job failing on one attempt of a run and passing on another. Same commit, no code change — the job itself is unreliable.</p><section>`)
	if len(rows) == 0 {
		b.WriteString(`<p class="muted">No failing or flaky jobs recorded yet.</p>`)
	} else {
		b.WriteString(`<table><tr><th>Repo</th><th>Job</th><th>Executions</th><th>Failures</th><th>Failure rate</th><th>Retried runs</th><th>Flips</th><th>Flip rate</th></tr>`)
		for _, rw := range rows {
			f := rw.stat
			fmt.Fprintf(&b, `<tr><td>%s</td><td>%s</td><td>%d</td><td>%d</td><td>%s</td><td>%d</td><td>%d</td><td>%s</td></tr>`,
				esc(rw.repo), esc(f.JobName), f.Attempts, f.Failures, pct(f.FailureRate), f.RetriedRuns, f.Flips, pct(f.FlipRate))
		}
		b.WriteString(`</table>`)
	}
	b.WriteString(`</section>`)
	s.render(w, "Flaky board", b.String())
}

func (s *Server) handleRunPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	run, err := s.Store.GetRun(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	repos, err := s.Store.ListRepos(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	repoName := ""
	for _, rp := range repos {
		if rp.ID == run.RepoID {
			repoName = rp.FullName()
		}
	}
	attempt := run.RunAttempt
	if v := r.URL.Query().Get("attempt"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= run.RunAttempt {
			attempt = n
		}
	}
	jcs, err := s.Store.ListJobClassifications(ctx, run.ID, attempt)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<p class="muted"><a href="/">← dashboard</a></p>`)
	fmt.Fprintf(&b, `<h1>%s</h1>`, esc(run.DisplayTitle))
	fmt.Fprintf(&b, `<p class="tagline">%s · run #%d · <code>%s</code> @ <code>%s</code> · %s · attempt %d of %d`,
		esc(repoName), run.RunNumber, esc(run.HeadBranch), esc(shortSHA(run.HeadSHA)), esc(run.Event), attempt, run.RunAttempt)
	if run.HTMLURL != "" {
		fmt.Fprintf(&b, ` · <a href="%s">view on GitHub</a>`, esc(run.HTMLURL))
	}
	b.WriteString(`</p>`)
	if run.RunAttempt > 1 {
		b.WriteString(`<p class="muted">Attempts: `)
		for a := 1; a <= run.RunAttempt; a++ {
			fmt.Fprintf(&b, `<a href="/run/%d?attempt=%d">%d</a> `, run.ID, a, a)
		}
		b.WriteString(`</p>`)
	}
	fmt.Fprintf(&b, `<p>Result: %s</p>`, chip(run.Conclusion))
	for _, jc := range jcs {
		job := jc.Job
		steps, err := s.Store.ListSteps(ctx, job.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		b.WriteString(`<section>`)
		fmt.Fprintf(&b, `<h2 style="margin-top:0">%s %s</h2>`, esc(job.Name), chip(job.Conclusion))
		if jc.Classification != nil {
			c := jc.Classification
			fmt.Fprintf(&b, `<div class="verdict">Verdict: %s <span class="muted">rule <code>%s</code></span>`, catChip(c.Category), esc(c.RuleID))
			if len(c.Evidence) > 0 {
				b.WriteString(`<div class="evidence">`)
				lines := make([]string, len(c.Evidence))
				for i, e := range c.Evidence {
					lines[i] = esc(e)
				}
				b.WriteString(strings.Join(lines, "\n"))
				b.WriteString(`</div>`)
			}
			b.WriteString(`</div>`)
		}
		if len(steps) > 0 {
			b.WriteString(`<table><tr><th>#</th><th>Step</th><th>Result</th></tr>`)
			for _, st := range steps {
				fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td>%s</td></tr>`, st.Number, esc(st.Name), chip(st.Conclusion))
			}
			b.WriteString(`</table>`)
		}
		b.WriteString(`</section>`)
	}
	s.render(w, "Run #"+strconv.Itoa(run.RunNumber), b.String())
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
