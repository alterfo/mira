package main

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"
)

type mailWeb struct {
	store       *Store
	ingestToken string
	accepts     func(string) bool
	widgets     *widgetStore
}

type messageView struct {
	MessageMeta
	When string
	Size string
}

type detailView struct {
	MessageDetail
	When string
	Size string
}

var indexTemplate = template.Must(template.New("index").Funcs(template.FuncMap{
	"subjectOrFallback": func(s string) string {
		if s == "" {
			return "(no subject)"
		}
		return s
	},
}).Parse(indexHTML))

var detailTemplate = template.Must(template.New("detail").Parse(detailHTML))

func newMailWeb(store *Store) *mailWeb {
	return &mailWeb{store: store}
}

func (w *mailWeb) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", w.index)
	mux.HandleFunc("/message/", w.message)
	mux.HandleFunc("/api/messages", w.apiMessages)
	mux.HandleFunc("/api/message", w.apiMessage)
	mux.HandleFunc("/api/inbound", w.apiInbound)
	mux.HandleFunc("/healthz", w.health)
	if w.widgets != nil {
		mux.HandleFunc("/lab", func(rw http.ResponseWriter, r *http.Request) {
			http.Redirect(rw, r, "/lab/", http.StatusMovedPermanently)
		})
		mux.HandleFunc("/lab/", w.labIndex)
		mux.HandleFunc("/api/widget/assign", w.widgetAssign)
		mux.HandleFunc("/api/widget/click", w.widgetClick)
	}
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		next.ServeHTTP(w, r)
	})
}

func onlyGET(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func (w *mailWeb) index(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(rw, r)
		return
	}
	if !onlyGET(rw, r) {
		return
	}
	list, err := w.store.List()
	if err != nil {
		http.Error(rw, "mailbox unavailable", http.StatusInternalServerError)
		return
	}
	views := make([]messageView, 0, len(list))
	for _, msg := range list {
		views = append(views, messageView{MessageMeta: msg, When: displayTime(msg.Date), Size: displaySize(msg.Size)})
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := indexTemplate.Execute(rw, views); err != nil {
		http.Error(rw, "template error", http.StatusInternalServerError)
	}
}

func (w *mailWeb) message(rw http.ResponseWriter, r *http.Request) {
	if !onlyGET(rw, r) {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/message/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(rw, r)
		return
	}
	detail, err := w.store.Get(id)
	if err != nil {
		if errors.Is(err, errMessageNotFound) {
			http.NotFound(rw, r)
			return
		}
		http.Error(rw, "message unavailable", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := detailTemplate.Execute(rw, detailView{MessageDetail: *detail, When: displayTime(detail.Date), Size: displaySize(detail.Size)}); err != nil {
		http.Error(rw, "template error", http.StatusInternalServerError)
	}
}

func (w *mailWeb) apiMessages(rw http.ResponseWriter, r *http.Request) {
	if !onlyGET(rw, r) {
		return
	}
	list, err := w.store.List()
	if err != nil {
		writeJSONError(rw, http.StatusInternalServerError, "mailbox unavailable")
		return
	}
	writeJSON(rw, list)
}

func (w *mailWeb) apiMessage(rw http.ResponseWriter, r *http.Request) {
	if !onlyGET(rw, r) {
		return
	}
	id := r.URL.Query().Get("id")
	detail, err := w.store.Get(id)
	if err != nil {
		if errors.Is(err, errMessageNotFound) {
			writeJSONError(rw, http.StatusNotFound, "message not found")
			return
		}
		writeJSONError(rw, http.StatusInternalServerError, "message unavailable")
		return
	}
	writeJSON(rw, detail)
}

func (w *mailWeb) apiInbound(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		rw.Header().Set("Allow", "POST")
		writeJSONError(rw, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	auth := r.Header.Get("Authorization")
	if w.ingestToken == "" || !strings.HasPrefix(auth, "Bearer ") ||
		subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, "Bearer ")), []byte(w.ingestToken)) != 1 {
		rw.Header().Set("WWW-Authenticate", "Bearer")
		writeJSONError(rw, http.StatusUnauthorized, "unauthorized")
		return
	}
	maxBody := int64(base64.StdEncoding.EncodedLen(int(w.store.MaxBytes))) + 64<<10
	body := http.MaxBytesReader(rw, r.Body, maxBody)
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
		Raw  string `json:"raw"`
	}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(rw, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeJSONError(rw, http.StatusBadRequest, "invalid payload")
		return
	}
	if err := decoder.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		writeJSONError(rw, http.StatusBadRequest, "invalid payload")
		return
	}
	if req.Raw == "" || w.accepts == nil || !w.accepts(req.To) {
		writeJSONError(rw, http.StatusBadRequest, "invalid recipient")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(req.Raw)
	if err != nil {
		writeJSONError(rw, http.StatusBadRequest, "invalid payload")
		return
	}
	id, err := w.store.SaveCloudflare(raw, req.From, []string{req.To})
	if err != nil {
		if errors.Is(err, errMessageTooLarge) {
			writeJSONError(rw, http.StatusRequestEntityTooLarge, "message too large")
			return
		}
		if errors.Is(err, errMailboxFull) {
			writeJSONError(rw, http.StatusInsufficientStorage, "mailbox full")
			return
		}
		writeJSONError(rw, http.StatusInternalServerError, "mailbox unavailable")
		return
	}
	writeJSON(rw, map[string]string{"id": id})
}

func (w *mailWeb) health(rw http.ResponseWriter, r *http.Request) {
	if !onlyGET(rw, r) {
		return
	}
	if err := w.store.Ready(); err != nil {
		http.Error(rw, "mailbox unavailable", http.StatusServiceUnavailable)
		return
	}
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintln(rw, "ok")
}

func writeJSON(rw http.ResponseWriter, v any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(rw)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func writeJSONError(rw http.ResponseWriter, status int, message string) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(map[string]string{"error": message})
}

func displayTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

func displaySize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}

const indexHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Mira Mail</title>
<style>
:root { color-scheme: light; --paper:#f4f0e7; --ink:#1d231d; --muted:#657064; --line:#cfc9b9; --accent:#8c3328; }
* { box-sizing: border-box; }
body { margin:0; background:var(--paper); color:var(--ink); font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif; }
main { max-width:860px; margin:0 auto; padding:36px 22px 64px; }
.top { display:flex; align-items:flex-end; justify-content:space-between; gap:16px; border-bottom:2px solid var(--ink); padding-bottom:14px; }
.eyebrow { margin:0 0 4px; color:var(--accent); font-weight:700; letter-spacing:.08em; text-transform:uppercase; font-size:12px; }
h1 { margin:0; font-size:40px; line-height:1.05; letter-spacing:-.035em; }
.lead { color:var(--muted); margin:12px 0 30px; }
.refresh { color:var(--ink); font-weight:700; text-decoration:none; border:1px solid var(--ink); border-radius:999px; padding:7px 14px; }
.mail { list-style:none; margin:0; padding:0; border-top:1px solid var(--line); }
.mail li { padding:18px 0; border-bottom:1px solid var(--line); }
.mail h2 { margin:0; font-size:19px; line-height:1.25; }
.mail a { color:var(--ink); text-decoration:none; }
.mail a:hover { color:var(--accent); }
.from { margin:5px 0 0; }
.meta { margin:3px 0 0; color:var(--muted); font-size:13px; }
.snippet { margin:8px 0 0; color:#424a40; }
.empty { padding:40px 0; color:var(--muted); }
@media (max-width:560px) { main { padding:24px 16px 48px; } h1 { font-size:32px; } .top { align-items:flex-start; } }
</style>
</head>
<body>
<main>
<div class="top"><div><p class="eyebrow">Inbox</p><h1>Mira Mail</h1></div><a class="refresh" href="/">Refresh</a></div>
<p class="lead">mira@alterfo.ru &middot; {{len .}} messages</p>
{{if .}}<ol class="mail">
{{range .}}<li><h2><a href="/message/{{.ID}}">{{subjectOrFallback .Subject}}</a></h2><p class="from">{{.From}}</p><p class="meta">{{.When}} &middot; {{.Size}}</p>{{if .Snippet}}<p class="snippet">{{.Snippet}}</p>{{end}}</li>
{{end}}</ol>{{else}}<p class="empty">No messages yet.</p>{{end}}
</main>
</body>
</html>`

const detailHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>{{if .Subject}}{{.Subject}}{{else}}Mira Mail{{end}}</title>
<style>
:root { color-scheme: light; --paper:#f4f0e7; --ink:#1d231d; --muted:#657064; --line:#cfc9b9; --accent:#8c3328; }
* { box-sizing: border-box; }
body { margin:0; background:var(--paper); color:var(--ink); font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif; }
main { max-width:860px; margin:0 auto; padding:30px 22px 64px; }
a { color:var(--accent); }
.back { display:inline-block; margin-bottom:28px; font-weight:700; text-decoration:none; }
h1 { margin:0 0 20px; font-size:34px; line-height:1.15; letter-spacing:-.025em; overflow-wrap:anywhere; }
dl { display:grid; grid-template-columns:80px minmax(0,1fr); gap:7px 12px; margin:0 0 28px; padding:18px 0; border-top:1px solid var(--line); border-bottom:1px solid var(--line); }
dt { color:var(--muted); }
dd { margin:0; overflow-wrap:anywhere; }
pre { white-space:pre-wrap; overflow-wrap:anywhere; font:14px/1.55 ui-monospace,SFMono-Regular,Menlo,monospace; }
.body { background:#fffdf7; border:1px solid var(--line); padding:20px; min-height:120px; }
details { margin-top:26px; }
summary { cursor:pointer; font-weight:700; }
.raw { background:#e9e5da; border:1px solid var(--line); padding:16px; }
</style>
</head>
<body>
<main>
<a class="back" href="/">&larr; All messages</a>
<h1>{{if .Subject}}{{.Subject}}{{else}}(no subject){{end}}</h1>
<dl>
<dt>From</dt><dd>{{.From}}</dd>
<dt>To</dt><dd>{{.To}}</dd>
<dt>Date</dt><dd>{{.When}}</dd>
<dt>Size</dt><dd>{{.Size}}</dd>
</dl>
{{if .Text}}<pre class="body">{{.Text}}</pre>{{else}}<p>No text/plain body. See the raw message.</p>{{end}}
<details><summary>Raw message</summary><pre class="raw">{{.Raw}}</pre></details>
</main>
</body>
</html>`
