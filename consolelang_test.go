package main

import (
	"strings"
	"testing"
)

func TestLocaleCodeFromString(t *testing.T) {
	for in, want := range map[string]string{
		"ru_RU.UTF-8": "ru",
		"ru":          "ru",
		"en_US":       "en",
		"en-GB":       "en",
		"de_DE":       "",
		"":            "",
	} {
		if got := localeCodeFromString(in); got != want {
			t.Errorf("localeCodeFromString(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOSConsoleLangEnvOverride(t *testing.T) {
	t.Setenv("LANG", "ru_RU.UTF-8")
	if got := osConsoleLang(); got != "ru" {
		t.Errorf("LANG=ru_RU: got %q, want ru", got)
	}

	// LC_ALL takes precedence over LANG.
	t.Setenv("LC_ALL", "en_US")
	if got := osConsoleLang(); got != "en" {
		t.Errorf("LC_ALL=en_US LANG=ru_RU: got %q, want en", got)
	}
}

func TestConsoleLinkContainsURL(t *testing.T) {
	u := "https://localhost:8889/"
	got := consoleLink(u)
	if !strings.Contains(got, u) {
		t.Errorf("consoleLink(%q) = %q, does not contain the URL", u, got)
	}
	// In a terminal it must be an OSC 8 hyperlink; redirected output
	// stays plain. Either form contains the URL (checked above).
	if got != u && !strings.Contains(got, "\x1b]8;;") {
		t.Errorf("consoleLink(%q) = %q, want plain URL or OSC8 hyperlink", u, got)
	}
}
