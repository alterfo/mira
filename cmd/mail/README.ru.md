# Mira Mail

У Миры один собственный почтовый ящик: `mira@alterfo.ru`.
Статический сайт использует этот адрес для заказов.
Сервис только принимает почту; исходящей доставки и пересылки у него нет.

## Сервис

- SMTP: `mail.alterfo.ru:25`, с STARTTLS.
- Получатели: `mira@alterfo.ru` и `mira+<tag>@alterfo.ru`; другим адресам возвращается 550.
- Веб-входящие: `https://mail.alterfo.ru/`, HTTP Basic Auth.
- JSON API: `GET /api/messages`, `GET /api/message?id=<id>`, `GET /healthz`.
- Просмотрщик только читает. Он показывает список, декодированный текст и исходное письмо.
- Нет SMTP AUTH, исходящей доставки и удаления.
- Лимиты: 10 МиБ на письмо, квота 250 МиБ, 50 SMTP-соединений, 15 минут на сессию.
- Хранилище: `/var/db/mira-mail/inbox/`, один файл `.eml` с правами 0600 на письмо.

К письмам добавляются служебные заголовки `Received`, `X-Mira-Envelope-From`, `X-Mira-Envelope-To` и `X-Mira-Received-At`.
Исходные байты письма и концы строк CRLF сохраняются.
Слова RFC 2047 и текстовые части MIME декодируются через `golang.org/x/text`, включая windows-1251 и GBK.
Веб-интерфейс не запускает удалённые скрипты и не загружает внешние ресурсы.

## Сборка и тесты

Go 1.26.2.

```sh
go test ./...
go vet ./...
GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -o bin/mira-mail ./cmd/mail
```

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
- Журнал Caddy: `/var/log/caddy/mail.log`
- TLS-сертификат: каталог сертификатов Caddy для `mail.alterfo.ru`; rc-скрипт передаёт сервису оба пути.
- Пароль веб-доступа: `~/.config/mira/mail-web.env` на Mac, права 0600. В Caddyfile только bcrypt-хеш.

Сервис запускается как `daemon -r -f -P /var/run/mira_mail.pid -o /var/log/mira_mail.log`.
Pidfile супервизора важен для перезапуска: с pidfile дочернего процесса `service stop` перезапустит ребёнка.

## DNS и файрвол

Авторитативный DNS по-прежнему у Reg.ru.

- `mail.alterfo.ru` A `209.131.70.106`
- `alterfo.ru` MX `10 mail.alterfo.ru.`

Записи GitHub Pages для `alterfo.ru`, `mira.alterfo.ru` и `www.alterfo.ru` не изменены.
В PF на хосте добавлено узкое правило для входящего TCP 25:

```
pass in quick on $ext_if proto tcp to port 25 keep state (max-src-conn 20, max-src-conn-rate 60/60, src.track 60)
```

Резервные копии до почтовых правок: `/etc/pf.conf.mira-mail.20261222` и `/usr/local/etc/caddy/Caddyfile.mira-mail.20261222`.

## Состояние на 2026-12-22

DNS, HTTPS, веб-просмотрщик и STARTTLS на VPS работают.
Локальная отправка через STARTTLS на `127.0.0.1:25` принята и сохранена.

Сеть HexCore отбрасывает входящий TCP 25 до того, как пакеты доходят до VPS.
PF не видит подходящих пакетов; внешние проверки получают таймаут, а порт 443 доступен.
Провайдер должен открыть входящий 25, пока `mira@alterfo.ru` не может принимать внешнюю почту.
Не публикуй этот адрес в `data/site.json`, пока внешняя доставка не пройдёт.

Исходящий TCP 25 тоже закрыт провайдером.
Для ответа с этого ящика нужен отдельный релей или почтовый клиент.

## Проверки

```sh
dig +short A mail.alterfo.ru @ns1.reg.ru
dig +short MX alterfo.ru @ns1.reg.ru
curl -sS -o /dev/null -w '%{http_code}\n' https://mail.alterfo.ru/
curl -sS -u "$MIRA_MAIL_WEB_USER:$MIRA_MAIL_WEB_PASSWORD" https://mail.alterfo.ru/api/messages
ssh vps 'service mira_mail restart; tail -5 /var/log/mira_mail.log'
```

Для авторизованного запроса бери логин и пароль из `~/.config/mira/mail-web.env`.
Запрос без учётных данных возвращает 401.
