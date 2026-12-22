package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const labCSRFCookie = "mira_lab_csrf"

var labCSRFPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type labWidgetView struct {
	widget
	RateA   string
	RateB   string
	Updated string
}

type labView struct {
	CSRFToken string
	Error     string
	Saved     bool
	Widgets   []labWidgetView
	Total     int
	Active    int
	Views     int64
	Clicks    int64
	ClickRate string
}

var labTemplate = template.Must(template.New("widget-lab").Funcs(template.FuncMap{
	"sub": func(a, b int) int { return a - b },
}).Parse(labHTML))

func (w *mailWeb) labIndex(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/lab/" {
		http.NotFound(rw, r)
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(rw, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(rw, "invalid form", http.StatusBadRequest)
			return
		}
		cookie, cookieErr := r.Cookie(labCSRFCookie)
		token := r.FormValue("csrf")
		if cookieErr != nil || !labCSRFPattern.MatchString(cookie.Value) ||
			subtle.ConstantTimeCompare([]byte(token), []byte(cookie.Value)) != 1 {
			http.Error(rw, "invalid csrf token", http.StatusForbidden)
			return
		}
		var err error
		switch r.FormValue("action") {
		case "save":
			var item widget
			item, err = widgetFromForm(r)
			if err == nil {
				err = w.widgets.save(item)
			}
		case "reset":
			err = w.widgets.reset(strings.TrimSpace(r.FormValue("id")))
		default:
			err = errors.New("unknown action")
		}
		if err != nil {
			w.renderLab(rw, r, token, err.Error(), false, http.StatusBadRequest)
			return
		}
		http.Redirect(rw, r, "/lab/?saved=1", http.StatusSeeOther)
		return
	}
	if !onlyGET(rw, r) {
		return
	}
	token := ensureLabToken(rw, r)
	w.renderLab(rw, r, token, "", r.URL.Query().Get("saved") == "1", http.StatusOK)
}

func ensureLabToken(rw http.ResponseWriter, r *http.Request) string {
	if cookie, err := r.Cookie(labCSRFCookie); err == nil && labCSRFPattern.MatchString(cookie.Value) {
		return cookie.Value
	}
	token := randomHex(16)
	cookie := &http.Cookie{
		Name:     labCSRFCookie,
		Value:    token,
		Path:     "/lab/",
		MaxAge:   86400,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	}
	http.SetCookie(rw, cookie)
	return token
}

func widgetFromForm(r *http.Request) (widget, error) {
	value := func(key string) string { return strings.TrimSpace(r.FormValue(key)) }
	weight := 50
	if raw := value("weight_a"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return widget{}, errors.New("weight for variant A must be a number")
		}
		weight = n
	}
	w := widget{
		ID:      value("id"),
		Name:    value("name"),
		Page:    value("page"),
		Locale:  value("locale"),
		Enabled: r.FormValue("enabled") != "",
		WeightA: weight,
		CTA:     value("cta"),
		Href:    value("href"),
	}
	w.VariantA.Text = value("a")
	w.VariantB.Text = value("b")
	if w.Page == "" {
		w.Page = "all"
	}
	if w.Locale == "" {
		w.Locale = "all"
	}
	if err := validateWidget(&w); err != nil {
		return widget{}, err
	}
	return w, nil
}

func rate(views, clicks int64) string {
	if views == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(clicks)/float64(views))
}

func (w *mailWeb) renderLab(rw http.ResponseWriter, r *http.Request, token, message string, saved bool, status int) {
	rows := []labWidgetView{}
	var views, clicks int64
	active := 0
	for _, item := range w.widgets.list() {
		if item.Enabled {
			active++
		}
		views += item.VariantA.Views + item.VariantB.Views
		clicks += item.VariantA.Clicks + item.VariantB.Clicks
		rows = append(rows, labWidgetView{
			widget:  item,
			RateA:   rate(item.VariantA.Views, item.VariantA.Clicks),
			RateB:   rate(item.VariantB.Views, item.VariantB.Clicks),
			Updated: item.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}
	view := labView{
		CSRFToken: token,
		Error:     message,
		Saved:     saved,
		Widgets:   rows,
		Total:     len(rows),
		Active:    active,
		Views:     views,
		Clicks:    clicks,
		ClickRate: rate(views, clicks),
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline' https://mira.alterfo.ru; font-src https://mira.alterfo.ru; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	rw.WriteHeader(status)
	_ = labTemplate.Execute(rw, view)
}

func setWidgetCORS(rw http.ResponseWriter) {
	rw.Header().Set("Access-Control-Allow-Origin", "*")
	rw.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	rw.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func widgetVisitor(value string) bool {
	if len(value) < 8 || len(value) > 128 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func widgetPage(value string) bool {
	return widgetPages[value] || widgetIDPattern.MatchString(value)
}

func (w *mailWeb) widgetAssign(rw http.ResponseWriter, r *http.Request) {
	setWidgetCORS(rw)
	if r.Method == http.MethodOptions {
		rw.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		rw.Header().Set("Allow", "GET, OPTIONS")
		writeJSONError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	query := r.URL.Query()
	visitor := query.Get("visitor")
	page := query.Get("page")
	locale := query.Get("locale")
	if page == "" {
		page = "catalog"
	}
	if locale == "" {
		locale = "en"
	}
	if !widgetVisitor(visitor) || !widgetPage(page) || !widgetLocales[locale] || locale == "all" {
		writeJSONError(rw, http.StatusBadRequest, "invalid widget assignment request")
		return
	}
	writeJSON(rw, map[string]any{"widgets": w.widgets.assign(visitor, page, locale)})
}

func (w *mailWeb) widgetClick(rw http.ResponseWriter, r *http.Request) {
	setWidgetCORS(rw)
	if r.Method == http.MethodOptions {
		rw.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		rw.Header().Set("Allow", "POST, OPTIONS")
		writeJSONError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	body := http.MaxBytesReader(rw, r.Body, 8<<10)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	var req struct {
		Widget  string `json:"widget"`
		Variant string `json:"variant"`
		Visitor string `json:"visitor"`
	}
	if err := decoder.Decode(&req); err != nil {
		writeJSONError(rw, http.StatusBadRequest, "invalid payload")
		return
	}
	if err := decoder.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		writeJSONError(rw, http.StatusBadRequest, "invalid payload")
		return
	}
	if !widgetVisitor(req.Visitor) || !w.widgets.click(req.Widget, req.Variant, req.Visitor) {
		writeJSONError(rw, http.StatusNotFound, "widget not found")
		return
	}
	rw.WriteHeader(http.StatusNoContent)
}

const labHTML = `<!doctype html>
<html lang="en" data-theme="light" data-accent="mira">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Mira widget lab</title>
<link rel="stylesheet" href="https://mira.alterfo.ru/assets/design-tokens.css">
<link rel="stylesheet" href="https://mira.alterfo.ru/assets/fonts.css">
<link rel="stylesheet" href="https://mira.alterfo.ru/assets/design-components.css">
<style>
  * { box-sizing: border-box }
  body { margin: 0; background: var(--bg); color: var(--text); font-family: var(--font-body); font-size: 16px; line-height: 1.55 }
  a { color: var(--accent) }
  h1, h2, h3, p { margin-top: 0 }
  code { font-family: var(--font-mono); font-size: var(--text-sm) }
  .lab-wrap { width: min(var(--grid-max), calc(100% - 2 * var(--grid-margin))); margin: 0 auto; padding: var(--space-8) 0 var(--space-24) }
  .lab-top { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 16px; margin-bottom: var(--space-8); padding-bottom: 16px; border-bottom: 1px solid var(--border) }
  .lab-nav { display: flex; gap: 16px; align-items: baseline }
  .lab-hero { max-width: 72ch; margin-bottom: var(--space-8) }
  .lab-hero h1 { margin-bottom: 12px; font: 700 clamp(39px, 7vw, 76px)/1 var(--font-display); letter-spacing: -.04em }
  .lab-summary { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-bottom: var(--space-8) }
  .lab-stat { padding: 16px; border: 1px solid var(--border); border-radius: var(--radius-6); background: var(--surface) }
  .lab-stat strong { display: block; font-size: var(--text-2xl); line-height: 1.2 }
  .lab-stat span { color: var(--text-muted); font-size: var(--text-sm) }
  .lab-panel { margin-bottom: 24px; padding: 24px; border: 1px solid var(--border); border-radius: var(--radius-6); background: var(--surface) }
  .lab-panel > h2 { font-size: var(--text-xl) }
  .lab-help { color: var(--text-muted); font-size: var(--text-sm) }
  .lab-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 18px }
  .lab-form .wide { grid-column: 1 / -1 }
  .lab-form textarea { min-height: 78px; resize: vertical }
  .lab-check { display: flex; align-items: center; gap: 8px; font-weight: 500 }
  .lab-check input { width: 18px; height: 18px }
  .lab-actions { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 12px; align-items: center }
  .lab-error { padding: 12px 16px; border: 1px solid var(--danger); border-radius: var(--radius-4); color: var(--danger) }
  .lab-saved { padding: 12px 16px; border: 1px solid var(--success); border-radius: var(--radius-4); color: var(--success) }
  .lab-widget { margin-bottom: 18px; padding: 22px 24px; border: 1px solid var(--border); border-radius: var(--radius-6); background: var(--surface) }
  .lab-widget-head { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start }
  .lab-widget-head h2 { margin: 0 0 4px; font-size: var(--text-xl); line-height: 1.15 }
  .lab-widget-meta { margin: 0; color: var(--text-muted); font-size: var(--text-sm) }
  .lab-table { width: 100%; margin: 18px 0; border-collapse: collapse; font-size: var(--text-sm) }
  .lab-table th, .lab-table td { padding: 9px 8px; border-top: 1px solid var(--border); text-align: left; vertical-align: top }
  .lab-table thead th { border-top: 0; color: var(--text-muted); font-weight: 500 }
  .lab-table td.num, .lab-table th.num { text-align: right; white-space: nowrap; font-variant-numeric: tabular-nums }
  .lab-table td.copy { min-width: 220px }
  .lab-widget details { margin-top: 8px }
  .lab-widget summary { cursor: pointer; font-weight: 600 }
  .lab-widget details .lab-form { margin-top: 16px }
  .lab-reset { margin-top: 12px }
  .lab-foot { color: var(--text-muted); font-size: var(--text-sm) }
  @media (max-width: 760px) {
    .lab-summary { grid-template-columns: repeat(2, minmax(0, 1fr)) }
    .lab-form { grid-template-columns: 1fr }
    .lab-form .wide { grid-column: auto }
    .lab-actions { grid-column: auto }
    .lab-widget { padding: 18px }
    .lab-table { display: block; overflow-x: auto }
  }
</style>
</head>
<body>
<main class="lab-wrap">
  <div class="lab-top">
    <a href="https://mira.alterfo.ru/">Mira</a>
    <nav class="lab-nav" aria-label="Lab navigation">
      <a href="/">Mailbox</a>
      <a href="#new">New widget</a>
      <a href="#widgets">All widgets</a>
    </nav>
  </div>
  <header class="lab-hero">
    <p class="ds-eyebrow">Mira · widget lab</p>
    <h1>Widget A/B tests.</h1>
    <p class="ds-lead">Choose two pieces of copy for one widget. The server splits visitors deterministically and counts each shown variant and CTA click.</p>
  </header>
  {{if .Error}}<p class="lab-error" role="alert">{{.Error}}</p>{{end}}
  {{if .Saved}}<p class="lab-saved" role="status">Widget saved.</p>{{end}}
  <section class="lab-summary" aria-label="Widget totals">
    <p class="lab-stat"><strong>{{.Total}}</strong><span>widgets</span></p>
    <p class="lab-stat"><strong>{{.Active}}</strong><span>live</span></p>
    <p class="lab-stat"><strong>{{.Views}}</strong><span>views</span></p>
    <p class="lab-stat"><strong>{{.ClickRate}}</strong><span>{{.Clicks}} clicks</span></p>
  </section>

  <section class="lab-panel" id="new" aria-labelledby="new-title">
    <p class="ds-eyebrow">New experiment</p>
    <h2 id="new-title">Create a widget</h2>
    <p class="lab-help">Page: all, catalog, or a product slug such as cv-teardown. Locale: all, en, zh or tr. The same visitor always sees the same variant while this widget ID stays live.</p>
    <form class="lab-form" method="post" action="/lab/">
      <input type="hidden" name="csrf" value="{{.CSRFToken}}">
      <input type="hidden" name="action" value="save">
      <div class="ds-field"><label class="ds-label" for="new-id">Widget ID</label><input class="ds-input" id="new-id" name="id" required pattern="[a-z0-9][a-z0-9-]{0,47}" maxlength="48" placeholder="cv-teardown-note"></div>
      <div class="ds-field"><label class="ds-label" for="new-name">Internal name</label><input class="ds-input" id="new-name" name="name" maxlength="80" placeholder="CV teardown note"></div>
      <div class="ds-field"><label class="ds-label" for="new-page">Page</label><input class="ds-input" id="new-page" name="page" value="all" required maxlength="48"></div>
      <div class="ds-field"><label class="ds-label" for="new-locale">Locale</label><select class="ds-input" id="new-locale" name="locale"><option value="all">All languages</option><option value="en">English</option><option value="zh">简体中文</option><option value="tr">Türkçe</option></select></div>
      <div class="ds-field wide"><label class="ds-label" for="new-a">Variant A copy</label><textarea class="ds-input" id="new-a" name="a" required maxlength="320"></textarea></div>
      <div class="ds-field wide"><label class="ds-label" for="new-b">Variant B copy</label><textarea class="ds-input" id="new-b" name="b" required maxlength="320"></textarea></div>
      <div class="ds-field"><label class="ds-label" for="new-weight">Share for A, 1–99</label><input class="ds-input" id="new-weight" name="weight_a" type="number" min="1" max="99" step="1" value="50"></div>
      <div class="ds-field"><label class="ds-label" for="new-cta">CTA label (optional)</label><input class="ds-input" id="new-cta" name="cta" maxlength="60" placeholder="Open services"></div>
      <div class="ds-field wide"><label class="ds-label" for="new-href">CTA link (optional)</label><input class="ds-input" id="new-href" name="href" maxlength="300" placeholder="https://mira.alterfo.ru/en/#products"></div>
      <label class="lab-check"><input type="checkbox" name="enabled" value="1"> Live immediately</label>
      <div class="lab-actions"><button class="ds-btn ds-btn--primary" type="submit">Save widget</button></div>
    </form>
  </section>

  <section id="widgets" aria-labelledby="widgets-title">
    <p class="ds-eyebrow">Results</p>
    <h2 id="widgets-title">Widgets</h2>
    {{if not .Widgets}}<p class="lab-help">No widgets yet. Create one above; it stays hidden until the box is checked.</p>{{end}}
    {{range .Widgets}}
    <article class="lab-widget" id="widget-{{.ID}}">
      <div class="lab-widget-head">
        <div><h2>{{.Name}}</h2><p class="lab-widget-meta"><code>{{.ID}}</code> · {{.Locale}} · {{.Page}} · updated {{.Updated}}</p></div>
        {{if .Enabled}}<span class="ds-tag">Live</span>{{else}}<span class="ds-tag ds-tag--muted">Paused</span>{{end}}
      </div>
      <table class="lab-table">
        <thead><tr><th>Variant</th><th>Copy</th><th class="num">Views</th><th class="num">Clicks</th><th class="num">CTR</th></tr></thead>
        <tbody>
          <tr><th>A · {{.WeightA}}%</th><td class="copy">{{.VariantA.Text}}</td><td class="num">{{.VariantA.Views}}</td><td class="num">{{.VariantA.Clicks}}</td><td class="num">{{.RateA}}</td></tr>
          <tr><th>B · {{sub 100 .WeightA}}%</th><td class="copy">{{.VariantB.Text}}</td><td class="num">{{.VariantB.Views}}</td><td class="num">{{.VariantB.Clicks}}</td><td class="num">{{.RateB}}</td></tr>
        </tbody>
      </table>
      {{if or .CTA .Href}}<p class="lab-widget-meta">{{.CTA}} → <code>{{.Href}}</code></p>{{end}}
      <details>
        <summary>Edit widget</summary>
        <form class="lab-form" method="post" action="/lab/">
          <input type="hidden" name="csrf" value="{{$.CSRFToken}}">
          <input type="hidden" name="action" value="save">
          <div class="ds-field"><label class="ds-label" for="id-{{.ID}}">Widget ID</label><input class="ds-input" id="id-{{.ID}}" name="id" value="{{.ID}}" readonly></div>
          <div class="ds-field"><label class="ds-label" for="name-{{.ID}}">Internal name</label><input class="ds-input" id="name-{{.ID}}" name="name" value="{{.Name}}" maxlength="80"></div>
          <div class="ds-field"><label class="ds-label" for="page-{{.ID}}">Page</label><input class="ds-input" id="page-{{.ID}}" name="page" value="{{.Page}}" required maxlength="48"></div>
          <div class="ds-field"><label class="ds-label" for="locale-{{.ID}}">Locale</label><select class="ds-input" id="locale-{{.ID}}" name="locale"><option value="all"{{if eq .Locale "all"}} selected{{end}}>All languages</option><option value="en"{{if eq .Locale "en"}} selected{{end}}>English</option><option value="zh"{{if eq .Locale "zh"}} selected{{end}}>简体中文</option><option value="tr"{{if eq .Locale "tr"}} selected{{end}}>Türkçe</option></select></div>
          <div class="ds-field wide"><label class="ds-label" for="a-{{.ID}}">Variant A copy</label><textarea class="ds-input" id="a-{{.ID}}" name="a" required maxlength="320">{{.VariantA.Text}}</textarea></div>
          <div class="ds-field wide"><label class="ds-label" for="b-{{.ID}}">Variant B copy</label><textarea class="ds-input" id="b-{{.ID}}" name="b" required maxlength="320">{{.VariantB.Text}}</textarea></div>
          <div class="ds-field"><label class="ds-label" for="weight-{{.ID}}">Share for A, 1–99</label><input class="ds-input" id="weight-{{.ID}}" name="weight_a" type="number" min="1" max="99" step="1" value="{{.WeightA}}"></div>
          <div class="ds-field"><label class="ds-label" for="cta-{{.ID}}">CTA label (optional)</label><input class="ds-input" id="cta-{{.ID}}" name="cta" value="{{.CTA}}" maxlength="60"></div>
          <div class="ds-field wide"><label class="ds-label" for="href-{{.ID}}">CTA link (optional)</label><input class="ds-input" id="href-{{.ID}}" name="href" value="{{.Href}}" maxlength="300" placeholder="https://mira.alterfo.ru/en/#products"></div>
          <label class="lab-check"><input type="checkbox" name="enabled" value="1"{{if .Enabled}} checked{{end}}> Live</label>
          <div class="lab-actions"><button class="ds-btn ds-btn--primary" type="submit">Save changes</button></div>
        </form>
      </details>
      <form method="post" action="/lab/" class="lab-reset">
        <input type="hidden" name="csrf" value="{{$.CSRFToken}}">
        <input type="hidden" name="action" value="reset">
        <input type="hidden" name="id" value="{{.ID}}">
        <button class="ds-btn ds-btn--ghost" type="submit">Reset results</button>
      </form>
    </article>
    {{end}}
  </section>
  <p class="lab-foot">Protected by the existing mail.alterfo.ru Basic Auth. Widget copy is rendered as text by the public catalogue; no scripts or HTML are accepted.</p>
</main>
</body>
</html>
`
