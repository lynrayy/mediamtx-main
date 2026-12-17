# AGENTS.md — questStreamReciever

Инструкции для ИИ-агентов и разработчиков, работающих с этим проектом.
Общение с пользователем — по-русски, кратко и по делу; результат всегда
проверяй запуском/тестами, а не только чтением кода.

## Что это

Один Windows-exe на базе **MediaMTX** (Go, веб-сокет WebRTC): открывает
сервер захвата экрана из браузера. С одного устройства (браузер шлема/телефона)
публикуется экран (`getDisplayMedia`), с другого — просмотр. Работает только
WebRTC поверх HTTPS; остальные протоколы MediaMTX отключены конфигом.
Без Docker, без Linux, без установщика.

Готовый комплект для пользователя — папка `dist\`:

```text
dist\
├── questStreamReciever.exe
├── settings.ini
├── lang\
    ├── en.json
    └── ru.json
└── LICENSES\
    ├── GPL-2.0.txt
    └── THIRD_PARTY_NOTICES.txt
```

При записи рядом автоматически создаётся папка `recordings\`.

## Запуск и настройки

- Запуск: двойной клик по `questStreamReciever.exe`. Консольное окно должно
  быть открыто всё время стрима (можно свернуть): закрытие окна = конец
  процесса и всех сессий. Tray/service режима нет.
- `settings.ini` лежит рядом с exe; если его нет — создаётся автоматически
  с дефолтами. Ключи: `version` (информационная; источник — `appVersion` в
  `main.go`), `port` (TCP, 8889), `icePort` (UDP, 8189), `https` (true; нужен
  для захвата экрана с другого устройства), `openBrowser`, `username`/`password`
  (пусто = без авторизации). Переопределение: аргумент-путь к своему `.ini`;
  `--help`, `--version`.
- При первом запуске Windows может спросить про файервол — нужны TCP `port`
  и UDP `icePort` в частной сети.
- HTTPS-сертификат самоподписанный, генерируется один раз и лежит в
  `%LOCALAPPDATA%\questStreamReciever\auto.crt` / `auto.key` (не в dist!).
  Первый заход браузера на каждое имя (IP и `qsr.local` отдельно) покажет
  предупреждение «Дополнительно → Перейти на сайт» — это нормально и нужно
  для secure context (`getDisplayMedia` по обычному http://<LAN-IP> запрещён).
- mDNS: exe анонсирует `qsr.local` → LAN-IP этого ПК (ответчик в `mdns.go`,
  UDP 5353 multicast). Альтернатива IP, не замена: на шлеме разрешение
  `.local` зависит от резолвера устройства, IP на лендинге остаётся фолбэком.
  Тот же LAN/Wi-Fi обязателен, AP isolation ломает mDNS.

## Сборка

```powershell
.\build.ps1
```

Нужен Go ≥ 1.26 (`winget install -e --id GoLang.Go`); скрипт также находит
портативный Go в `%TEMP%\kilo\go-sdk`. При первой сборке скрипт скачивает
проверенную по SHA-256 GPL-сборку FFmpeg n9.1 с libx264 и libx265 (около 200 МБ архива),
сжимает `ffmpeg.exe` и встраивает его в приложение. Архив кэшируется в
`%TEMP%\kilo\questStreamReciever-ffmpeg`. Скрипт: при необходимости генерирует
`internal\core\VERSION` и `internal\servers\hls\hls.min.js` (встраиваемые
ассеты, в git игнорируются), собирает `dist\questStreamReciever.exe`
с PE-метаданными версии из `main.go` (`CGO_ENABLED=0`) и прибирает служебный
`questStreamReciever.exe~`. FFmpeg извлекается при первой записи в
`%LOCALAPPDATA%\questStreamReciever\ffmpeg`; лицензия GPL-2.0 и сведения о
лицензиях/сборке копируются в `dist\LICENSES\`. Версия из `appVersion` также синхронизируется в
`settings.ini` и `dist\settings.ini`; прочие пользовательские настройки не
затираются.

Важно: существующие `dist\lang\*.json` скрипт НЕ затирает. Если менял
встроенные паки в `internal\servers\webrtc\lang\` — скопируй их в `dist\lang\`
вручную, иначе dist останется со старым переводом (сервер подмешает недостающие
ключи из встроенного пака, но файлы в dist будут расходиться с исходниками).

## Архитектура и ключевые файлы

Обёртка живёт в корне (пакет `main`), upstream — в `internal\` (MediaMTX
почти без изменений; правки минимальные и точечные). Не форкай конфиг ядра
ради настроек: `main.go` читает `settings.ini`, генерирует временный YAML
в `%TEMP%\questStreamReciever-*.yml` (все протоколы false, включён только
WebRTC, `all_others: source: publisher`) и передаёт его в `core.New`.

- `main.go` — точка входа: настройки, временный конфиг, баннер в консоли,
  автозагрузка лендинга, запуск mDNS. Auth из `settings.ini` пробрасывается
  в `authInternalUsers` (publish+read); лендинг `/` специально без авторизации.
- `consolelang.go`, `console_windows.go`, `console_other.go` — язык консоли
  по языку ОС (Windows: preferred UI languages; env `LC_*`/`LANG` в приоритете;
  fallback English). URL главной в баннере — OSC 8 гиперссылка в терминале.
- `mdns.go` — минимальный mDNS-ответчик `qsr.local` (A → `localip.Preferred()`,
  TTL 120, goodbye при выключении). Ручной парсинг DNS-сообщений, без зависимостей.
- `internal\localip\localip.go` — поиск LAN IPv4: только RFC1918 (VPN/туннели
  вида 198.18/100.64 отбрасываются), `Preferred()` сначала через таблицу
  маршрутизации, потом первый RFC1918 интерфейс.
- `internal\certloader\` — авто-сертификат: SAN = `localhost`, `qsr.local`,
  имя хоста, все IP интерфейсов; устаревший авто-сертификат без нужных DNS-имён
  перегенерируется при старте. `AllowAutoCert` срабатывает только для файлов
  с именами `auto.crt`/`auto.key` (в любом каталоге).
- `internal\servers\webrtc\http_server.go` — роуты: лендинг `/` (без auth),
  `/i18n.js`, `/lang/list.json`, `/lang/<code>.json`, `/flags/<code>.svg`,
  страницы `/<path>/` (просмотр) и `/<path>/publish` (публикация; у нас path=`screen`).
- `internal\servers\webrtc\serverinfo.go` — подстановка в лендинг при отдаче:
  `__SERVER_IP__`, `__SERVER_URL__` (схема://LAN-IP:порт из конфига),
  `__SERVER_ALT_URL__` (схема://qsr.local:порт).
- `internal\servers\webrtc\lang.go` — локализация на сервере: сканирование
  папки `lang` рядом с exe на КАЖДЫЙ запрос (новый/изменённый `.json`
  подхватывается по обновлению страницы, перезапуск не нужен), мёрж с
  встроенным паком, раздача флагов Twemoji.
- `internal\servers\webrtc\i18n.js` — клиентская i18n: загрузка пака,
  переключатель языка (флаг-картинка + код, справа сверху), выбор в
  `localStorage` (`qsr-lang`), по умолчанию English. Переключатель показывается
  ТОЛЬКО на лендинге: publish/reader вызывают `init({ hideSwitcher: true })`.
- `internal\servers\webrtc\lang\*.json` — встроенные языковые паки (en/ru),
  источник правды для `dist\lang\`. Формат: `code`, `name`, `flag`, `strings`
  с секциями `common`/`landing`/`publish`/`reader`. Футер лендинга:
  `© 2026 | mediamtx - bluenviron, © 2026 | questStreamReceiver - Lynrayy`.
- `internal\servers\webrtc\flags\*.svg` — флаги Twemoji (CC BY 4.0, см.
  `flags\NOTICE.txt`): `en`=GB, `ru`, `globe` для прочих кодов. Emoji-флаги
  НЕ использовать в UI — Chrome на Windows рисует их буквами.
- `internal\servers\webrtc\publish_index.html` — страница исходящего потока:
  при открытии запрашиваются разрешения камеры и микрофона; устройства
  показываются после успешной выдачи соответствующего разрешения. Экран
  (`screen`) доступен всегда и запрашивается только по нажатию «Начать
  трансляцию»; браузеры без `getDisplayMedia` показывают сообщение о
  неподдерживаемой функции. Кодек H264 по умолчанию. Выбор источника видео сгруппирован:
  `optgroup` «📺 Screen sharing» (с опцией `screen`, вызывает системный диалог
  `getDisplayMedia`) и `optgroup` «📷 Cameras» (камеры устройства).
  Приоритет дефолта — `screen` (на Quest 2/desktop/Android ведёт на системный
  выбор экрана/приложения/окна). Подсказка под селектом меняется по платформе:
  Quest → инструкция для системного диалога Quest, Android → инструкция
  для системного диалога Android, Desktop → обычная подсказка.
  При поддержке браузера отправитель использует `maintain-framerate` для
  сетевой адаптации (снижает разрешение прежде, чем частоту кадров).
  Поверх видео справа сверху: кнопка остановки (красный квадрат: стоп треков +
  `publisher.close()` + уход на `/`, с паузой 800 мс перед навигацией для
  DTLS close) и глазик — реально останавливает превью (`pause()` +
  `srcObject=null`), публикация при этом продолжается; повторный клик цепляет
  превью обратно.
- `internal\servers\webrtc\read_index.html` (+ `reader.js`, куда добавлен
  публичный `getPeerConnection()`) — страница просмотра: ESC → главная;
  после окончания стрима автоматический уход на главную (события
  `ended`/ошибка после активного стрима + сторож `getStats`: нет роста
  inbound video bytes 4 секунды подряд). До первого трека — обычный retry.
- Кнопка записи на странице просмотра управляет native MediaMTX fMP4-захватом
  во временную папку, затем FFmpeg перекодирует все сегменты одной сессии
  (включая переподключения) в один MP4: H.264/libx264, 10 000 kbit/s с VBV,
  AAC 192 kbit/s, стерео 48 kHz. Частота фиксируется при старте: при активном
  потоке выбирается 30 или 60 FPS по статистике, до появления потока — 60 FPS;
  разрешение также фиксируется при старте. Входные кодеки и FPS могут меняться
  между сегментами, параметры результата остаются постоянными. Запись одной
  сессии имеет имя `YYYY.MM.DD HH-MM.mp4` с индексом при совпадении. Записью
  управляет только открывший её зритель; при закрытии страницы отправляется
  остановка, а heartbeat-lease останавливает захват, если браузер аварийно
  завершился. После остановки интерфейс показывает состояние асинхронного
  кодирования. При ожидании или потере потока в файле остаются временные разрывы.
- Страница просмотра задаёт для поддерживаемых браузеров jitter buffer target
  150 ms. Если средняя задержка jitter buffer держится выше 250 ms, воспроизведение
  A/V ускоряется до 1.05x, при нормализации возвращается к 1x; в неподдерживаемых
  браузерах остаётся стандартное воспроизведение.

## Что НЕ возвращать

Проект специально почищен от upstream-мусора; не добавляй обратно:
Docker (`docker\`, `.dockerignore`), `.github\`, `Makefile`, `scripts\`,
`docs\`, `api\`, `mediamtx.yml`, `logo.png`, `.golangci.yml`, `SECURITY.md`.
Сборка — только `build.ps1`. Рантайм-конфиг MediaMTX не нужен пользователю:
настройки — только `settings.ini`.

## Проверка изменений

```powershell
go vet . ./internal/localip/ ./internal/certloader/ ./internal/servers/webrtc/
go test . ./internal/certloader/ ./internal/servers/webrtc/ -run '<имена>' -count=1
```

Релевантные тесты: корень — `TestBuildMDNSResponse*`, `TestLocaleCode*`,
`TestOSConsoleLang*`, `TestConsoleLink*`; webrtc — `TestServerLang`,
`TestServerStaticPages`, `TestSubstituteServerInfo`,
`TestLandingShowsServerAddress`.

UI проверять headless Chrome на ТЕСТОВОЙ КОПИИ в `%TEMP%\kilo\` с другим
портом (`port=8899`, `icePort=8199`, `openBrowser=false`), не на `dist`:
флаги `--headless=new --ignore-certificate-errors
--use-fake-device-for-media-stream --use-fake-ui-for-media-stream` дают
фейковые камеру/экран; клики и состояния проверять через CDP
(Python `websockets` или Node), скриншоты — `Page.captureScreenshot`.

Известное: `TestServerRead` в этом окружении падает по ICE-таймауту
(много VPN/виртуальных адаптеров) — на исходном коде падает так же,
доказано откатом; не чинить и не считать регрессией своих правок.

## Грабли

- `internal\` целиком нужна сборке: даже отключённые конфигом протоколы
  компилируются (ядро на них ссылается). Не удаляй пакеты «потому что не
  используем» — только генерируемые бинарники (`mtxrpicam_*`) можно сносить.
- `internal\core\VERSION` и `internal\servers\hls\hls.min.js` — генерируемые
  embed-ассеты, без них билд падает; `build.ps1` их пересоздаёт.
- HTTPS обязателен для захвата экрана с другого устройства; режим
  `https=false` оставлен только для localhost/прокси и помечен предупреждением.
- `.git` в корне — история пользователя (коммит вида «Initial idk»);
  `dist\` тоже трекается. После правок дерева не коммитить без просьбы.
