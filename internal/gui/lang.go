package gui

import (
	"strings"
	"sync/atomic"
)

// The page is shown in Japanese or English; texts made here (errors, save
// locations, game modes, block names) follow the language the page chose.
var uiEnglish atomic.Bool

// tr picks the text for the current language.
func tr(ja, en string) string {
	if uiEnglish.Load() {
		return en
	}
	return ja
}

// SetLang is called by the page with "ja" or "en".
func (a *App) SetLang(lang string) { uiEnglish.Store(lang == "en") }

// englishName makes a readable name from a block id ("polished_andesite" ->
// "Polished Andesite"); the game's English names are not on the PC.
func englishName(id string) string {
	_, name, ok := strings.Cut(id, ":")
	if !ok {
		name = id
	}
	words := strings.Split(name, "_")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
