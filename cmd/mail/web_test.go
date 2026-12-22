package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func storeWithMessage(t *testing.T) (*Store, string) {
	t.Helper()
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	id, err := store.Save([]byte("From: sender@example.com\r\nTo: mira@alterfo.ru\r\nSubject: <script>alert(1)</script>\r\n\r\nHello <b>Mira</b>\r\n"),
		"sender@example.com", []string{"mira@alterfo.ru"}, "127.0.0.1", "sender.example", "alterfo.ru", false)
	if err != nil {
		t.Fatal(err)
	}
	return store, id
}

func TestWebEscapesMessage(t *testing.T) {
	store, id := storeWithMessage(t)
	srv := httptest.NewServer(newMailWeb(store).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/message/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(bodyBytes)
	if strings.Contains(body, "<script>alert(1)</script>") || strings.Contains(body, "<b>Mira</b>") {
		t.Fatal("message HTML was not escaped")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("escaped subject missing")
	}
	if resp.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("CSP header missing")
	}
}

func TestWebAPIMessages(t *testing.T) {
	store, id := storeWithMessage(t)
	srv := httptest.NewServer(newMailWeb(store).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/messages")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var list []MessageMeta
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("list %#v", list)
	}
	resp, err = http.Get(srv.URL + "/api/message?id=" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var detail MessageDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail.Text, "Hello <b>Mira</b>") {
		t.Fatalf("text %q", detail.Text)
	}
}

func TestWebRejectsUnsafeMessagePath(t *testing.T) {
	store, _ := storeWithMessage(t)
	srv := httptest.NewServer(newMailWeb(store).Handler())
	defer srv.Close()
	for _, path := range []string{"/message/../secret", "/message/%2e%2e%2fsecret", "/api/message?id=../secret"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
	}
}

func inboundRequest(t *testing.T, method, token, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, "/api/inbound", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func newInboundWeb(store *Store, token string) *mailWeb {
	web := newMailWeb(store)
	web.ingestToken = token
	web.accepts = func(addr string) bool {
		return strings.EqualFold(addr, "mira@alterfo.ru")
	}
	return web
}

func TestWebInboundStoresMessage(t *testing.T) {
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: sender@example.com\r\nTo: mira@alterfo.ru\r\nSubject: Cloudflare test\r\n\r\nHello\r\n")
	payload, err := json.Marshal(map[string]string{
		"from": "sender@example.com",
		"to":   "mira@alterfo.ru",
		"raw":  base64.StdEncoding.EncodeToString(raw),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	newInboundWeb(store, "test-ingest-token").Handler().ServeHTTP(rec, inboundRequest(t, http.MethodPost, "test-ingest-token", string(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var response map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	detail, err := store.Get(response["id"])
	if err != nil {
		t.Fatal(err)
	}
	if detail.To != "mira@alterfo.ru" {
		t.Fatalf("to %q", detail.To)
	}
	if !strings.Contains(detail.Raw, "Received: from cloudflare-email-routing by mail.alterfo.ru with HTTPS id") {
		t.Fatalf("received header: %q", detail.Raw)
	}
	if !strings.HasSuffix(detail.Raw, string(raw)) {
		t.Fatalf("raw message was changed: %q", detail.Raw)
	}
}

func TestWebInboundRejectsBadRequests(t *testing.T) {
	raw := base64.StdEncoding.EncodeToString([]byte("Subject: test\r\n\r\nbody\r\n"))
	valid, err := json.Marshal(map[string]string{
		"from": "sender@example.com",
		"to":   "mira@alterfo.ru",
		"raw":  raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		method string
		token  string
		body   string
		code   int
	}{
		{"missing token", http.MethodPost, "", string(valid), http.StatusUnauthorized},
		{"wrong token", http.MethodPost, "wrong", string(valid), http.StatusUnauthorized},
		{"wrong method", http.MethodGet, "test-ingest-token", "", http.StatusMethodNotAllowed},
		{"invalid JSON", http.MethodPost, "test-ingest-token", "{", http.StatusBadRequest},
		{"invalid base64", http.MethodPost, "test-ingest-token",
			`{"from":"sender@example.com","to":"mira@alterfo.ru","raw":"%%%"}`, http.StatusBadRequest},
		{"other recipient", http.MethodPost, "test-ingest-token",
			`{"from":"sender@example.com","to":"other@alterfo.ru","raw":"` + raw + `"}`, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "test-ingest-token",
			`{"from":"sender@example.com","to":"mira@alterfo.ru","raw":"` + raw + `","extra":true}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewStore(t.TempDir(), 1<<20)
			if err := store.Init(); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			newInboundWeb(store, "test-ingest-token").Handler().ServeHTTP(rec,
				inboundRequest(t, tc.method, tc.token, tc.body))
			if rec.Code != tc.code {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.code, rec.Body.String())
			}
			list, err := store.List()
			if err != nil {
				t.Fatal(err)
			}
			if len(list) != 0 {
				t.Fatalf("stored %d messages for rejected request", len(list))
			}
		})
	}
}

func TestWebInboundRejectsOversize(t *testing.T) {
	store := NewStore(t.TempDir(), 8)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{
		"from": "sender@example.com",
		"to":   "mira@alterfo.ru",
		"raw":  base64.StdEncoding.EncodeToString([]byte("123456789")),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	newInboundWeb(store, "test-ingest-token").Handler().ServeHTTP(rec,
		inboundRequest(t, http.MethodPost, "test-ingest-token", string(payload)))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatal("oversize message was stored")
	}
}

func TestWebInboundRejectsUnsetToken(t *testing.T) {
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{
		"from": "sender@example.com",
		"to":   "mira@alterfo.ru",
		"raw":  base64.StdEncoding.EncodeToString([]byte("Subject: test\r\n\r\nbody\r\n")),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	newInboundWeb(store, "").Handler().ServeHTTP(rec,
		inboundRequest(t, http.MethodPost, "", string(payload)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
}
