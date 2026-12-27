package main

import (
	"strings"
	"testing"
)

// The pages of a new installation speak of nobody's services in particular (decision 0013).
func TestTextsAreNeutral(t *testing.T) {
	for lang, texts := range translations {
		for _, k := range ownTexts {
			v := texts[k]
			if v == "" {
				t.Errorf("%s: %s is in ownTexts and has no translation", lang, k)
			}
			for _, w := range []string{"bolha", "gcn", "Guto"} {
				if strings.Contains(v, w) {
					t.Errorf("%s: %s says %q", lang, k, w)
				}
			}
		}
	}
}

func TestOwnTexts(t *testing.T) {
	f := newFixture(t, false)
	fc, err := parseConfigFile([]byte("texts:\n  pt: {hero_a: O que mudou, hero_b: na <b>casa</b>, fam_gcn: oficina, feed_title: Da casa, feed_author: casa.example}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if f.s.cfg.texts, err = siteTexts(fc["REGISTRA_TEXTS"]); err != nil {
		t.Fatal(err)
	}
	pt := f.do("GET", "/?lang=pt", nil, nil).Body.String()
	for _, want := range []string{"O que mudou <em>na &lt;b&gt;casa&lt;/b&gt;</em>", "oficina", translations["pt"]["lede"]} {
		if !strings.Contains(pt, want) {
			t.Errorf("pt page without %q", want)
		}
	}
	if en := f.do("GET", "/?lang=en", nil, nil).Body.String(); !strings.Contains(en, "What was <em>updated?</em>") || strings.Contains(en, "oficina") {
		t.Error("the English page changed with the Portuguese texts")
	}
	if atom := f.do("GET", "/feed.xml", nil, nil).Body.String(); !strings.Contains(atom, "<title>Da casa</title>") || !strings.Contains(atom, "casa.example") {
		t.Errorf("feed: %.300s", atom)
	}
	if translations["pt"]["hero_a"] == "O que mudou" {
		t.Error("the translations themselves changed")
	}
}

func TestOwnTextsRefused(t *testing.T) {
	for yml, want := range map[string]string{
		"texts: {fr: {hero_a: secret-words}}":                             "pt and en",
		"texts: {pt: {nav_rounds: secret-words}}":                         "texts.pt",
		"texts: {pt: {hero_a: ' '}}":                                      "texts.pt.hero_a",
		"texts: {en: {lede: " + strings.Repeat("secret-words", 40) + "}}": "texts.en.lede",
	} {
		_, err := parseConfigFile([]byte(yml))
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret-words") {
			t.Errorf("%.40s: %v", yml, err)
		}
	}
}

// The post speaks the installation's language and uses its own titles, whoever looks at it.
func TestPostTitles(t *testing.T) {
	get := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	c, err := loadConfigFrom(get(map[string]string{"REGISTRA_BASE_URL": "https://x.example", "REGISTRA_LANG": "en", "REGISTRA_POST_ACCOUNT": "@releases",
		"REGISTRA_TEXTS": `{"en":{"post_gcn":"Ours"},"pt":{"post_gcn":"Nossos"}}`}), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"pt", "en"} {
		if got := sectionTitles(c.texts[lang]); got["gcn"] != "Ours" || got["bolha"] != "Community updates" {
			t.Errorf("%s: %v", lang, got)
		}
	}
	if name, url := accountLink("https://social.example", c.account); name != "@releases@social.example" || url != "https://social.example/@releases" {
		t.Errorf("%s %s", name, url)
	}
	if name, _ := accountLink("https://social.example", ""); name != "" {
		t.Errorf("an account nobody named: %s", name)
	}
	if _, err := loadConfigFrom(get(map[string]string{"REGISTRA_POST_ACCOUNT": `x"><script>`}), false); err == nil {
		t.Error("an account name with markup was accepted")
	}
}
