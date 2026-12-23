package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestPlainToot(t *testing.T) {
	r := Round{Items: []Item{
		{App: "stirling", Name: "Stirling PDF", Family: "bolha", From: "3.4.0", To: "3.5.0", URL: "spdf.bolha.in"},
		{App: "psono", Name: "Cofre Bolha", Component: "web UI", Family: "bolha", From: "4.9.7", To: "4.9.8"},
		{App: "x", Name: "Site", Family: "gcn", URL: "x.gcn.sh"},
		{App: "y", Name: "Nada", Family: "gcn"},
	}}
	link := "https://updates.test/r/2026-11-22-1"
	want := "Bolha Updates\n\n• Stirling PDF 3.4.0→3.5.0 · spdf.bolha.in\n• Cofre Bolha (web UI) 4.9.7→4.9.8\n\n" +
		"GCN Updates\n\n• Site · x.gcn.sh\n• Nada\n\n" + link + "\n\n#bolhaverso"
	if got := plainToot(r, link, "#bolhaverso"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := plainToot(Round{Items: r.Items[3:]}, "", ""); got != "GCN Updates\n\n• Nada" {
		t.Errorf("no link, no tags: %q", got)
	}
}

// What the page previews is what goes out, in the format the settings say, and a format
// changed under an open page posts nothing.
func TestPublishPlainText(t *testing.T) {
	f := newFixture(t, true)
	c := f.login("Magos")
	d := f.draft(Round{Items: []Item{{App: "memos", Name: "Memos", Family: "gcn", From: "1.0.0", To: "1.1.0", URL: "memos.gcn.sh"}}})
	publish := func() int {
		hash, csrf, cc := f.draftForm(d.ID, c)
		if strings.Contains(f.get("/drafts/"+d.ID, c).Body.String(), "## GCN Updates") == f.s.posting().plain {
			t.Errorf("preview is not in the format in force (plain %v)", f.s.posting().plain)
		}
		// an old page: its hash was made with Markdown
		if f.s.posting().plain {
			old := roundHash(d, toot(d, f.s.link(d.ID), f.s.cfg.tags), f.s.cfg.visibility)
			if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {old}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc); w.Code != 409 || f.masto.postCount() != 0 {
				t.Fatalf("format changed under the page: %d, %d posts", w.Code, f.masto.postCount())
			}
		}
		return f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc).Code
	}
	cfg := f.s.cfg
	cfg.plain = true
	f.s.setPosting(cfg)
	if code := publish(); code != 303 || f.masto.postCount() != 1 {
		t.Fatalf("publish: %d, %d posts", code, f.masto.postCount())
	}
	p := f.masto.posts[0]
	if p.Get("content_type") != "text/plain" || p.Get("status") != plainToot(d, f.s.link(d.ID), cfg.tags) {
		t.Errorf("posted %q as %q", p.Get("status"), p.Get("content_type"))
	}

	f.s.setPosting(f.s.cfg)
	d = f.draft(Round{Items: d.Items})
	if code := publish(); code != 303 || f.masto.posts[1].Get("content_type") != "text/markdown" {
		t.Errorf("markdown again: %d %v", code, f.masto.posts)
	}
}

func TestPostMarkdownSetting(t *testing.T) {
	for file, plain := range map[string]bool{
		"lang: en":                    false,
		"posting:\n  markdown: true":  false,
		"posting:\n  markdown: false": true,
	} {
		f, err := parseConfigFile([]byte(file))
		if err != nil {
			t.Fatalf("%q: %v", file, err)
		}
		c, err := loadConfigFrom(f.over(func(string) string { return "" }), false)
		if err != nil || c.plain != plain {
			t.Errorf("%q: plain %v, %v", file, c.plain, err)
		}
	}
	if _, err := parseConfigFile([]byte("posting:\n  markdown: maybe")); err == nil {
		t.Error("a word that is not true or false was accepted")
	}
}

// The pages point to the Mastodon account only while posting to it is on.
func TestAccountLinkOnlyWhenPosting(t *testing.T) {
	for _, on := range []bool{true, false} {
		f := newFixture(t, on)
		c := f.login("Magos")
		for _, lang := range []string{"pt", "en"} {
			for _, path := range []string{"/", "/apps", "/search", "/api-docs", "/release-notes", "/nothing-here"} {
				body := f.get(path + "?lang=" + lang).Body.String()
				if strings.Contains(body, "https://bolha.us/@atualizacoes") != on {
					t.Errorf("posting %v: %s (%s): the account's link is wrong", on, path, lang)
				}
				if !on && path != "/release-notes" && strings.Contains(body, "@atualizacoes") {
					t.Errorf("posting off: %s (%s) names the account", path, lang)
				}
			}
			if strings.Contains(f.get("/drafts?lang="+lang, c).Body.String(), "@atualizacoes") != on {
				t.Errorf("posting %v: /drafts (%s)", on, lang)
			}
		}
	}
}
