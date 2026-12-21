package main

import (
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
