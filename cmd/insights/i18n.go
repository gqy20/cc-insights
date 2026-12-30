package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
)

type locale string

//go:embed rules/en.json
var englishCatalog []byte
var messages = func() map[string]string {
	var m map[string]string
	if err := json.Unmarshal(englishCatalog, &m); err != nil {
		panic(err)
	}
	return m
}()

func (lang locale) text(s string) string {
	if lang == "en" {
		if value, ok := messages[s]; ok {
			return value
		}
	}
	return s
}

func tr(s string) string { return locale(cfg.Language).text(s) }

func requestLocale(r *http.Request) locale {
	tag, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	tag, _, _ = strings.Cut(tag, ";")
	base, _, _ := strings.Cut(tag, "-")
	switch strings.ToLower(strings.TrimSpace(base)) {
	case "en":
		return "en"
	case "zh":
		return "zh"
	}
	return locale(cfg.Language)
}

func (lang locale) commandLabel(s string) string {
	const suffix = " (复合命令)"
	if strings.HasSuffix(s, suffix) {
		return strings.TrimSuffix(s, suffix) + lang.text(suffix)
	}
	return s
}

func (lang locale) cliBase() string {
	base := "cc-insights"
	if cfg.Demo {
		base += " --demo --provider " + string(cfg.Provider)
	}
	if lang == "en" {
		base += " --lang en"
	}
	return base
}
