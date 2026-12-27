package main

import (
	"encoding/json"
	"net/url"
	"os/exec"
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
	if got := plainToot(r, link, "#bolhaverso", houseTitles); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := plainToot(Round{Items: r.Items[3:]}, "", "", houseTitles); got != "GCN Updates\n\n• Nada" {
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
		if strings.Contains(f.get("/drafts/"+d.ID, c).Body.String(), "## Atualizações internas") == f.s.posting().plain {
			t.Errorf("preview is not in the format in force (plain %v)", f.s.posting().plain)
		}
		if page := f.get("/drafts/"+d.ID, c).Body.String(); strings.Contains(page, " data-plain") != f.s.posting().plain || !strings.Contains(page, `data-tags="#bolhaverso"`) {
			t.Error("the script is not told the format or the tags")
		}
		// an old page: its hash was made with Markdown
		if f.s.posting().plain {
			old := roundHash(d, toot(d, f.s.link(d.ID), f.s.cfg.tags, f.s.posting().titles), f.s.cfg.visibility)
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
	if p.Get("content_type") != "text/plain" || p.Get("status") != plainToot(d, f.s.link(d.ID), cfg.tags, f.s.posting().titles) {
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

// The editor's script writes the preview again while the person types: it must be the server's
// text, in both formats. It needs node (the CI's test job
// installs it).
func TestPreviewScriptMatchesServer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	rounds := []Round{
		{Items: []Item{{Name: "Memos", Family: "gcn", From: "1", To: "2", URL: "memos.gcn.sh"}, {Name: "Cofre", Component: "web UI", Family: "bolha", From: "4", To: "5"},
			{Name: "Site", Family: "both", URL: "x.gcn.sh"}, {Name: "Nada", Family: "bolha"}, {Name: "Novo", Family: "gcn", To: "1"}}},
		{Items: []Item{{Name: "Só um", Family: "both"}}},
	}
	secs := [][2]string{}
	for _, family := range sectionOrder {
		secs = append(secs, [2]string{family, houseTitles[family]})
	}
	const js = `const d = require("./assets/draft.js"), [f, items, s, link, tags] = JSON.parse(process.argv[1]);
process.stdout.write(d[f](items, s, link, tags))`
	for _, r := range rounds {
		items := []map[string]string{}
		for _, it := range r.Items {
			items = append(items, map[string]string{"name": it.Name, "component": it.Component, "family": it.Family, "from": it.From, "to": it.To, "url": it.URL})
		}
		for _, end := range [][2]string{{"", ""}, {"https://x.test/r/1", ""}, {"https://x.test/r/1", "#a #b"}, {"", "#a"}} {
			for f, plain := range map[string]bool{"toot": false, "plainToot": true} {
				in, _ := json.Marshal([]any{f, items, secs, end[0], end[1]})
				got, err := exec.Command(node, "-e", js, string(in)).CombinedOutput()
				if want := (postSettings{tags: end[1], plain: plain, titles: houseTitles}).text(r, end[0]); err != nil || string(got) != want {
					t.Errorf("%s: %v\nscript:\n%s\nserver:\n%s", f, err, got, want)
				}
			}
		}
	}
}

// The pages point to the Mastodon account only while posting to it is on.
func TestAccountLinkOnlyWhenPosting(t *testing.T) {
	for _, on := range []bool{true, false} {
		f := newFixture(t, on)
		f.s.cfg.instance, f.s.cfg.account = "https://bolha.us", "atualizacoes"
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
