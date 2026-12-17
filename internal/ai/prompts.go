package ai

import (
	"fmt"
	"strings"
	"unicode"
)

// LanguageOption describes a supported translation language.
type LanguageOption struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Name  string `json:"name"`
}

// SupportedLanguages lists languages shown in the UI.
func SupportedLanguages() []LanguageOption {
	return []LanguageOption{
		{Code: "auto", Label: "自动检测", Name: "Auto Detect"},
		{Code: "zh-CN", Label: "简体中文", Name: "Simplified Chinese"},
		{Code: "zh-TW", Label: "繁体中文", Name: "Traditional Chinese"},
		{Code: "en", Label: "English", Name: "English"},
		{Code: "ja", Label: "日本語", Name: "Japanese"},
		{Code: "ko", Label: "한국어", Name: "Korean"},
		{Code: "fr", Label: "Français", Name: "French"},
		{Code: "de", Label: "Deutsch", Name: "German"},
		{Code: "es", Label: "Español", Name: "Spanish"},
		{Code: "ru", Label: "Русский", Name: "Russian"},
	}
}

func languageDisplayName(code string) string {
	for _, lang := range SupportedLanguages() {
		if strings.EqualFold(lang.Code, code) {
			return lang.Name
		}
	}
	if code == "" {
		return "Simplified Chinese"
	}
	return code
}

// DetectLanguage performs fast local script heuristics for smart zh↔en auto-routing.
func DetectLanguage(text string) string {
	var han, kana, hangul, cyrillic, latin int
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	if kana > 0 && kana*3 >= han {
		return "ja"
	}
	if hangul > 0 && hangul >= han {
		return "ko"
	}
	if han > 0 && han*2 >= latin {
		return "zh-CN"
	}
	if cyrillic > 0 && cyrillic >= latin {
		return "ru"
	}
	if latin > 0 {
		return "en"
	}
	return "auto"
}

// isSingleLookupTerm checks whether text looks like a single word or short idiom suitable for dictionary mode.
func isSingleLookupTerm(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n") {
		return false
	}
	runes := []rune(trimmed)
	if len(runes) > 36 {
		return false
	}
	words := strings.Fields(trimmed)
	if len(words) == 1 {
		// Single word without sentence-ending punctuation
		return !strings.ContainsAny(trimmed, "。！？.!?;；,，")
	}
	if len(words) <= 2 && len(runes) <= 24 {
		return !strings.ContainsAny(trimmed, "。！？.!?;；,，:")
	}
	return false
}

// BuildPrompt constructs the system/user prompt and resolves smart auto-target language.
func BuildPrompt(req TranslateRequest) PromptBundle {
	text := strings.TrimSpace(req.Text)
	source := req.SourceLang
	if source == "" {
		source = "auto"
	}
	target := req.TargetLang
	if target == "" {
		target = "zh-CN"
	}
	secondary := req.SecondaryTarget
	if secondary == "" {
		secondary = "en"
	}

	detected := source
	if source == "auto" {
		detected = DetectLanguage(text)
		// Smart flip: if user selected Chinese while target is Chinese, flip to secondaryTarget (English).
		if isSameLangFamily(detected, target) && !isSameLangFamily(target, secondary) {
			target = secondary
		}
	}

	targetName := languageDisplayName(target)
	wordMode := req.EnableWordMode && isSingleLookupTerm(text)

	var sys string
	if strings.TrimSpace(req.SystemPrompt) != "" {
		sys = strings.ReplaceAll(req.SystemPrompt, "{{targetLang}}", targetName)
		sys = strings.ReplaceAll(sys, "{{sourceLang}}", languageDisplayName(source))
	} else if wordMode {
		sys = fmt.Sprintf(
			"You are a concise, accurate bilingual dictionary and translation assistant. Translate the given word or short phrase into %s.\n"+
				"Format your response cleanly:\n"+
				"1. First line: phonetic transcription (if applicable) and primary meaning(s) grouped by part of speech.\n"+
				"2. Brief concise usage note or 1 short natural example sentence with translation.\n"+
				"Keep it tight and scannable, with no filler chatter.",
			targetName,
		)
	} else {
		sys = fmt.Sprintf(
			"You are an expert, faithful translator. Translate the user's text into natural, idiomatic %s.\n"+
				"Rules:\n"+
				"- Output ONLY the translation itself, with no preamble, explanation, or quotes.\n"+
				"- Preserve original formatting, line breaks, Markdown, code identifiers, and technical terms accurately.",
			targetName,
		)
	}

	userMsg := text
	if source != "auto" {
		userMsg = fmt.Sprintf("Translate the following %s text into %s:\n\n%s", languageDisplayName(source), targetName, text)
	}

	return PromptBundle{
		System:             sys,
		User:               userMsg,
		OriginalText:       text,
		SourceLang:         source,
		DetectedSourceLang: detected,
		EffectiveTarget:    target,
		IsWordMode:         wordMode,
	}
}

func isSameLangFamily(a, b string) bool {
	a = strings.ToLower(a)
	b = strings.ToLower(b)
	if a == b {
		return true
	}
	if strings.HasPrefix(a, "zh") && strings.HasPrefix(b, "zh") {
		return true
	}
	return false
}
