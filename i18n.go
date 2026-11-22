package main

import (
	"net/http"
	"strings"
)

const langCookie = "updates-lang"

// translations holds every text the pages show, in pt and en. A key missing in one
// language fails TestTextsInBothLanguages.
var translations = map[string]map[string]string{
	"pt": {
		"title":       "updates",
		"lede":        "Ponto de partida dos nossos apps em Go. Troque este texto pelo que o app faz.",
		"notes":       "Novidades",
		"notes_lede":  "O que mudou em cada versão.",
		"home":        "Início",
		"source":      "código",
		"kicker":      "bolha.io · updates",
		"hero_a":      "Ponto de partida dos",
		"hero_b":      "nossos apps",
		"part_of":     "parte da",
		"part_of_gcn": "parte do",
		"error_title": "Algo deu errado",
		"error_404":   "Página não encontrada.",
		"error_500":   "Erro interno. Tente de novo em instantes.",
		"error_other": "Não foi possível atender o pedido.",
	},
	"en": {
		"title":       "updates",
		"lede":        "Starting point of our Go apps. Replace this text with what the app does.",
		"notes":       "Release notes",
		"notes_lede":  "What changed in each version.",
		"home":        "Home",
		"source":      "source code",
		"kicker":      "bolha.io · updates",
		"hero_a":      "Starting point of",
		"hero_b":      "our apps",
		"part_of":     "part of",
		"part_of_gcn": "part of",
		"error_title": "Something went wrong",
		"error_404":   "Page not found.",
		"error_500":   "Internal error. Try again in a moment.",
		"error_other": "The request could not be served.",
	},
}

// language picks pt or en: ?lang= (remembered in a cookie), then the cookie, then
// the browser's Accept-Language, then UPDATES_LANG.
func (s *server) language(w http.ResponseWriter, r *http.Request) string {
	if l := r.URL.Query().Get("lang"); translations[l] != nil {
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: l, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}) // served over HTTPS behind the proxy
		return l
	}
	if c, err := r.Cookie(langCookie); err == nil && translations[c.Value] != nil {
		return c.Value
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if base := strings.SplitN(tag, "-", 2)[0]; translations[base] != nil {
			return base
		}
	}
	return s.cfg.lang
}
