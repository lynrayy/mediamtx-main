// questStreamReciever — один exe для Windows.
//
// Запуск: рядом с exe лежит settings.ini (создаётся автоматически при первом
// запуске). Сервер поднимает только WebRTC (публикация экрана из браузера и
// просмотр), остальные протоколы MediaMTX отключены. Сертификат HTTPS
// генерируется автоматически и хранится в
// %LOCALAPPDATA%\questStreamReciever\auto.crt / auto.key — в папке
// программы лишних файлов не появляется.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/bluenviron/mediamtx/internal/core"
)

const appName = "questStreamReciever"
const streamPath = "screen"

const appVersion = "1.1.0"

type settings struct {
	Port        int
	ICEPort     int
	HTTPS       bool
	Username    string
	Password    string
	OpenBrowser bool
}

func defaultSettings() *settings {
	return &settings{
		Port:        8889,
		ICEPort:     8189,
		HTTPS:       true,
		OpenBrowser: true,
	}
}

const defaultSettingsINI = `; questStreamReciever — настройки
; Файл лежит рядом с questStreamReciever.exe.
; Изменения вступают в силу после перезапуска программы.

; Версия приложения (синхронизируется с метаданными exe при сборке).
version=__APP_VERSION__

[server]

; Порт веб-интерфейса (https) и WebRTC-сигналинга.
port=8889

; UDP-порт WebRTC (ICE). Должен быть свободен и открыт в файерволе
; вместе с основным портом.
icePort=8189

; https=true — обязательно для захвата экрана (getDisplayMedia)
; в браузере ДРУГОГО устройства: по обычному http браузер это запрещает.
; Сертификат генерируется автоматически один раз и хранится в
; %LOCALAPPDATA%\questStreamReciever\ (не в папке программы).
; При первом открытии браузер покажет предупреждение о самоподписанном
; сертификате — нажмите "Дополнительно" -> "Перейти на сайт".
https=true

; Открыть главную страницу в браузере этого компьютера при старте.
openBrowser=true

; Необязательная защита по логину/паролю.
; Оставьте оба поля пустыми — доступ без пароля (только для доверенной сети!).
username=
password=
`

func parseBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "yes", "1", "on":
		return true, true
	case "false", "no", "0", "off":
		return false, true
	}
	return false, false
}

func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	return v
}

// loadSettings reads settings.ini. If the file does not exist, a default one
// is created next to the executable (best effort: failure to write is not
// fatal, built-in defaults are used).
func loadSettings(path string) *settings {
	s := defaultSettings()

	byts, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			config := strings.ReplaceAll(defaultSettingsINI, "__APP_VERSION__", appVersion)
			if werr := os.WriteFile(path, []byte(config), 0o644); werr == nil {
				fmt.Printf(ui.settingsCreated, path)
			} else {
				fmt.Printf(ui.settingsCreateFailed, path, werr)
			}
		} else {
			fmt.Printf(ui.settingsReadFailed, path, err)
		}
		return s
	}

	for _, line := range strings.Split(string(byts), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		key := strings.ToLower(unquote(line[:eq]))
		val := unquote(line[eq+1:])

		switch key {
		case "port":
			if n, err := strconv.Atoi(val); err == nil && n >= 1 && n <= 65535 {
				s.Port = n
			} else {
				fmt.Printf(ui.invalidPort, val, s.Port)
			}
		case "iceport":
			if n, err := strconv.Atoi(val); err == nil && n >= 1 && n <= 65535 {
				s.ICEPort = n
			} else {
				fmt.Printf(ui.invalidICEPort, val, s.ICEPort)
			}
		case "https":
			if b, ok := parseBool(val); ok {
				s.HTTPS = b
			}
		case "openbrowser", "openbrowseratstart":
			if b, ok := parseBool(val); ok {
				s.OpenBrowser = b
			}
		case "username", "user":
			s.Username = val
		case "password", "pass":
			s.Password = val
		}
	}

	if (s.Username == "") != (s.Password == "") {
		fmt.Print(ui.authIncomplete)
		s.Username = ""
		s.Password = ""
	}

	return s
}

func yamlSingleQuoted(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// certPaths returns where the auto-generated TLS certificate lives:
// %LOCALAPPDATA%\questStreamReciever\auto.crt / auto.key, so the folder with
// the exe stays clean (only questStreamReciever.exe + settings.ini).
func certPaths() (certPath string, keyPath string) {
	dir := ""
	// UserCacheDir is %LOCALAPPDATA% on Windows (UserConfigDir would be
	// %APPDATA% / Roaming, which is wrong for a machine-local cert).
	if cfg, err := os.UserCacheDir(); err == nil && cfg != "" {
		dir = filepath.Join(cfg, appName)
	}
	if dir == "" {
		dir = filepath.Join(os.TempDir(), appName)
	}
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "auto.crt"), filepath.Join(dir, "auto.key")
}

func (s *settings) buildInternalConfig(certPath string, keyPath string) string {
	enc := "false"
	if s.HTTPS {
		enc = "true"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "logLevel: info\n")
	b.WriteString("api: false\nmetrics: false\npprof: false\nplayback: false\n")
	b.WriteString("rtsp: false\nrtmp: false\nhls: false\nsrt: false\nmoq: false\n")
	b.WriteString("webrtc: true\n")
	fmt.Fprintf(&b, "webrtcEncryption: %s\n", enc)
	fmt.Fprintf(&b, "webrtcAddress: :%d\n", s.Port)
	fmt.Fprintf(&b, "webrtcLocalUDPAddress: :%d\n", s.ICEPort)
	if s.HTTPS {
		fmt.Fprintf(&b, "webrtcServerKey: %s\n", yamlSingleQuoted(filepath.ToSlash(keyPath)))
		fmt.Fprintf(&b, "webrtcServerCert: %s\n", yamlSingleQuoted(filepath.ToSlash(certPath)))
	}
	if s.Username != "" {
		b.WriteString("authInternalUsers:\n")
		fmt.Fprintf(&b, "  - user: %s\n", yamlSingleQuoted(s.Username))
		fmt.Fprintf(&b, "    pass: %s\n", yamlSingleQuoted(s.Password))
		b.WriteString("    permissions:\n")
		b.WriteString("      - action: publish\n")
		b.WriteString("      - action: read\n")
	}
	b.WriteString("paths:\n  screen:\n    source: publisher\n")
	return b.String()
}

func (s *settings) scheme() string {
	if s.HTTPS {
		return "https"
	}
	return "http"
}

// printBanner prints the compact startup banner (console language follows
// the OS language, see consolelang.go). The home-page URL is rendered as a
// clickable hyperlink in terminals that support it.
func (s *settings) printBanner() {
	fmt.Println("============================================================")
	fmt.Print(ui.started)
	fmt.Println("------------------------------------------------------------")
	fmt.Print(ui.serverRunning)
	homeURL := fmt.Sprintf("%s://localhost:%d/", s.scheme(), s.Port)
	fmt.Printf(ui.homePage, consoleLink(homeURL))
	fmt.Println(" * * *")
	if !s.HTTPS {
		fmt.Print(ui.httpsOffWarn1)
		fmt.Print(ui.httpsOffWarn2)
	} else {
		fmt.Print(ui.certWarn1)
		fmt.Print(ui.certWarn2)
	}
	fmt.Println("============================================================")
}

func openBrowser(url string) {
	if runtime.GOOS != "windows" {
		return
	}
	// rundll32 не требует admin и работает при двойном клике по exe.
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func printUsage() {
	fmt.Printf(ui.usage, appName)
}

func main() {
	selectUI()
	enableConsoleVT()

	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	settingsPath := filepath.Join(exeDir, "settings.ini")

	for _, arg := range os.Args[1:] {
		switch {
		case arg == "--help" || arg == "-h" || arg == "help":
			printUsage()
			return
		case arg == "--version" || arg == "-version":
			fmt.Printf("%s %s (MediaMTX WebRTC)\n", appName, appVersion)
			return
		case strings.HasSuffix(strings.ToLower(arg), ".ini"):
			if filepath.IsAbs(arg) {
				settingsPath = arg
			} else {
				settingsPath = filepath.Join(exeDir, arg)
			}
		default:
			fmt.Printf(ui.unknownArg, arg)
		}
	}

	s := loadSettings(settingsPath)

	certPath, keyPath := certPaths()
	confYAML := s.buildInternalConfig(certPath, keyPath)

	tmpConf, err := os.CreateTemp("", appName+"-*.yml")
	if err != nil {
		fmt.Printf(ui.tmpCreateFailed, err)
		os.Exit(1)
	}
	defer os.Remove(tmpConf.Name())
	if _, err := tmpConf.WriteString(confYAML); err != nil {
		fmt.Printf(ui.tmpWriteFailed, err)
		os.Exit(1)
	}
	tmpConf.Close()

	coreInst, ok := core.New([]string{tmpConf.Name()})
	if !ok {
		fmt.Print(ui.pressEnter)
		_, _ = fmt.Scanln()
		os.Exit(1)
	}

	mdns := startQSRResponder()
	defer mdns.Close()

	s.printBanner()

	if s.OpenBrowser {
		openBrowser(fmt.Sprintf("%s://localhost:%d/", s.scheme(), s.Port))
	}

	coreInst.Wait()
}
