package main

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

// windowsLangCode returns "ru"/"en" from the user's preferred UI languages,
// or "" for any other language (caller falls back to English).
func windowsLangCode() string {
	langs, err := windows.GetUserPreferredUILanguages(0)
	if err != nil || len(langs) == 0 {
		return ""
	}
	v := strings.ToLower(langs[0])
	switch {
	case strings.HasPrefix(v, "ru"):
		return "ru"
	case strings.HasPrefix(v, "en"):
		return "en"
	}
	return ""
}

// enableConsoleVT turns on virtual-terminal processing so OSC 8 hyperlink
// sequences are rendered by Windows Terminal / modern console hosts.
func enableConsoleVT() {
	h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil {
		return
	}
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return
	}
	const enableVirtualTerminalProcessing = 0x0004
	_ = windows.SetConsoleMode(h, mode|enableVirtualTerminalProcessing)
}

// consoleLink renders url as a clickable OSC 8 hyperlink when stdout is a
// terminal; when piped/redirected it returns the plain URL.
func consoleLink(url string) string {
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return url
	}
	return fmt.Sprintf("\x1b]8;;%s\x1b\\%s\x1b]8;;\x1b\\", url, url)
}
