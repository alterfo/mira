package main

import (
	"os"
	"strings"
	"sync"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: =?UTF-8?B?0JzQuNGA0LA=?= <mira@example.com>\r\n" +
		"To: mira@alterfo.ru\r\n" +
		"Subject: =?UTF-8?B?0JfQsNC60LDQtw==?=\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\n" +
		"One line\r\nTwo line\r\n")
	id, err := store.Save(raw, "mira@example.com", []string{"mira@alterfo.ru"},
		"127.0.0.1", "sender.example", "alterfo.ru", true)
	if err != nil {
		t.Fatal(err)
	}
	if !messageIDPattern.MatchString(id) {
		t.Fatalf("bad id %q", id)
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("list %#v", list)
	}
	if list[0].Subject != "Заказ" {
		t.Fatalf("decoded subject %q", list[0].Subject)
	}
	if !strings.Contains(list[0].From, "Мира") {
		t.Fatalf("decoded from %q", list[0].From)
	}
	detail, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail.Text, "One line\nTwo line") {
		t.Fatalf("text %q", detail.Text)
	}
	if !strings.Contains(detail.Raw, "One line\r\nTwo line\r\n") {
		t.Fatalf("raw message line endings were changed: %q", detail.Raw)
	}
	if !strings.Contains(detail.Raw, "with ESMTPS id") {
		t.Fatalf("received header: %q", detail.Raw)
	}
	if detail.Truncated {
		t.Fatal("small message marked truncated")
	}
}

func TestStoreRejectsUnsafeID(t *testing.T) {
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"../secret", "message.eml", "1-abcdef.eml", "1-0123456789abcdef.eml"} {
		if _, err := store.Get(id); err != errMessageNotFound {
			t.Fatalf("%q: got %v", id, err)
		}
	}
	if _, err := store.Get("1-0123456789abcdef.eml"); err == nil {
		t.Fatal("expected missing message error")
	}
}

func TestStoreRejectsOversize(t *testing.T) {
	store := NewStore(t.TempDir(), 10)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save([]byte("01234567890"), "", []string{"mira@alterfo.ru"}, "", "", "alterfo.ru", false); err != errMessageTooLarge {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(store.inboxDir()); err != nil {
		t.Fatal(err)
	}
}

func TestStoreDecodesLegacyCharsets(t *testing.T) {
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: sender@example.com\r\n" +
		"Subject: =?windows-1251?Q?=CF=F0=E8=E2=E5=F2?=\r\n" +
		"Content-Type: text/plain; charset=gbk\r\n\r\n" +
		"\xc4\xe3\xba\xc3\r\n")
	id, err := store.Save(raw, "sender@example.com", []string{"mira@alterfo.ru"},
		"127.0.0.1", "sender.example", "mail.alterfo.ru", false)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Subject != "Привет" {
		t.Fatalf("decoded subject %q", detail.Subject)
	}
	if !strings.Contains(detail.Text, "你好") {
		t.Fatalf("decoded GBK text %q", detail.Text)
	}
}

func TestStoreQuotaIsSerialized(t *testing.T) {
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: x@example.com\r\nSubject: quota\r\n\r\n" +
		strings.Repeat("x", 1000) + "\r\n")
	store.QuotaBytes = int64(len(raw) + 512)
	var wg sync.WaitGroup
	var mu sync.Mutex
	saved, full := 0, 0
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.Save(raw, "x@example.com", []string{"mira@alterfo.ru"},
				"127.0.0.1", "sender.example", "mail.alterfo.ru", false)
			mu.Lock()
			defer mu.Unlock()
			switch err {
			case nil:
				saved++
			case errMailboxFull:
				full++
			default:
				t.Errorf("save: %v", err)
			}
		}()
	}
	wg.Wait()
	if saved != 1 || full != 11 {
		t.Fatalf("saved=%d full=%d", saved, full)
	}
}
