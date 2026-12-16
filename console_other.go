//go:build !windows

package main

func windowsLangCode() string {
	return ""
}

func enableConsoleVT() {
}

func consoleLink(url string) string {
	return url
}
