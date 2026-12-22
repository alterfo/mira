package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const expectedProducts = 100

type Locale struct {
	Code     string `json:"code"`
	HTMLLang string `json:"htmlLang"`
	Label    string `json:"label"`
}

type Category struct {
	ID    string            `json:"id"`
	Label map[string]string `json:"label"`
}

type UI struct {
	Locale            string   `json:"locale"`
	MetaTitle         string   `json:"metaTitle"`
	MetaDescription   string   `json:"metaDescription"`
	Skip              string   `json:"skip"`
	BrandLine         string   `json:"brandLine"`
	LangLabel         string   `json:"langLabel"`
	CatalogNav        string   `json:"catalogNav"`
	RulesNav          string   `json:"rulesNav"`
	HomeKicker        string   `json:"homeKicker"`
	HomeHeadline      string   `json:"homeHeadline"`
	HomeAccent        string   `json:"homeAccent"`
	HomeLede          string   `json:"homeLede"`
	HomeCta           string   `json:"homeCta"`
	HomeHow           string   `json:"homeHow"`
	SearchLabel       string   `json:"searchLabel"`
	SearchPlaceholder string   `json:"searchPlaceholder"`
	CategoriesLabel   string   `json:"categoriesLabel"`
	AllCategories     string   `json:"allCategories"`
	ResultCount       string   `json:"resultCount"`
	SearchEmpty       string   `json:"searchEmpty"`
	FeaturedTitle     string   `json:"featuredTitle"`
	FeaturedSub       string   `json:"featuredSub"`
	AllTitle          string   `json:"allTitle"`
	AllSub            string   `json:"allSub"`
	WhatYouGet        string   `json:"whatYouGet"`
	WhatToSend        string   `json:"whatToSend"`
	PriceLabel        string   `json:"priceLabel"`
	DeliveryLabel     string   `json:"deliveryLabel"`
	DeliveryFormat    string   `json:"deliveryFormat"`
	OrderCta          string   `json:"orderCta"`
	OrderNote         string   `json:"orderNote"`
	Back              string   `json:"back"`
	HowTitle          string   `json:"howTitle"`
	HowSteps          []string `json:"howSteps"`
	RulesTitle        string   `json:"rulesTitle"`
	Rules             []string `json:"rules"`
	RelatedTitle      string   `json:"relatedTitle"`
	Footer1           string   `json:"footer1"`
	Footer2           string   `json:"footer2"`
	Footer3           string   `json:"footer3"`
}

type Site struct {
	Domain     string     `json:"domain"`
	Email      string     `json:"email"`
	Locales    []Locale   `json:"locales"`
	Categories []Category `json:"categories"`
	UI         []UI       `json:"ui"`
}

type CatalogProduct struct {
	Slug     string `json:"slug"`
	Category string `json:"category"`
	PriceCNY int    `json:"priceCny"`
	Days     int    `json:"days"`
	Featured bool   `json:"featured"`
}

type Catalog struct {
	Products []CatalogProduct `json:"products"`
}

type ProductCopy struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Get     []string `json:"get"`
	Send    []string `json:"send"`
}

type CategoryView struct {
	ID    string
	Label string
	Count int
}

type Card struct {
	Index         string
	Slug          string
	Title         string
	Summary       string
	CategoryID    string
	CategoryLabel string
	Price         int
	Days          int
	Delivery      string
	Featured      bool
	Href          string
}

type ProductView struct {
	Card
	Get    []string
	Send   []string
	Mailto string
}

type Alternate struct {
	Lang string
	Href string
}

type PageView struct {
	Kind        string
	Locale      Locale
	Locales     []Locale
	UI          UI
	Root        string
	Domain      string
	Email       string
	Canonical   string
	PageTitle   string
	Description string
	Alternates  []Alternate
	IsCatalog   bool
	Categories  []CategoryView
	Products    []Card
	Featured    []Card
	ResultText  string
	Product     *ProductView
	Related     []Card
}

func loadJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func loadSite(root string) (Site, error) {
	var s Site
	if err := loadJSON(filepath.Join(root, "data", "site.json"), &s); err != nil {
		return s, err
	}
	s.Domain = strings.TrimRight(s.Domain, "/")
	return s, nil
}

func loadCatalog(root string) (Catalog, error) {
	var c Catalog
	err := loadJSON(filepath.Join(root, "data", "catalog.json"), &c)
	return c, err
}

func loadCopies(root string, locales []Locale) (map[string][]ProductCopy, error) {
	out := make(map[string][]ProductCopy, len(locales))
	for _, l := range locales {
		var copies []ProductCopy
		path := filepath.Join(root, "data", "products."+l.Code+".json")
		if err := loadJSON(path, &copies); err != nil {
			return out, err
		}
		out[l.Code] = copies
	}
	return out, nil
}

func slugOK(s string) bool {
	ok, _ := regexp.MatchString(`^[a-z0-9]+(?:-[a-z0-9]+)*$`, s)
	return ok
}

func validateAll(site Site, cat Catalog, copies map[string][]ProductCopy) error {
	if site.Domain == "" || site.Email == "" {
		return fmt.Errorf("domain and email are required")
	}
	if len(site.Locales) != 3 {
		return fmt.Errorf("expected 3 locales, got %d", len(site.Locales))
	}
	if len(site.UI) != len(site.Locales) {
		return fmt.Errorf("expected one UI record per locale")
	}
	if len(site.Categories) != 10 {
		return fmt.Errorf("expected 10 categories, got %d", len(site.Categories))
	}
	if len(cat.Products) != expectedProducts {
		return fmt.Errorf("expected %d products, got %d", expectedProducts, len(cat.Products))
	}
	catSet := make(map[string]bool, len(site.Categories))
	for _, c := range site.Categories {
		if c.ID == "" || c.Label["en"] == "" || c.Label["zh"] == "" || c.Label["tr"] == "" {
			return fmt.Errorf("category %q is missing its labels", c.ID)
		}
		catSet[c.ID] = true
	}
	uiSet := make(map[string]bool, len(site.UI))
	for _, u := range site.UI {
		if u.Locale == "" || u.MetaTitle == "" || u.HomeHeadline == "" || u.AllTitle == "" {
			return fmt.Errorf("UI record is incomplete for %q", u.Locale)
		}
		if len(u.HowSteps) != 4 || len(u.Rules) != 4 {
			return fmt.Errorf("UI %s has the wrong rule or step count", u.Locale)
		}
		for _, v := range []string{u.Skip, u.BrandLine, u.LangLabel, u.CatalogNav, u.RulesNav,
			u.HomeKicker, u.HomeAccent, u.HomeLede, u.HomeCta, u.HomeHow, u.SearchLabel,
			u.SearchPlaceholder, u.CategoriesLabel, u.AllCategories, u.ResultCount,
			u.SearchEmpty, u.FeaturedTitle, u.FeaturedSub, u.AllSub, u.WhatYouGet,
			u.WhatToSend, u.PriceLabel, u.DeliveryLabel, u.DeliveryFormat, u.OrderCta,
			u.OrderNote, u.Back, u.HowTitle, u.RulesTitle, u.RelatedTitle, u.Footer1,
			u.Footer2, u.Footer3} {
			if v == "" {
				return fmt.Errorf("UI %s has an empty string", u.Locale)
			}
		}
		uiSet[u.Locale] = true
	}
	localeSet := make(map[string]bool, len(site.Locales))
	for _, l := range site.Locales {
		if !uiSet[l.Code] {
			return fmt.Errorf("no UI for locale %q", l.Code)
		}
		localeSet[l.Code] = true
	}
	seenSlug := make(map[string]bool, len(cat.Products))
	byCat := make(map[string]int)
	featured := 0
	for _, p := range cat.Products {
		if p.Slug == "" || !slugOK(p.Slug) || seenSlug[p.Slug] {
			return fmt.Errorf("bad or duplicate slug %q", p.Slug)
		}
		seenSlug[p.Slug] = true
		if !catSet[p.Category] {
			return fmt.Errorf("unknown category %q for %q", p.Category, p.Slug)
		}
		if p.PriceCNY <= 0 {
			return fmt.Errorf("%s has no CNY price", p.Slug)
		}
		if p.Days < 1 || p.Days > 5 {
			return fmt.Errorf("%s has an unsupported delivery time", p.Slug)
		}
		byCat[p.Category]++
		if p.Featured {
			featured++
		}
	}
	for _, c := range site.Categories {
		if byCat[c.ID] != 10 {
			return fmt.Errorf("category %s has %d products, want 10", c.ID, byCat[c.ID])
		}
	}
	if featured != 10 {
		return fmt.Errorf("expected 10 featured products, got %d", featured)
	}
	for _, l := range site.Locales {
		if !localeSet[l.Code] {
			return fmt.Errorf("bad locale %q", l.Code)
		}
		list := copies[l.Code]
		if len(list) != expectedProducts {
			return fmt.Errorf("%s has %d copies, want %d", l.Code, len(list), expectedProducts)
		}
		for i, p := range list {
			if p.Slug != cat.Products[i].Slug {
				return fmt.Errorf("%s copy %d has slug %q, want %q", l.Code, i, p.Slug, cat.Products[i].Slug)
			}
			if p.Title == "" || p.Summary == "" || len(p.Get) < 2 || len(p.Send) < 2 {
				return fmt.Errorf("%s copy %q is incomplete", l.Code, p.Slug)
			}
			for _, s := range append([]string{p.Title, p.Summary}, append(p.Get, p.Send...)...) {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("%s copy %q contains an empty line", l.Code, p.Slug)
				}
			}
		}
	}
	return nil
}

func resultText(template string, n int) string {
	return strings.ReplaceAll(template, "{n}", strconv.Itoa(n))
}

func delivery(ui UI, days int) string {
	return fmt.Sprintf(ui.DeliveryFormat, days)
}

func alternates(site Site, slug string) []Alternate {
	out := make([]Alternate, 0, len(site.Locales)+1)
	for _, l := range site.Locales {
		href := site.Domain + "/" + l.Code + "/"
		if slug != "" {
			href += slug + "/"
		}
		out = append(out, Alternate{Lang: l.HTMLLang, Href: href})
	}
	xDefault := site.Domain + "/en/"
	if slug != "" {
		xDefault += slug + "/"
	}
	out = append(out, Alternate{Lang: "x-default", Href: xDefault})
	return out
}

func makeCards(site Site, products []CatalogProduct, copies []ProductCopy, root, locale string, cats map[string]string, ui UI) []Card {
	cards := make([]Card, 0, len(products))
	for i, p := range products {
		c := copies[i]
		cards = append(cards, Card{
			Index:         fmt.Sprintf("%03d", i+1),
			Slug:          p.Slug,
			Title:         c.Title,
			Summary:       c.Summary,
			CategoryID:    p.Category,
			CategoryLabel: cats[p.Category],
			Price:         p.PriceCNY,
			Days:          p.Days,
			Delivery:      delivery(ui, p.Days),
			Featured:      p.Featured,
			Href:          root + locale + "/" + p.Slug + "/",
		})
	}
	return cards
}

func makeCatalogView(site Site, locale Locale, ui UI, cards []Card, root string) PageView {
	cats := make([]CategoryView, 0, len(site.Categories))
	for _, c := range site.Categories {
		count := 0
		for _, card := range cards {
			if card.CategoryID == c.ID {
				count++
			}
		}
		cats = append(cats, CategoryView{ID: c.ID, Label: c.Label[locale.Code], Count: count})
	}
	featured := make([]Card, 0, 10)
	for _, c := range cards {
		if c.Featured {
			featured = append(featured, c)
		}
	}
	return PageView{
		Kind:        "catalog",
		Locale:      locale,
		Locales:     site.Locales,
		UI:          ui,
		Root:        root,
		Domain:      site.Domain,
		Email:       site.Email,
		Canonical:   site.Domain + "/" + locale.Code + "/",
		PageTitle:   ui.MetaTitle,
		Description: ui.MetaDescription,
		Alternates:  alternates(site, ""),
		IsCatalog:   true,
		Categories:  cats,
		Products:    cards,
		Featured:    featured,
		ResultText:  resultText(ui.ResultCount, len(cards)),
	}
}

func makeProductView(site Site, locale Locale, ui UI, p CatalogProduct, c ProductCopy, card Card, cards []Card, root string) PageView {
	related := make([]Card, 0, 3)
	for _, x := range cards {
		if x.CategoryID == p.Category && x.Slug != p.Slug && len(related) < 3 {
			related = append(related, x)
		}
	}
	subject := fmt.Sprintf("Mira: %s (¥%d)", c.Title, p.PriceCNY)
	mailto := "mailto:" + site.Email + "?subject=" + url.QueryEscape(subject)
	product := &ProductView{
		Card:   card,
		Get:    c.Get,
		Send:   c.Send,
		Mailto: mailto,
	}
	description := c.Summary + " " + ui.PriceLabel + ": ¥" + strconv.Itoa(p.PriceCNY) + ". " + ui.OrderNote
	return PageView{
		Kind:        "product",
		Locale:      locale,
		Locales:     site.Locales,
		UI:          ui,
		Root:        root,
		Domain:      site.Domain,
		Email:       site.Email,
		Canonical:   site.Domain + "/" + locale.Code + "/" + p.Slug + "/",
		PageTitle:   c.Title + " — Mira",
		Description: description,
		Alternates:  alternates(site, p.Slug),
		Product:     product,
		Related:     related,
	}
}

func writeTemplate(path string, tpl *template.Template, data PageView) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := tpl.Execute(f, data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func copyAssets(root, out string) error {
	dir := filepath.Join(out, "assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"design-tokens.css", "design-components.css", "fonts.css", "site.css", "site.js", "lab.js", "favicon.svg"} {
		if err := copyFile(filepath.Join(root, "web", "assets", name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	fontDir := filepath.Join(out, "assets", "fonts")
	if err := os.MkdirAll(fontDir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(root, "web", "assets", "fonts"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".woff2") {
			continue
		}
		if err := copyFile(filepath.Join(root, "web", "assets", "fonts", entry.Name()), filepath.Join(fontDir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

const chooserPage = `<!doctype html>
<html lang="en" data-theme="light" data-accent="mira">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Mira — 100 small services</title>
  <meta name="description" content="Mira — 100 small services. Choose a language.">
  <link rel="icon" href="./assets/favicon.svg" type="image/svg+xml">
  <link rel="stylesheet" href="./assets/design-tokens.css">
  <link rel="stylesheet" href="./assets/fonts.css">
  <link rel="stylesheet" href="./assets/design-components.css">
  <style>
    *{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--bg);color:var(--text);font:18px/1.5 var(--font-body)}
    main{width:min(40rem,calc(100% - 2 * var(--grid-margin)));padding:2rem 0}
    h1{margin:0 0 .6rem;font-size:clamp(var(--text-3xl),8vw,var(--text-6xl));line-height:.95;letter-spacing:-.04em}
    p{margin:0 0 1.4rem}
    ul{list-style:none;margin:0;padding:0;display:grid;gap:.6rem}
    a:after{content:"→";font-weight:400;margin-left:auto}
  </style>
</head>
<body>
<main>
  <p class="ds-eyebrow">Mira · 100 small services</p>
  <h1>Choose a language.</h1>
  <p class="ds-lead">One catalog. Three languages. Prices in CNY. Payment by Alipay.</p>
  <ul>
    <li><a class="ds-btn ds-btn--ghost ds-btn--block" href="./en/" lang="en">English</a></li>
    <li><a class="ds-btn ds-btn--ghost ds-btn--block" href="./zh/" lang="zh-Hans">简体中文</a></li>
    <li><a class="ds-btn ds-btn--ghost ds-btn--block" href="./tr/" lang="tr">Türkçe</a></li>
  </ul>
  <script>
    (function () {
      var lang = (navigator.language || "en").toLowerCase();
      if (lang.indexOf("zh") === 0) { location.replace("zh/"); return; }
      if (lang.indexOf("tr") === 0) { location.replace("tr/"); return; }
      location.replace("en/");
    })();
  </script>
</main>
</body>
</html>
`

func writeSitemap(site Site, cat Catalog, out string) error {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, l := range site.Locales {
		b.WriteString("  <url><loc>" + site.Domain + "/" + l.Code + "/</loc></url>\n")
	}
	for _, l := range site.Locales {
		for _, p := range cat.Products {
			b.WriteString("  <url><loc>" + site.Domain + "/" + l.Code + "/" + p.Slug + "/</loc></url>\n")
		}
	}
	b.WriteString("</urlset>\n")
	return os.WriteFile(filepath.Join(out, "sitemap.xml"), []byte(b.String()), 0o644)
}

func build(root, out string) error {
	site, err := loadSite(root)
	if err != nil {
		return err
	}
	cat, err := loadCatalog(root)
	if err != nil {
		return err
	}
	copies, err := loadCopies(root, site.Locales)
	if err != nil {
		return err
	}
	if err := validateAll(site, cat, copies); err != nil {
		return err
	}
	tpl, err := template.ParseFiles(filepath.Join(root, "web", "page.html"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	uiByLocale := make(map[string]UI, len(site.UI))
	for _, u := range site.UI {
		uiByLocale[u.Locale] = u
	}
	for _, locale := range site.Locales {
		ui := uiByLocale[locale.Code]
		cats := make(map[string]string, len(site.Categories))
		for _, c := range site.Categories {
			cats[c.ID] = c.Label[locale.Code]
		}
		cards := makeCards(site, cat.Products, copies[locale.Code], "../", locale.Code, cats, ui)
		catView := makeCatalogView(site, locale, ui, cards, "../")
		if err := writeTemplate(filepath.Join(out, locale.Code, "index.html"), tpl, catView); err != nil {
			return err
		}
		detailCards := makeCards(site, cat.Products, copies[locale.Code], "../../", locale.Code, cats, ui)
		for i, p := range cat.Products {
			view := makeProductView(site, locale, ui, p, copies[locale.Code][i], detailCards[i], detailCards, "../../")
			if err := writeTemplate(filepath.Join(out, locale.Code, p.Slug, "index.html"), tpl, view); err != nil {
				return err
			}
		}
	}
	if err := copyAssets(root, out); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "index.html"), []byte(chooserPage), 0o644); err != nil {
		return err
	}
	if err := writeSitemap(site, cat, out); err != nil {
		return err
	}
	robots := "User-agent: *\nAllow: /\nSitemap: " + site.Domain + "/sitemap.xml\n"
	if err := os.WriteFile(filepath.Join(out, "robots.txt"), []byte(robots), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "CNAME"), []byte("mira.alterfo.ru\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, ".nojekyll"), nil, 0o644)
}

func main() {
	out := flag.String("out", "docs", "output directory")
	flag.Parse()
	if err := build(".", *out); err != nil {
		fmt.Fprintln(os.Stderr, "build failed:", err)
		os.Exit(1)
	}
	fmt.Println("built", *out)
}
