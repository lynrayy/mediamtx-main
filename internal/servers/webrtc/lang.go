package webrtc

// Localization support (questStreamReciever).
//
// Language packs are JSON files in a "lang" folder next to the executable
// (dist/lang/en.json, dist/lang/ru.json, ...). The folder is scanned on
// every request, so adding/editing a language file takes effect on a
// browser refresh — no server restart needed.
//
// Embedded en/ru packs act as a fallback base: keys missing in a folder
// pack are filled from the embedded pack of the same language (or English).
// If the lang folder is missing/empty, only embedded English is offered,
// so the UI (default language: English) always works.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/bluenviron/mediamtx/internal/logger"
)

//go:embed i18n.js
var i18nJS []byte

//go:embed lang/en.json
var embeddedEnLang []byte

//go:embed lang/ru.json
var embeddedRuLang []byte

// Flag icons (Twemoji, CC BY 4.0 — see flags/NOTICE.txt). Emoji flags are
// not rendered by Chrome on Windows, so real SVG flags are embedded.

//go:embed flags/en.svg
var flagEnSVG []byte

//go:embed flags/ru.svg
var flagRuSVG []byte

//go:embed flags/globe.svg
var flagGlobeSVG []byte

var embeddedFlags = map[string][]byte{
	"en": flagEnSVG,
	"ru": flagRuSVG,
}

var embeddedLangPacks = map[string][]byte{
	"en": embeddedEnLang,
	"ru": embeddedRuLang,
}

var (
	reLangPack  = regexp.MustCompile(`^/lang/([a-z][a-z0-9-]*)\.json$`)
	reLangCode  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	defaultLang = "en"
)

type langMeta struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Flag string `json:"flag"`
}

type langPack struct {
	Code    string         `json:"code"`
	Name    string         `json:"name"`
	Flag    string         `json:"flag"`
	Strings map[string]any `json:"strings"`
}

func (s *httpServer) langDirPath() string {
	if s.langDir != "" {
		return s.langDir
	}
	if v := os.Getenv("QUESTSTREAMRECEIVER_LANGDIR"); v != "" {
		return v
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "lang")
	}
	return "lang"
}

// scanLangDir returns language codes found in the lang folder (file base
// names, lower-cased) mapped to their file paths, plus their metadata.
func (s *httpServer) scanLangDir() (map[string]string, []langMeta) {
	files := make(map[string]string)
	var metas []langMeta

	entries, err := os.ReadDir(s.langDirPath())
	if err != nil {
		return files, metas
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		code := strings.TrimSuffix(name, ".json")
		if !reLangCode.MatchString(code) {
			continue
		}

		path := filepath.Join(s.langDirPath(), entry.Name())
		files[code] = path

		meta := langMeta{Code: code, Name: code, Flag: "🌐"}
		if byts, err := os.ReadFile(path); err == nil {
			var raw struct {
				Name string `json:"name"`
				Flag string `json:"flag"`
			}
			if json.Unmarshal(byts, &raw) == nil {
				if raw.Name != "" {
					meta.Name = raw.Name
				}
				if raw.Flag != "" {
					meta.Flag = raw.Flag
				}
			}
		}
		metas = append(metas, meta)
	}

	sort.Slice(metas, func(i, j int) bool { return metas[i].Code < metas[j].Code })
	return files, metas
}

func (s *httpServer) availableLanguages() (string, []langMeta) {
	_, metas := s.scanLangDir()
	if len(metas) == 0 {
		// No lang folder (e.g. exe copied alone): embedded English only.
		return defaultLang, []langMeta{{Code: "en", Name: "English", Flag: "🇬🇧"}}
	}
	def := metas[0].Code
	for _, m := range metas {
		if m.Code == defaultLang {
			def = defaultLang
			break
		}
	}
	return def, metas
}

func embeddedPack(code string) *langPack {
	byts, ok := embeddedLangPacks[code]
	if !ok {
		byts = embeddedLangPacks[defaultLang]
	}
	var pack langPack
	if err := json.Unmarshal(byts, &pack); err != nil {
		return &langPack{Code: code, Strings: map[string]any{}}
	}
	if pack.Strings == nil {
		pack.Strings = map[string]any{}
	}
	return &pack
}

func mergeStringMaps(dst map[string]any, src map[string]any) map[string]any {
	for k, v := range src {
		if vm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				dst[k] = mergeStringMaps(dm, vm)
				continue
			}
		}
		dst[k] = v
	}
	return dst
}

// langPackBytes returns the merged language pack for code: embedded base
// (same language, else English) overlaid with the folder file, if present.
func (s *httpServer) langPackBytes(code string) ([]byte, bool) {
	files, _ := s.scanLangDir()
	_, inFolder := files[code]
	_, hasEmbedded := embeddedLangPacks[code]
	if !inFolder && !hasEmbedded {
		return nil, false
	}

	base := embeddedPack(code)
	merged := &langPack{
		Code:    code,
		Name:    base.Name,
		Flag:    base.Flag,
		Strings: base.Strings,
	}

	if inFolder {
		byts, err := os.ReadFile(files[code])
		if err != nil {
			s.Log(logger.Warn, "lang: cannot read %s: %v (using embedded pack)", files[code], err)
		} else {
			var overlay langPack
			if err := json.Unmarshal(byts, &overlay); err != nil {
				s.Log(logger.Warn, "lang: invalid JSON in %s: %v (using embedded pack)", files[code], err)
			} else {
				if overlay.Name != "" {
					merged.Name = overlay.Name
				}
				if overlay.Flag != "" {
					merged.Flag = overlay.Flag
				}
				if overlay.Strings != nil {
					merged.Strings = mergeStringMaps(merged.Strings, overlay.Strings)
				}
			}
		}
	}

	out, err := json.Marshal(merged)
	if err != nil {
		return nil, false
	}
	return out, true
}

func (s *httpServer) onLangList(ctx *gin.Context) {
	def, metas := s.availableLanguages()
	ctx.Header("Cache-Control", "no-cache")
	ctx.Header("Content-Type", "application/json")
	ctx.Writer.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(ctx.Writer).Encode(map[string]any{
		"default":   def,
		"languages": metas,
	})
}

// onFlag serves the embedded Twemoji flag for a language code; unknown
// codes get the generic globe icon.
func (s *httpServer) onFlag(ctx *gin.Context, code string) {
	byts, ok := embeddedFlags[code]
	if !ok {
		byts = flagGlobeSVG
	}
	ctx.Header("Cache-Control", "max-age=3600")
	ctx.Header("Content-Type", "image/svg+xml")
	ctx.Writer.WriteHeader(http.StatusOK)
	_, _ = ctx.Writer.Write(byts)
}

func (s *httpServer) onLangPack(ctx *gin.Context, code string) {
	byts, ok := s.langPackBytes(code)
	if !ok {
		s.writeErrorNoLog(ctx, http.StatusNotFound, fmt.Errorf("language not found: %s", code))
		return
	}
	ctx.Header("Cache-Control", "no-cache")
	ctx.Header("Content-Type", "application/json")
	ctx.Writer.WriteHeader(http.StatusOK)
	_, _ = ctx.Writer.Write(byts)
}
