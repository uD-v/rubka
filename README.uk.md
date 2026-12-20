<p align="center">
  <img src="web/static/favicon.svg" width="56" alt="логотип rubka">
</p>

<h1 align="center">rubka</h1>

<p align="center">Невелика вебпанель для власного VPS: сервіси systemd, логи, файли, домени nginx і термінал, яким зручно користуватися з телефона.</p>

<p align="center"><a href="README.md">English</a></p>

![Сторінка доменів](docs/screenshots/domains.png)

rubka складається з одного бінарника на Go, у який уже вшитий інтерфейс. Ставите його на сервер, відкриваєте домен у браузері й керуєте ботами та вебзастосунками без SSH-клієнта. Панель зроблена для тих, у кого на одному-двох VPS крутиться кілька Telegram-ботів, API та сайтів і кому набридло все робити через MobaXterm.

## Що вміє

- Показує сервіси, які ви створили в `/etc/systemd/system`, і ховає пару сотень юнітів, що прийшли разом з ОС (перемикач показує всі). Запуск, зупинка, рестарт, увімкнення й вимкнення автозапуску є і в списку, і на сторінці сервісу.
- Виводить логи journald наживо через WebSocket, з фільтрами за рівнем, часом і grep. У кожного сервісу є своя вкладка з логами.
- Відкриває й редагує будь-який файл на сервері в редакторі коду. Перед кожним збереженням rubka кладе стару версію в `/var/lib/rubka/backups`, а видалені файли переносить у кошик. Після збереження файлу з `/etc/nginx` запускається `nginx -t`, а для юніт-файлів запускається `systemd-analyze verify`.
- Читає `nginx -T`, знаходить усі `server_name` і йде по `proxy_pass` до порту, процесу, який його слухає, і юніта systemd, якому належить процес. Ви бачите ланцюжок `bot.example.com → nginx :443 → 127.0.0.1:8080 → pid 4821 → mybot.service`, термін дії сертифіката і апстріми, на яких ніхто не слухає.
- На дашборді CPU, пам'ять, диск і мережа, оновлюються кожні кілька секунд.
- Термінал у браузері (xterm.js поверх tmux). Сесія живе далі, навіть якщо закрити вкладку або на телефоні пропаде зв'язок. На сенсорних екранах є панель клавіш: Esc, Tab, липкі Ctrl і Alt, стрілки, ^C, ^D, ^Z, ^R і символи, які незручно шукати на мобільній клавіатурі.
- Вхід з паролем і кодом TOTP, блокування після 5 невдалих спроб, необов'язковий список дозволених IP і журнал усіх змін, зроблених через панель.

| Файли | Термінал | Телефон |
|---|---|---|
| ![Файли](docs/screenshots/files.png) | ![Термінал](docs/screenshots/terminal.png) | ![Телефон](docs/screenshots/mobile.png) |

## Встановлення

Потрібен VPS з Ubuntu або Debian і systemd, доступ root і домен чи піддомен, A-запис якого вказує на сервер. Порти 80 і 443 мають бути відкриті.

```bash
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash
```

Інсталер спитає домен, email для Let's Encrypt і, за бажанням, з яких IP можна відкривати панель. Далі він:

1. перевіряє, що домен вказує на цей сервер,
2. ставить nginx, certbot, tmux і qrencode, якщо їх немає,
3. завантажує бінарник релізу під ваш процесор і звіряє SHA-256,
4. створює адміністратора й друкує пароль та QR-код для застосунку автентифікації,
5. запускає `rubka.service` на `127.0.0.1:9000`,
6. додає в nginx окремий сайт для домену панелі (інші ваші сайти не змінюються) і отримує сертифікат через `certbot --nginx`.

Пароль і QR-код показуються один раз, тож збережіть їх, перш ніж закривати термінал.

Щоб обійтися без питань, передайте все флагами:

```bash
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash -s -- \
  --domain panel.example.com --email you@example.com --allow 203.0.113.7 --yes
```

Якщо хочете спершу прочитати скрипт:

```bash
curl -fsSLO https://raw.githubusercontent.com/uD-v/rubka/main/install.sh
less install.sh
sudo bash install.sh
```

### Без домену

З `--no-domain` rubka слухає тільки `127.0.0.1:9000`, а nginx інсталер не чіпає. Заходити тоді через SSH-тунель:

```bash
ssh -L 9000:127.0.0.1:9000 root@your-server
# і відкрити http://localhost:9000
```

або через Tailscale командою `tailscale serve --bg 9000`. Цей варіант підходить і тоді, коли на портах 80 і 443 уже працює Apache, Caddy чи Traefik: інсталер, знайшовши один із них, зупиняється.

## Команди на щодень

```bash
rubka passwd admin        # новий випадковий пароль, розлогінює користувача всюди
rubka totp admin          # новий секрет 2FA і QR-код
rubka totp admin -off     # вимкнути 2FA для користувача
rubka logout-all          # скинути всі сесії
rubka update              # поставити свіжий реліз, відкотитися, якщо він не стартує
rubka version
journalctl -u rubka -f    # логи самої панелі
```

Оновлення й видалення через інсталер:

```bash
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash -s -- --update
curl -fsSL https://raw.githubusercontent.com/uD-v/rubka/main/install.sh | sudo bash -s -- --uninstall
```

`--uninstall` залишає `/var/lib/rubka` (бекапи й журнал дій), якщо не додати `--purge`.

## Налаштування

`/etc/rubka/config.json`:

```json
{
  "listen": "127.0.0.1:9000",
  "domain": "panel.example.com",
  "data_dir": "/var/lib/rubka",
  "server_name": "prod-fra-1",
  "allowed_cidrs": ["203.0.113.7", "100.64.0.0/10"],
  "terminal_user": "",
  "session_hours": 12,
  "trust_proxy_headers": true
}
```

`server_name` це підпис у бічному меню (за замовчуванням ім'я хоста). `allowed_cidrs` відсікає всі інші адреси ще до сторінки входу. `terminal_user` запускає вебтермінал від цього користувача замість root. Після змін виконайте `systemctl restart rubka`.

## Безпека

Панель може все, що може root, тож ставтеся до входу в неї як до SSH-ключа.

- Не вимикайте 2FA. Інсталер вмикає її сам.
- Якщо у вас статичний IP, Tailscale або VPN, задайте `--allow`. Тоді інші адреси відхилятимуть і nginx, і rubka.
- rubka слухає тільки loopback. TLS обробляє nginx, він же передає IP клієнта в `X-Real-IP`.
- Сесія живе в cookie з HttpOnly і SameSite=Strict. Запити на зміну додатково вимагають власного заголовка й `Origin` з того ж домену, а WebSocket перевіряє `Origin`.
- П'ять невдалих спроб входу з одного IP блокують його на 15 хвилин.
- Входи, дії з сервісами, запис і видалення файлів та відкриття терміналу пишуться в `/var/lib/rubka/audit.log`. Переглянути журнал можна в панелі: Account → Audit log.

## Як воно все знаходить

Власні сервіси це звичайні файли просто в `/etc/systemd/system`. Симлінки там (їх створює `systemctl enable`) і юніти з `/usr/lib/systemd/system` вважаються системними.

Порти беруться з `/proc/net/tcp` і `/proc/net/tcp6`. Кожен сокет, що слухає, rubka зіставляє з PID через `/proc/<pid>/fd`, а ім'я юніта читає з `/proc/<pid>/cgroup`. Домени беруться з `nginx -T`, разом з блоками `upstream` і unix-сокетами. Дати сертифікатів читаються з файлів, указаних у `ssl_certificate`.

Конфіги Caddy і Traefik поки не розбираються.

## Розробка

Потрібен Go 1.24. Інтерфейс написаний звичайними JavaScript-модулями в `web/static` без збирача і вшивається в бінарник через `go:embed`.

```bash
make dev     # збирає, створює ./dev/config.json і адміністратора, запускає на 127.0.0.1:9000
make test    # gofmt, go vet, go test
make build   # dist/rubka
```

Більшості функцій потрібні root і хост із systemd, тому для перевірки зручно мати тестову віртуалку.

Кожен пуш у `main` випускає наступний patch-реліз (v0.1.1, v0.1.2 і далі). GitHub Actions збирає `linux/amd64` і `linux/arm64`, рахує `checksums.txt` і прикріплює все до релізу, звідки їх беруть `install.sh` і `rubka update`. Коміти, що змінюють лише Markdown або `docs/`, реліз не створюють, так само як коміт зі `[skip release]` у повідомленні. Щоб перейти на нову мінорну чи мажорну версію, запуште такий тег самі, наприклад `v0.2.0`, і наступні пуші продовжать від нього.

## Автори

Зроблено в [μDev](https://mudev.agency). Інтерфейс використовує [xterm.js](https://xtermjs.org), [CodeMirror 5](https://codemirror.net/5/) і шрифт [Geist](https://vercel.com/font), їхні ліцензії лежать у `web/static/vendor`.

Ліцензія MIT.
