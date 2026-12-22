# Mira Mail

У Миры один почтовый ящик только для приёма: `mira@alterfo.ru`.
Публичный сайт использует текущий адрес для заказов, пока почтовый DNS не активирован и реальное внешнее письмо не сохранено.
Исходящей доставки и пересылки у сервиса нет.

## Сервис

- Подготовленный вход: Cloudflare Email Routing для `alterfo.ru` направляет почту в развёрнутый Email Worker `mira-mail-ingest`.
- Email Worker: `cmd/mail/cloudflare/email_worker.js`; отправляет исходное письмо на `https://mail.alterfo.ru/api/inbound` с Bearer-секретом.
- SMTP: локальный `mail.alterfo.ru:25`, со STARTTLS. Провайдер блокирует входящий TCP 25, поэтому это не путь приёма из интернета.
- Получатели: `mira@alterfo.ru` и `mira+<tag>@alterfo.ru`; другим адресам возвращается 550.
- Веб-входящие: `https://mail.alterfo.ru/`, HTTP Basic Auth.
- JSON API: `GET /api/messages`, `GET /api/message?id=<id>`, `GET /healthz` и `POST /api/inbound` (только Bearer).
- API виджетов: `GET /api/widget/assign` и `POST /api/widget/click`; оба публичны и разрешают CORS.
- Просмотрщик только читает. Он показывает список, декодированный текст и исходное письмо.
- Нет SMTP AUTH, исходящей доставки и удаления.
- Лимиты: 10 МиБ на письмо, квота 250 МиБ, 50 SMTP-соединений, 15 минут на сессию.
- Хранилище: `/var/db/mira-mail/inbox/`, один файл `.eml` с правами 0600 на письмо.
- Состояние виджетов: `/var/db/mira-mail/widgets.json`, права 0600.

К письмам добавляются служебные заголовки `Received`, `X-Mira-Envelope-From`, `X-Mira-Envelope-To` и `X-Mira-Received-At`.
Письма из Cloudflare получают `Received: from cloudflare-email-routing by mail.alterfo.ru with HTTPS`.
Исходные байты письма и концы строк CRLF сохраняются.
Слова RFC 2047 и текстовые части MIME декодируются через `golang.org/x/text`, включая windows-1251 и GBK.
Просмотрщик почты не запускает скрипты и не загружает внешние ресурсы.
Лаборатория виджетов загружает только общие BDUI CSS и локальные шрифты с `https://mira.alterfo.ru`.
Worker и endpoint ограничивают исходное письмо 10 МиБ.

## Сборка и тесты

Go 1.26.2.

```sh
go test ./...
go vet ./...
GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -o bin/mira-mail ./cmd/mail
```

## Лаборатория виджетов

Открой `https://mail.alterfo.ru/lab/` через существующую Basic Auth почты.

- Создай или измени один виджет по ID.
- Область: страница `all`, `catalog` или slug продукта; язык `all`, `en`, `zh` или `tr`.
- У виджета есть текст A, текст B, вес A от 1 до 99, необязательная подпись CTA со ссылкой и флаг показа.
- Результаты показывают просмотры, клики и CTR для каждого варианта.
- Сброс результатов очищает четыре счётчика одного виджета.
- Формы админки используют CSRF-cookie и скрытый токен; скриптов на странице нет.
- Пауза — снятый флажок. Поставленный на паузу виджет не получает новых назначений.

Публичная страница шлёт `GET /api/widget/assign?visitor=<id>&page=<slug>&locale=<code>`.
Сервер хеширует visitor и ID виджета через FNV-1a, применяет вес, увеличивает счётчик просмотров варианта и возвращает текст со ссылкой.
`visitor` — случайный ID из local storage браузера, не имя и не email.
Клик по CTA шлёт `POST /api/widget/click` с `{"widget":"...","variant":"A","visitor":"..."}`.
Клики считаются отдельно; просмотр засчитывается при назначении.
Загрузчик использует `textContent`, проверяет адрес ссылки и оставляет слот скрытым, если API не ответил.
Счётчики хранятся в памяти, сбрасываются на диск каждые две секунды и при остановке. Сохранение из админки записывает файл сразу.
Файл состояния переживает перезапуск. При ручной правке проверяй ссылки.

`/api/widget/*` публичен и отдаёт `Access-Control-Allow-Origin: *`.
Сама лаборатория закрыта Basic Auth; Caddy должен освобождать только `/api/inbound` и `/api/widget/*`.

## Развёртывание на VPS

Сервис работает на общем FreeBSD VPS `vps` по адресу `209.131.70.106`.
Он не должен менять `radarsvc`, `radar.oleg-sidorkin.ru` и другие существующие сервисы.

- Бинарник: `/usr/local/libexec/mira-mail`
- rc-скрипт: `/usr/local/etc/rc.d/mira_mail`; копия в репозитории — `cmd/mail/mira_mail.rc`
- Флаг запуска: `/etc/rc.conf.d/mira_mail` с `mira_mail_enable="YES"`
- Состояние: `/var/db/mira-mail`
- Лог: `/var/log/mira_mail.log`
- Команды: `ssh vps 'service mira_mail start'`, `stop`, `restart`
- Виртуальный хост Caddy: `mail.alterfo.ru` в `/usr/local/etc/caddy/Caddyfile`, обратный прокси на `127.0.0.1:8100`
- Caddy отключает Basic Auth только для `/api/inbound` и `/api/widget/*`; обработчик входа всё равно требует Bearer-токен.
- Caddy разрешает общие стили и шрифты с `https://mira.alterfo.ru` для страницы лаборатории.
- Журнал Caddy: `/var/log/caddy/mail.log`
- TLS-сертификат: каталог сертификатов Caddy для `mail.alterfo.ru`; rc-скрипт передаёт сервису оба пути.
- Пароль веб-доступа: `~/.config/mira/mail-web.env` на Mac, права 0600. В Caddyfile только bcrypt-хеш.
- Email Worker: `cmd/mail/cloudflare/wrangler.toml`; секрет: `MIRA_MAIL_INGEST_TOKEN`.
- Токен входа: `/usr/local/etc/mira-mail/ingest-token`, права 0600. rc-скрипт передаёт его как `-ingest-token-file`.

Сервис запускается как `daemon -r -f -P /var/run/mira_mail.pid -o /var/log/mira_mail.log`.
Pidfile супервизора важен для перезапуска: с pidfile дочернего процесса `service stop` перезапустит ребёнка.

## DNS, Email Routing и файрвол

Reg.ru — регистратор. WhoIs и публичный DNS показывают nameserver Cloudflare `chloe.ns.cloudflare.com` и `cullen.ns.cloudflare.com`.
Делегирование `.ru` переключилось на Cloudflare в 05:33 UTC 22 декабря 2026; теперь Cloudflare авторитативен.
В зоне есть прежние записи GitHub Pages для `alterfo.ru`, `mira.alterfo.ru`, `www.alterfo.ru` и `lumen.alterfo.ru`, A-запись `mail.alterfo.ru` на `209.131.70.106` и записи SMTP.

Email Routing ещё не включён. Включи его и добавь `mira@alterfo.ru` в правило Worker.
Тогда Cloudflare опубликует MX, SPF и DKIM для Email Routing.
Не называй путь приёма доказанным, пока реальное внешнее письмо не сохранено и не возвращено через `/api/messages`.

В PF на хосте добавлено узкое правило для входящего TCP 25:

```
pass in quick on $ext_if proto tcp to port 25 keep state (max-src-conn 20, max-src-conn-rate 60/60, src.track 60)
```

Резервные копии до почтовых правок: `/etc/pf.conf.mira-mail.20261222` и `/usr/local/etc/caddy/Caddyfile.mira-mail.20261222`.
Caddyfile до правки под Cloudflare ingress: `/usr/local/etc/caddy/Caddyfile.mira-cloudflare.20261222`.

## Состояние на 2026-12-22

Почтовый сервис на VPS установлен и слушает `*:25` и `127.0.0.1:8100`.
HTTPS-просмотрщик и API отвечают; локальная отправка через STARTTLS принята и сохранена.
Cloudflare Email Worker развёрнут, а `/api/inbound` без авторизации возвращает 401.

Зона Cloudflare активна и авторитативна через делегирование `.ru` (проверено в 05:33 UTC).
Email Routing всё ещё не включён: MX-записей в зоне нет, внешнее письмо на `mira@alterfo.ru` не доставлено.
`data/site.json` и сгенерированный сайт всё ещё используют `osidorkin85@gmail.com`.
Меняй этот адрес только после настоящего внешнего письма, доступного через `/api/messages`.

Сеть HexCore по-прежнему отбрасывает TCP 25 в обе стороны.
Не открывай и не перепроверяй порт 25; предполагаемый путь входа — Cloudflare Email Routing.
SMTP-баннер через собственный SOCKS-туннель VPS — локальный hairpin; он не доказывает доступность из интернета.
Для ответа с этого ящика всё ещё нужен отдельный релей или почтовый клиент.

## Проверки

```sh
whois alterfo.ru | grep -i nserver
dig +tcp alterfo.ru NS @194.190.122.17
dig +short MX alterfo.ru @chloe.ns.cloudflare.com
dig +short A mail.alterfo.ru @chloe.ns.cloudflare.com
curl -sS -o /dev/null -w '%{http_code}\n' https://mail.alterfo.ru/
curl -sS -u "$MIRA_MAIL_WEB_USER:$MIRA_MAIL_WEB_PASSWORD" https://mail.alterfo.ru/api/messages
curl -sS -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' --data '{}' https://mail.alterfo.ru/api/inbound
curl -sS 'https://mail.alterfo.ru/api/widget/assign?visitor=visitor-0001&page=catalog&locale=en'
ssh vps 'service mira_mail restart; tail -5 /var/log/mira_mail.log'
```

Для авторизованного запроса бери логин и пароль из `~/.config/mira/mail-web.env`.
Запрос без учётных данных возвращает 401.
`POST /api/inbound` без авторизации возвращает 401 с `WWW-Authenticate: Bearer`.
Для авторизованного запроса нужен `Authorization: Bearer $MIRA_MAIL_INGEST_TOKEN`.
После доставки в новой записи `GET /api/messages` должно быть исходное письмо.

WhoIs NS уже может показывать Cloudflare, когда делегирование в зоне `.ru` ещё не изменилось.
Проверяй оба ответа; только ответ зоны TLD доказывает делегирование.
Проверки порта 25 тестируют заблокированный прямой SMTP-путь и не доказывают входящую доставку.
Доказательство — настоящее внешнее письмо и сохранённое сообщение.
