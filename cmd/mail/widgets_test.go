package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func newWidgetTestStore(t *testing.T) *widgetStore {
	t.Helper()
	store := newWidgetStore(filepath.Join(t.TempDir(), "widgets.json"))
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close widget store: %v", err)
		}
	})
	return store
}

func TestWidgetAssignIsStickyAndCountsViews(t *testing.T) {
	store := newWidgetTestStore(t)
	err := store.save(widget{
		ID: "demo", Page: "all", Locale: "all", Enabled: true, WeightA: 60,
		VariantA: widgetVariant{Text: "Variant A"}, VariantB: widgetVariant{Text: "Variant B"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var countA, countB int
	for i := 0; i < 100; i++ {
		visitor := fmt.Sprintf("visitor-%04d", i)
		first := store.assign(visitor, "catalog", "en")
		second := store.assign(visitor, "catalog", "en")
		if len(first) != 1 || len(second) != 1 || first[0].Variant != second[0].Variant {
			t.Fatalf("assignment is not sticky for %s: %+v / %+v", visitor, first, second)
		}
		if first[0].Variant == "A" {
			countA++
			if first[0].Text != "Variant A" {
				t.Fatalf("wrong text for A: %+v", first[0])
			}
		} else {
			countB++
			if first[0].Text != "Variant B" {
				t.Fatalf("wrong text for B: %+v", first[0])
			}
		}
	}
	if countA == 0 || countB == 0 {
		t.Fatalf("weighted split produced one empty arm: A=%d B=%d", countA, countB)
	}
	items := store.list()
	if items[0].VariantA.Views != int64(countA*2) || items[0].VariantB.Views != int64(countB*2) {
		t.Fatalf("views A=%d B=%d, want %d/%d", items[0].VariantA.Views, items[0].VariantB.Views, countA*2, countB*2)
	}
}

func TestWidgetAssignmentFiltersPageLocaleAndEnabled(t *testing.T) {
	store := newWidgetTestStore(t)
	items := []widget{
		{ID: "all-pages", Page: "all", Locale: "all", Enabled: true, WeightA: 50, VariantA: widgetVariant{Text: "A1"}, VariantB: widgetVariant{Text: "B1"}},
		{ID: "catalog-en", Page: "catalog", Locale: "en", Enabled: true, WeightA: 50, VariantA: widgetVariant{Text: "A2"}, VariantB: widgetVariant{Text: "B2"}},
		{ID: "teardown-tr", Page: "cv-teardown", Locale: "tr", Enabled: true, WeightA: 50, VariantA: widgetVariant{Text: "A3"}, VariantB: widgetVariant{Text: "B3"}},
		{ID: "paused", Page: "all", Locale: "all", Enabled: false, WeightA: 50, VariantA: widgetVariant{Text: "A4"}, VariantB: widgetVariant{Text: "B4"}},
	}
	for _, item := range items {
		if err := store.save(item); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(list []widgetAssignment) string {
		got := make([]string, 0, len(list))
		for _, item := range list {
			got = append(got, item.ID)
		}
		return strings.Join(got, ",")
	}
	tests := []struct {
		page, locale, want string
	}{
		{"catalog", "en", "all-pages,catalog-en"},
		{"cv-teardown", "tr", "all-pages,teardown-tr"},
		{"cv-teardown", "en", "all-pages"},
		{"catalog", "zh", "all-pages"},
	}
	for _, tc := range tests {
		got := ids(store.assign("visitor-0001", tc.page, tc.locale))
		if got != tc.want {
			t.Errorf("page=%s locale=%s: got %q, want %q", tc.page, tc.locale, got, tc.want)
		}
	}
}

func TestWidgetValidationRejectsUnsafeInput(t *testing.T) {
	valid := widget{ID: "demo-widget", Page: "all", Locale: "en", Enabled: true, WeightA: 50,
		VariantA: widgetVariant{Text: "A"}, VariantB: widgetVariant{Text: "B"}}
	cases := []struct {
		name   string
		change func(*widget)
	}{
		{"script href", func(w *widget) { w.CTA = "Go"; w.Href = "javascript:alert(1)" }},
		{"offsite href", func(w *widget) { w.CTA = "Go"; w.Href = "https://example.com/" }},
		{"half cta", func(w *widget) { w.CTA = "Go" }},
		{"bad weight", func(w *widget) { w.WeightA = 100 }},
		{"missing variant", func(w *widget) { w.VariantB.Text = "" }},
		{"bad locale", func(w *widget) { w.Locale = "de" }},
	}
	if err := validateWidget(&valid); err != nil {
		t.Fatalf("base widget invalid: %v", err)
	}
	for _, tc := range cases {
		item := valid
		tc.change(&item)
		if err := validateWidget(&item); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestWidgetAdminSavesAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "widgets.json")
	store := newWidgetStore(path)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	web := newMailWeb(nil)
	web.widgets = store
	server := httptest.NewServer(web.Handler())
	defer server.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(server.URL + "/lab/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(response.Header.Get("Content-Security-Policy"), "https://mira.alterfo.ru") {
		t.Fatal("lab CSP does not allow the shared design assets")
	}
	tokenMatch := regexp.MustCompile(`name="csrf" value="([0-9a-f]{32})"`).FindSubmatch(body)
	if tokenMatch == nil {
		t.Fatal("csrf token missing")
	}
	token := string(tokenMatch[1])

	form := url.Values{
		"csrf": {token}, "action": {"save"}, "id": {"demo"}, "name": {"Demo note"},
		"page": {"catalog"}, "locale": {"en"}, "a": {"Short copy"}, "b": {"Long copy"},
		"weight_a": {"40"}, "cta": {"Open"}, "href": {"https://mira.alterfo.ru/en/#products"}, "enabled": {"1"},
	}
	response, err = client.PostForm(server.URL+"/lab/", form)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("save status %d, want 303", response.StatusCode)
	}
	items := store.list()
	if len(items) != 1 || items[0].ID != "demo" || items[0].WeightA != 40 || !items[0].Enabled {
		t.Fatalf("saved widget wrong: %+v", items)
	}

	response, err = client.Get(server.URL + "/lab/?saved=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(response.Body)
	response.Body.Close()
	if !strings.Contains(string(body), "Short copy") || !strings.Contains(string(body), "Long copy") ||
		!strings.Contains(string(body), "Widget saved") || !strings.Contains(string(body), "Edit widget") ||
		!strings.Contains(string(body), "B · 60%") || !strings.Contains(string(body), "value=\""+token+"\"") {
		t.Fatal("saved widget not rendered")
	}

	store.assign("visitor-0001", "catalog", "en")
	store.assign("visitor-0002", "catalog", "en")
	response, err = client.PostForm(server.URL+"/lab/", url.Values{
		"csrf": {token}, "action": {"reset"}, "id": {"demo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("reset status %d, want 303", response.StatusCode)
	}
	items = store.list()
	if items[0].VariantA.Views != 0 || items[0].VariantB.Views != 0 {
		t.Fatalf("reset did not clear views: %+v", items[0])
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reloaded := newWidgetStore(path)
	if err := reloaded.Init(); err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	items = reloaded.list()
	if len(items) != 1 || items[0].Name != "Demo note" || items[0].VariantB.Text != "Long copy" {
		t.Fatalf("widget did not persist: %+v", items)
	}
}

func TestWidgetAdminRejectsMissingCSRF(t *testing.T) {
	store := newWidgetTestStore(t)
	web := newMailWeb(nil)
	web.widgets = store
	server := httptest.NewServer(web.Handler())
	defer server.Close()
	response, err := http.PostForm(server.URL+"/lab/", url.Values{"id": {"demo"}, "a": {"A"}, "b": {"B"}})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d: %s", response.StatusCode, body)
	}
	if len(store.list()) != 0 {
		t.Fatal("widget was changed without csrf")
	}
}

func TestWidgetPublicAPIAssignAndClick(t *testing.T) {
	store := newWidgetTestStore(t)
	if err := store.save(widget{ID: "demo", Page: "all", Locale: "all", Enabled: true, WeightA: 50,
		VariantA: widgetVariant{Text: "Variant A"}, VariantB: widgetVariant{Text: "Variant B"}}); err != nil {
		t.Fatal(err)
	}
	web := newMailWeb(nil)
	web.widgets = store
	server := httptest.NewServer(web.Handler())
	defer server.Close()

	read := func(response *http.Response) []widgetAssignment {
		t.Helper()
		defer response.Body.Close()
		var payload struct {
			Widgets []widgetAssignment `json:"widgets"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		return payload.Widgets
	}
	requestURL := server.URL + "/api/widget/assign?visitor=visitor-0001&page=catalog&locale=en"
	response, err := http.Get(requestURL)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("bad assignment response: %d %q", response.StatusCode, response.Header.Get("Access-Control-Allow-Origin"))
	}
	first := read(response)
	response, err = http.Get(requestURL)
	if err != nil {
		t.Fatal(err)
	}
	second := read(response)
	if len(first) != 1 || len(second) != 1 || first[0].Variant != second[0].Variant {
		t.Fatalf("not sticky: %+v / %+v", first, second)
	}

	response, err = http.Get(server.URL + "/api/widget/assign?visitor=short&page=catalog&locale=en")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("short visitor status %d, want 400", response.StatusCode)
	}

	payload, _ := json.Marshal(map[string]string{"widget": "demo", "variant": first[0].Variant, "visitor": "visitor-0001"})
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/widget/click", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("click status %d, want 204", response.StatusCode)
	}
	items := store.list()
	totalClicks := items[0].VariantA.Clicks + items[0].VariantB.Clicks
	if totalClicks != 1 {
		t.Fatalf("click count %d, want 1 (A=%d B=%d)", totalClicks, items[0].VariantA.Clicks, items[0].VariantB.Clicks)
	}
}

func TestWidgetAssignmentEmptyListIsAnArray(t *testing.T) {
	store := newWidgetTestStore(t)
	web := newMailWeb(nil)
	web.widgets = store
	server := httptest.NewServer(web.Handler())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/widget/assign?visitor=visitor-0001&page=catalog&locale=en")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != `{"widgets":[]}` {
		t.Fatalf("status %d body %s", response.StatusCode, body)
	}
}
