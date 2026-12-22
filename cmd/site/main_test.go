package main

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

func TestInternalLinksResolve(t *testing.T) {
	root := projectRoot(t)
	out := t.TempDir()
	if err := build(root, out); err != nil {
		t.Fatal(err)
	}
	linkPattern := regexp.MustCompile(`(?s)(?:href|src)="([^"]+)"`)
	err := filepath.WalkDir(out, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".html") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range linkPattern.FindAllStringSubmatch(string(b), -1) {
			raw := html.UnescapeString(m[1])
			if raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "mailto:") ||
				strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "tel:") {
				continue
			}
			if i := strings.IndexAny(raw, "?#"); i >= 0 {
				raw = raw[:i]
			}
			if raw == "" {
				continue
			}
			if strings.HasPrefix(raw, "/") {
				t.Errorf("%s: root-relative link breaks the GitHub Pages preview: %q", path, m[1])
				continue
			}
			target := filepath.Clean(filepath.Join(filepath.Dir(path), filepath.FromSlash(raw)))
			if strings.HasSuffix(raw, "/") {
				target = filepath.Join(target, "index.html")
			}
			rel, err := filepath.Rel(out, target)
			if err != nil || strings.HasPrefix(rel, "..") {
				t.Errorf("%s: link escapes output: %q", path, m[1])
				continue
			}
			if info, err := os.Stat(target); err != nil || info.IsDir() {
				t.Errorf("%s: broken link %q", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestContentValidates(t *testing.T) {
	root := projectRoot(t)
	site, err := loadSite(root)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := loadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	copies, err := loadCopies(root, site.Locales)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateAll(site, cat, copies); err != nil {
		t.Fatal(err)
	}
	if len(cat.Products) != 100 {
		t.Fatalf("products: got %d, want 100", len(cat.Products))
	}
	counts := make(map[string]int)
	for _, p := range cat.Products {
		counts[p.Category]++
	}
	for _, c := range site.Categories {
		if counts[c.ID] != 10 {
			t.Errorf("category %s: got %d, want 10", c.ID, counts[c.ID])
		}
	}
	raw, err := json.Marshal([]any{site, cat, copies})
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, bad := range []string{"₽", "RUB"} {
		if strings.Contains(body, bad) {
			t.Errorf("content contains forbidden currency marker %q", bad)
		}
	}
	for _, good := range []string{"CNY", "Alipay"} {
		if !strings.Contains(body, good) {
			t.Errorf("content does not mention %q", good)
		}
	}
	en := copies["en"]
	zh := copies["zh"]
	tr := copies["tr"]
	for i := range en {
		if en[i].Title == zh[i].Title {
			t.Errorf("zh title is still English: %s", en[i].Slug)
		}
		if en[i].Title == tr[i].Title {
			t.Errorf("tr title is still English: %s", en[i].Slug)
		}
		if !strings.ContainsFunc(zh[i].Title, func(r rune) bool { return r >= 0x4E00 && r <= 0x9FFF }) {
			t.Errorf("zh title has no Chinese characters: %s", en[i].Slug)
		}
		if len(zh[i].Get) != 3 || len(tr[i].Get) != 3 || len(zh[i].Send) != 2 || len(tr[i].Send) != 2 {
			t.Errorf("translated item counts are wrong: %s", en[i].Slug)
		}
	}
}

func TestBuild(t *testing.T) {
	root := projectRoot(t)
	out := t.TempDir()
	if err := build(root, out); err != nil {
		t.Fatal(err)
	}

	htmlCount := 0
	var pages []string
	err := filepath.WalkDir(out, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, ".html") {
			htmlCount++
			pages = append(pages, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if htmlCount != 304 {
		t.Fatalf("HTML pages: got %d, want 304", htmlCount)
	}
	if _, err := os.Stat(filepath.Join(out, "index.html")); err != nil {
		t.Errorf("missing index.html: %v", err)
	}
	for _, name := range []string{"assets/design-tokens.css", "assets/design-components.css", "assets/fonts.css", "assets/site.css", "assets/site.js", "assets/lab.js", "assets/favicon.svg", "assets/fonts/onest-normal-var-cyrillic.woff2", "assets/fonts/ibm-plex-mono-normal-400-latin.woff2", "sitemap.xml", "robots.txt", "CNAME", ".nojekyll"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(name))); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}

	enIndex, err := os.ReadFile(filepath.Join(out, "en", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	enText := string(enIndex)
	for _, want := range []string{
		`<html lang="en" data-theme="light" data-accent="mira">`,
		`href="../assets/site.css"`,
		`href="../assets/design-tokens.css"`,
		`href="../assets/design-components.css"`,
		`class="ds-btn ds-btn--primary"`,
		"Results: 100",
		`href="../en/cv-teardown/"`,
		`data-filter="all"`,
		`id="product-grid"`,
		`data-result-template="Results: {n}"`,
		`hreflang="x-default" href="https://mira.alterfo.ru/en/"`,
		`src="../assets/lab.js"`,
		`data-widget-slot`,
	} {
		if !strings.Contains(enText, want) {
			t.Errorf("en catalog is missing %q", want)
		}
	}
	if got, want := strings.Count(enText, `class="product-card`), 110; got != want {
		t.Errorf("catalog cards: got %d, want %d (100 plus 10 featured)", got, want)
	}
	zhIndex, err := os.ReadFile(filepath.Join(out, "zh", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(zhIndex), `<html lang="zh-Hans" data-theme="light" data-accent="mira">`) {
		t.Error("zh catalog has the wrong html lang")
	}
	trIndex, err := os.ReadFile(filepath.Join(out, "tr", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(trIndex), `<html lang="tr" data-theme="light" data-accent="mira">`) {
		t.Error("tr catalog has the wrong html lang")
	}

	productPath := filepath.Join(out, "en", "cv-teardown", "index.html")
	product, err := os.ReadFile(productPath)
	if err != nil {
		t.Fatal(err)
	}
	productText := string(product)
	for _, want := range []string{
		`<html lang="en" data-theme="light" data-accent="mira">`,
		"One-job CV teardown",
		"¥299",
		"CNY",
		`href="../../assets/site.css"`,
		`href="../../en/"`,
		"mailto:osidorkin85@gmail.com?subject=",
		`hreflang="zh-Hans"`,
		`hreflang="x-default"`,
		`rel="canonical" href="https://mira.alterfo.ru/en/cv-teardown/"`,
		`src="../../assets/lab.js"`,
		`data-widget-slot`,
	} {
		if !strings.Contains(productText, want) {
			t.Errorf("product page is missing %q", want)
		}
	}
	if strings.Count(productText, `class="product-card`) != 3 {
		t.Errorf("related cards: got %d, want 3", strings.Count(productText, `class="product-card`))
	}

	sitemap, err := os.ReadFile(filepath.Join(out, "sitemap.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(sitemap), "<url>"); got != 303 {
		t.Errorf("sitemap URLs: got %d, want 303", got)
	}
	if !strings.Contains(string(sitemap), "https://mira.alterfo.ru/en/cv-teardown/") {
		t.Error("sitemap has no product URL")
	}
	for _, p := range pages {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if strings.Contains(s, "₽") || strings.Contains(s, "RUB") {
			t.Errorf("%s contains a non-CNY currency", p)
		}
		if strings.Contains(s, "{{") || strings.Contains(s, "{n}") && !strings.Contains(s, `data-result-template=`) {
			t.Errorf("%s has an unresolved template marker", p)
		}
	}
}
