package main

// Console language: the language of the OS UI (fallback: English).
// Only English and Russian texts exist; any other OS language falls back
// to English. POSIX locale environment variables (LC_ALL/LANG/...) take
// precedence when set, which also makes the choice testable.

import (
	"os"
	"strings"
)

type uiText struct {
	settingsCreated      string
	settingsCreateFailed string
	settingsReadFailed   string
	invalidPort          string
	invalidICEPort       string
	authIncomplete       string
	tmpCreateFailed      string
	tmpWriteFailed       string
	pressEnter           string
	unknownArg           string
	usage                string
	started              string
	serverRunning        string
	homePage             string
	certWarn1            string
	certWarn2            string
	httpsOffWarn1        string
	httpsOffWarn2        string
	mdnsUnavailable      string
}

var englishUI = uiText{
	settingsCreated:      "Created settings file: %s\n",
	settingsCreateFailed: "Could not create %s (%v), using default settings\n",
	settingsReadFailed:   "Could not read %s (%v), using default settings\n",
	invalidPort:          "settings.ini: invalid port value %q, using %d\n",
	invalidICEPort:       "settings.ini: invalid icePort value %q, using %d\n",
	authIncomplete:       "settings.ini: only username or only password is set — authentication disabled (both fields are required)\n",
	tmpCreateFailed:      "ERR: could not create temporary config: %v\n",
	tmpWriteFailed:       "ERR: could not write temporary config: %v\n",
	pressEnter:           "Press Enter to exit...\n",
	unknownArg:           "Unknown argument %q ignored (details: --help)\n",
	usage: `%s — screen streaming server from a browser (Windows, single exe)

Usage: questStreamReciever.exe [settings.ini]
  With no arguments, settings.ini next to the exe is used
  (created automatically on first run).
  --help     this help
  --version  version
`,
	started:         " questStreamReciever started\n",
	serverRunning:   " Server is running!\n",
	homePage:        " Home page: %s\n",
	certWarn1:       " The browser will warn about the self-signed certificate on first open:\n",
	certWarn2:       " “Advanced” -> “Proceed to the site”.\n",
	httpsOffWarn1:   " WARNING: https=false. A browser on ANOTHER device cannot capture\n",
	httpsOffWarn2:   " the screen over http://<IP> (https or localhost is required).\n",
	mdnsUnavailable: "mDNS (qsr.local) unavailable: %s (use the IP address instead)\n",
}

var russianUI = uiText{
	settingsCreated:      "Создан файл настроек: %s\n",
	settingsCreateFailed: "Не удалось создать %s (%v), используются настройки по умолчанию\n",
	settingsReadFailed:   "Не удалось прочитать %s (%v), используются настройки по умолчанию\n",
	invalidPort:          "settings.ini: неверное значение port=%q, используется %d\n",
	invalidICEPort:       "settings.ini: неверное значение icePort=%q, используется %d\n",
	authIncomplete:       "settings.ini: указаны только username или только password — авторизация отключена (нужны оба поля)\n",
	tmpCreateFailed:      "ERR: не удалось создать временный конфиг: %v\n",
	tmpWriteFailed:       "ERR: не удалось записать временный конфиг: %v\n",
	pressEnter:           "Нажмите Enter для выхода...\n",
	unknownArg:           "Неизвестный аргумент %q проигнорирован (подробности: --help)\n",
	usage: `%s — сервер трансляции экрана из браузера (Windows, один exe)

Использование: questStreamReciever.exe [settings.ini]
  Без аргументов используется settings.ini рядом с exe
  (создаётся автоматически при первом запуске).
  --help     эта справка
  --version  версия
`,
	started:         " questStreamReciever запущен\n",
	serverRunning:   " Сервер запущен!\n",
	homePage:        " Главная страница: %s\n",
	certWarn1:       " При первом открытии браузер предупредит о самоподписанном\n",
	certWarn2:       " сертификате: «Дополнительно» -> «Перейти на сайт».\n",
	httpsOffWarn1:   " ВНИМАНИЕ: https=false. Браузер ДРУГОГО устройства не сможет\n",
	httpsOffWarn2:   " захватить экран по http://<IP> (нужен https или localhost).\n",
	mdnsUnavailable: "mDNS (qsr.local) недоступен: %s (используйте IP-адрес)\n",
}

// ui holds the console texts for the selected language (English by default).
var ui = englishUI

func localeCodeFromString(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch {
	case strings.HasPrefix(v, "ru"):
		return "ru"
	case strings.HasPrefix(v, "en"):
		return "en"
	}
	return ""
}

func osConsoleLang() string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANGUAGE", "LANG"} {
		if code := localeCodeFromString(os.Getenv(key)); code != "" {
			return code
		}
	}
	if code := windowsLangCode(); code != "" {
		return code
	}
	return "en"
}

func selectUI() {
	if osConsoleLang() == "ru" {
		ui = russianUI
	}
}
