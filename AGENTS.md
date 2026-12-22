# Mira project agent

Read `README.md` first. English docs are canonical; update the matching `.ru.md` file in the same change.

## Commands

```sh
gofmt -w cmd/site/*.go cmd/translate/*.go cmd/mail/*.go
go test ./...
go vet ./...
go run ./cmd/site -out docs
go run ./cmd/translate -lang zh
go run ./cmd/translate -lang tr
```

Run tests after every change to `data/`, `web/`, or `cmd/`. Regenerate `docs/` after source or template changes.

## Rules

- Keep every price in integer CNY (`priceCny`). Render it as `¥N CNY`. Never add a RUB price and never convert RUB to CNY. The accepted payment rail is Alipay.
- The buy action is a mailto link to the address in `data/site.json`. Do not add checkout, forms, accounts, or payment collection without a direct request.
- Keep navigation at language → product. Categories stay a filter; never add category route segments.
- Keep all list fields as JSON arrays. `get` has exactly three items and `send` exactly two.
- `data/catalog.json` and all three `products.*.json` files share one order. Never reorder only one file. `validateAll` must pass.
- Add no price, deadline, guarantee, or claim in copy that is not present in the source record. Generate prices and delivery times from `catalog.json`.
- Do not edit generated `docs/` HTML by hand. Change `web/page.html`, `web/assets/site.css`, `web/assets/site.js`, or `data/` and rebuild.
- Do not use `text-transform: uppercase`; it breaks Turkish casing. Avoid all-caps styling for localized labels.
- Keep the single design system: shared template, palette, type scale, card grid, price block, buttons, and footer.
- Treat the shared BDUI token set as permanent for all three platforms: consume `design-tokens.css` and `design-components.css`; never add product-local palette, spacing, radius, or type tokens.
- Use local WOFF2 files from `web/assets/fonts/`. Do not add a CDN, remote font, or tracker.
- Do not add a language switch flag. Use native language labels (`English`, `简体中文`, `Türkçe`).
- Public names are limited to the repository `alterfo/mira` and hosts `mira.alterfo.ru`, `mail.alterfo.ru`, and `alterfo.github.io/mira/`. Do not create another repository, hostname, or certificate without a direct request.
- The mailbox `mira@alterfo.ru` is receive-only. The Cloudflare Email Routing, Email Worker (`cmd/mail/cloudflare/`), and VPS receive path are prepared, but DNS delegation is pending. Do not call the route proven and do not change `data/site.json` until a real external message is stored and returned by `/api/messages`. Never touch `radarsvc`, unrelated Caddy vhosts, or unrelated PF rules. See `cmd/mail/README.md`.
- Never use Oleg's personal `osidorkin85@gmail.com` as Mira's long-term public address. Change the public email only after that external-delivery proof.
- Widget experiments live in `cmd/mail` at `https://mail.alterfo.ru/lab/` behind mail Basic Auth. Only `/api/widget/assign` and `/api/widget/click` are public. Store widget copy as text, validate links with `validateWidget`, and never render HTML from widget data.
- Only catalogue and product pages have the widget slot; the no-JS language chooser has none. Do not say every generated page has it.
- Oleg has given the required access and will not do more HexCore actions. Do not ask him to open or recheck port 25. Do not retest port 25; keep the Cloudflare route.
- Never publish, push, post, or email from Oleg's accounts without a direct request. The current publication route is the `alterfo/mira` repository and GitHub Pages.
- Write code without comments. Use Go for generators, checks, and utilities.
- If you call qwen3.8 on ai-box, do not change `num_ctx`: the slot pins the default context, and another context forces a slow reload. Use the existing `/api/ps` state to confirm the loaded model.
