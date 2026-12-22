# Mira

Mira is one static catalogue of 100 small, fixed-scope services.

- Languages: English, Simplified Chinese, Turkish.
- Pages: one catalogue and 100 product pages per language.
- Design: the shared alterfo BDUI token and component system.
- Navigation: language, then product. Categories are filters, not separate routes.
- Price: CNY only, shown as ¥ and CNY. The order path uses Alipay.
- Hosting: static files in `docs/`, served by GitHub Pages.
- Mailbox: the receive-only service for `mira@alterfo.ru` is prepared and documented in [cmd/mail](cmd/mail/README.md). DNS activation is pending.

The catalogue is the product. There are no per-product subdomains, accounts, or website backend.
The separate receive-only mail service is prepared on the shared FreeBSD VPS. The public site keeps its current working order address until an external message is stored in the mailbox.

## Routes

```
/                         language chooser
/en/ /zh/ /tr/            catalogue
/en/<slug>/ ...           product page
/assets/                  shared CSS, JS, SVG, local fonts
/sitemap.xml
```

Every built page is depth 2 at most: language → product. All internal links are relative. Canonical and hreflang links use `https://mira.alterfo.ru`.

## Source data

- `data/site.json` — domain, email, language records, ten category labels, three UI dictionaries.
- `data/catalog.json` — 100 product records: `slug`, `category`, `priceCny`, `days`, `featured`.
- `data/products.en.json` — English copy.
- `data/products.zh.json` — Simplified Chinese copy.
- `data/products.tr.json` — Turkish copy.

All four lists use the same order. Each product has exactly three `get` lines and two `send` lines. There are ten categories with ten products each and ten featured products. `validateAll` enforces these invariants during the build.

The price is stored once as an integer in `priceCny`. Pages render it as `¥299 CNY`. Do not add RUB prices and never convert RUB to CNY. Alipay is the payment rail; the site itself does not collect payment.

## Build and verify

Go 1.26.2. The site generator uses only the standard library; the mail package uses `golang.org/x/text` for charset decoding.

```sh
gofmt -w cmd/site/*.go cmd/translate/*.go cmd/mail/*.go
go test ./...
go vet ./...
go run ./cmd/site -out docs
```

The build writes 304 HTML pages: the chooser, three catalogues, and 300 product pages. Tests check record counts, copy shape, translated content, generated pages, sitemap size, and that every internal link resolves.

`docs/` is generated. Edit the template, styles, or source data; do not edit generated HTML by hand.

## Translation utility

`cmd/translate` calls the local Ollama model on ai-box over LAN. It translates ten English records per request, validates structure and slugs, and resumes from `data/.translate.<lang>.json` if interrupted.

```sh
go run ./cmd/translate -lang zh
go run ./cmd/translate -lang tr
```

The normal build needs no network and no model. Machine translations should still get a human spot-check before publication.

## Design system

Mira consumes the shared alterfo design system. Do not add product-local colour, type, spacing, grid or radius tokens.

- `web/assets/design-tokens.css` and `web/assets/design-components.css` are copies of the generated `dist/` files from `~/dev/system/design-system`.
- `web/assets/fonts.css` and the six WOFF2 files are copies of its self-hosted Onest and IBM Plex Mono assets.
- The `<html>` element sets `data-theme="light"` and `data-accent="mira"`. The Mira accent is derived once from `#b23c26` with `cmd/accent`.
- Shared components supply buttons, eyebrow labels, leads, tags, fields, inputs, cards, notices, and icon tiles. Product CSS supplies only the Mira layout and catalogue-specific blocks.
- The fixed grid is 12 columns, 24px gutter, 24px margin, and 1200px maximum. Radius uses the fixed 10-step token scale.
- Search and category filters work without a framework. Without JavaScript, all 100 products stay visible.
- No external CDN, tracking script, or web font request.

## Deploy

GitHub Pages serves `docs/` from `main`. The build includes `docs/CNAME` for `mira.alterfo.ru`, and the DNS record is `CNAME mira → alterfo.github.io`. HTTPS is enforced.

Production: `https://mira.alterfo.ru/`

The `https://alterfo.github.io/mira/` preview URL redirects to production.

## Mail

The mailbox, SMTP service, web inbox, DNS records, and VPS runbook live in [cmd/mail](cmd/mail/README.md).
The website itself remains static and reads the order address from `data/site.json`.

## Widget lab

The admin at `https://mail.alterfo.ru/lab/` uses the existing mail Basic Auth.
It creates and edits text widgets, assigns a page and locale, sets the A/B weight, and shows views, clicks and CTR.
State persists in `/var/db/mira-mail/widgets.json`.

Every catalogue and product page contains a hidden widget slot and `assets/lab.js`. The no-JS language chooser has no slot.
On `mira.alterfo.ru` the loader calls `https://mail.alterfo.ru/api/widget/assign`; a CTA click posts to `/api/widget/click`.
The API returns plain text and a validated link, never HTML.
`/api/widget/*` is the only public widget route and bypasses mail Basic Auth; `/lab/` stays protected.

## Fonts

Onest and IBM Plex Mono are distributed under the SIL Open Font License. The WOFF2 files are copied from the shared design system.
