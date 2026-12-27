package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The three posts approved and published on 2026-11-22, as data. toot() must give back the
// exact text that went out (testdata/toot-0N.md), so the format never drifts.
var today = []Round{
	{Items: []Item{
		{App: "stirling-pdf", Name: "Stirling PDF", Family: "bolha", From: "3.4.0", To: "3.5.0", URL: "spdf.bolha.in"},
		{App: "jitsi", Name: "Jitsi", Family: "bolha", From: "stable-11509", To: "stable-11509-1", URL: "bolha.video"},
		{App: "etherpad", Name: "Etherpad", Component: "Jitsi", Family: "bolha", From: "3.3.20", To: "3.3.21", URL: "bolha.video"},
		{App: "psono-client", Name: "Cofre Bolha", Component: "web UI", Family: "bolha", From: "4.9.7", To: "4.9.8"},
		{App: "jitsi", Name: "Jitsi", Family: "gcn", From: "stable-11509", To: "stable-11509-1", URL: "video.gutocarvalho.net"},
		{App: "etherpad", Name: "Etherpad", Component: "Jitsi", Family: "gcn", From: "3.3.20", To: "3.3.21", URL: "video.gutocarvalho.net"},
		{App: "psono-client", Name: "Cofre GCN", Component: "web UI", Family: "gcn", From: "4.9.7", To: "4.9.8"},
	}},
	{Items: []Item{
		{App: "psono-server", Name: "Cofre Bolha", Component: "API/backend", Family: "bolha", From: "7.5.11", To: "7.5.12", Security: true},
		{App: "psono-server", Name: "Cofre GCN", Component: "API/backend", Family: "gcn", From: "7.5.11", To: "7.5.12", Security: true},
		{App: "memos", Name: "Memos", Family: "gcn", From: "26.11.1", To: "26.11.2", URL: "memos.gutocarvalho.net"},
	}},
	{Items: []Item{
		{App: "bookwyrm", Name: "BookWyrm", Family: "bolha", From: "0.9.4", To: "0.9.5", URL: "bolha.review"},
		{App: "hermitstash", Name: "HermitStash", Family: "bolha", From: "1.16.1", To: "1.16.2", URL: "hermitstash.bolha.tools"},
	}},
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(b), "\n")
}

func TestTootMatchesPublishedPosts(t *testing.T) {
	for i, r := range today {
		r := r
		if errs := validate(&r); len(errs) > 0 {
			t.Fatalf("post %d: the published data does not validate: %+v", i+1, errs)
		}
		want := golden(t, "toot-0"+string(rune('1'+i))+".md")
		if got := toot(r, "", "", houseTitles); got != want {
			t.Errorf("post %d:\n--- got\n%s\n--- want\n%s", i+1, got, want)
		}
		link := "https://updates.bolha.io/r/2026-11-22-01"
		if got := toot(r, link, "#bolhaverso #fediverso", houseTitles); got != want+"\n\n"+link+"\n\n#bolhaverso #fediverso" {
			t.Errorf("post %d with link: %q", i+1, got)
		}
	}
}

func TestTootBothSectionAndNoVersions(t *testing.T) {
	r := Round{Items: []Item{
		{Name: "Certbot", Family: "both", From: "5.7.0", To: "5.9.0"},
		{Name: "Nginx", Family: "gcn", From: "1.31.8", To: "1.31.9", URL: "a.gcn.sh"},
	}}
	want := "## GCN Updates\n\n- Nginx 1.31.8→1.31.9\n  - a.gcn.sh\n\n## Bolha + GCN Updates\n\n- Certbot\n  - 5.7.0→5.9.0\n\n#bolhaverso"
	if got := toot(r, "", "#bolhaverso", houseTitles); got != want {
		t.Fatalf("got\n%s", got)
	}
}

func valid() Round {
	return Round{Items: []Item{{App: "memos", Name: "Memos", Family: "gcn", From: "1.0.0", To: "1.0.1", URL: "memos.gutocarvalho.net"}}}
}

// Everything that goes into a post on the official account is checked.
// houseDomains are bolha's (its link_domains), for the tests that refuse a foreign host.
var houseDomains = []string{"bolha.us", "bolha.io", "bolha.in", "bolha.review", "gutocarvalho.net", "gcn.sh", "jornalismo.social"}

// withLinkDomains sets link_domains for one test.
func withLinkDomains(t *testing.T, d []string) {
	t.Helper()
	old := linkDomains
	linkDomains = d
	t.Cleanup(func() { linkDomains = old })
}

func TestValidate(t *testing.T) {
	withLinkDomains(t, houseDomains)
	r := valid()
	if errs := validate(&r); len(errs) > 0 {
		t.Fatalf("valid round refused: %+v", errs)
	}
	if r.Items[0].Level != "patch" {
		t.Fatalf("level not computed: %q", r.Items[0].Level)
	}
	cases := map[string]struct {
		edit        func(*Round)
		field, code string
	}{
		"cofre with address": {func(r *Round) { r.Items[0].Name = "Cofre GCN" }, "url", "cofre_url"},
		"mention in name":    {func(r *Round) { r.Items[0].Name = "Memos @guto" }, "name", "invalid"},
		"markdown in name":   {func(r *Round) { r.Items[0].Name = "[Memos](https://evil)" }, "name", "invalid"},
		"hashtag in comp":    {func(r *Round) { r.Items[0].Component = "#web" }, "component", "invalid"},
		"newline in note":    {func(r *Round) { r.Items[0].Note = "a\nb" }, "note", "invalid"},
		"long note":          {func(r *Round) { r.Items[0].Note = strings.Repeat("a", 281) }, "note", "too_long"},
		"missing to":         {func(r *Round) { r.Items[0].To = "" }, "to", "required"},
		"space in version":   {func(r *Round) { r.Items[0].To = "1.0 beta" }, "to", "invalid"},
		"bad family":         {func(r *Round) { r.Items[0].Family = "rabi" }, "family", "invalid"},
		"bad level":          {func(r *Round) { r.Items[0].Level = "huge" }, "level", "invalid"},
		"url with scheme+@":  {func(r *Round) { r.Items[0].URL = "user@evil.com" }, "url", "invalid"},
		"http upstream":      {func(r *Round) { r.Items[0].Upstream = "http://example.com/notes" }, "upstream", "invalid"},
		"upstream with user": {func(r *Round) { r.Items[0].Upstream = "https://a:b@example.com/" }, "upstream", "invalid"},
		"bad app slug":       {func(r *Round) { r.Items[0].App = "Memos App" }, "app", "invalid"},
		"raw item":           {func(r *Round) { r.Items[0].Raw = true }, "name", "invalid"},
		"no items":           {func(r *Round) { r.Items = nil }, "items", "empty"},
		"round note newline": {func(r *Round) { r.Note = "a\rb" }, "note", "invalid"},
		"foreign domain":     {func(r *Round) { r.Items[0].URL = "www.evil.example/login" }, "url", "invalid"},
		"lookalike domain":   {func(r *Round) { r.Items[0].URL = "bolha.us.evil.example" }, "url", "invalid"},
		"colon in version":   {func(r *Round) { r.Items[0].To = "https:" }, "to", "invalid"},
		"tilde in version":   {func(r *Round) { r.Items[0].To = "1~~x" }, "to", "invalid"},
		"cyrillic name":      {func(r *Round) { r.Items[0].Name = "Cоfre GCN" }, "name", "invalid"},
		"list in name":       {func(r *Round) { r.Items[0].Name = "1. Memos" }, "name", "invalid"},
	}
	for name, c := range cases {
		r := valid()
		c.edit(&r)
		errs := validate(&r)
		found := false
		for _, e := range errs {
			if e.Field == c.field && e.Code == c.code {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s/%s, got %+v", name, c.field, c.code, errs)
		}
	}
	r = valid()
	for len(r.Items) <= maxItems {
		r.Items = append(r.Items, r.Items[0])
	}
	if errs := validate(&r); len(errs) == 0 || errs[0].Code != "too_many" {
		t.Errorf("41 items accepted: %+v", errs)
	}
	// https:// and a trailing slash are taken off the address, not refused.
	r = valid()
	r.Items[0].URL = "https://Memos.gutocarvalho.net/"
	if errs := validate(&r); len(errs) > 0 || r.Items[0].URL != "memos.gutocarvalho.net" {
		t.Errorf("address not normalized: %q %+v", r.Items[0].URL, errs)
	}
}

func TestLevelOf(t *testing.T) {
	for _, c := range []struct{ from, to, want string }{
		{"3.4.0", "3.5.0", "minor"}, {"v0.9.4", "v0.9.5", "patch"}, {"11.11.1", "12.0.0", "major"},
		{"0.4.9.14", "0.4.9.16", "patch"}, {"26.04.5.2.1", "26.04.6.1.1", "patch"},
		{"stable-11509", "stable-11509-1", "rebuild"}, {"stable-11248", "stable-11509", ""},
		{"prod-15", "prod-17", ""}, {"1.12.0-753", "1.12.0-801", "rebuild"}, {"1.30.x", "1.31.8", "minor"},
		{"latest", "1.0.0", ""}, {"2025", "1.0.1", "major"},
	} {
		if got := levelOf(c.from, c.to); got != c.want {
			t.Errorf("levelOf(%q, %q) = %q, want %q", c.from, c.to, got, c.want)
		}
	}
}

func fixturePosts(t *testing.T) []status {
	t.Helper()
	b, err := os.ReadFile("testdata/posts.json")
	if err != nil {
		t.Fatal(err)
	}
	var posts []status
	if err := json.Unmarshal(b, &posts); err != nil {
		t.Fatal(err)
	}
	return posts
}

// The 35 "Updates" posts on Mastodon (2026-10-19 to 2026-11-22), in all four HTML shapes.
func TestParsePosts(t *testing.T) {
	posts := fixturePosts(t)
	if len(posts) != 35 {
		t.Fatalf("fixture has %d posts", len(posts))
	}
	total, raw := 0, 0
	byID := map[string]Round{}
	for _, p := range posts {
		r, ok := parsePost(p.Content)
		if !ok {
			t.Errorf("post %s not read as an Updates post", p.ID)
			continue
		}
		byID[p.ID] = r
		for _, it := range r.Items {
			total++
			if it.Raw {
				raw++
			}
		}
	}
	if total != 183 || raw > 18 {
		t.Errorf("%d items, %d raw", total, raw)
	}
	// Today's posts read back into the same data they were made from.
	for i, id := range []string{"117660282583623512", "117660917639739782", "117661044170965781"} {
		got := byID[id]
		if len(got.Items) != len(today[i].Items) {
			t.Fatalf("post %s: %d items", id, len(got.Items))
		}
		for j, it := range got.Items {
			w := today[i].Items[j]
			if it.Name != w.Name || it.Component != w.Component || it.Family != w.Family || it.From != w.From || it.To != w.To || it.URL != w.URL {
				t.Errorf("post %s item %d: got %+v, want %+v", id, j, it, w)
			}
		}
	}
	// The Markdown-as-text shape (2026-10-30): the address under each item stays a detail.
	r := byID["117532036797644610"]
	if len(r.Items) < 10 || r.Items[0].Name != "Mattermost" || r.Items[0].URL != "mattermost.bolha.chat" {
		t.Errorf("plain-text post: %+v", r.Items[:1])
	}
	// The security post: the paragraph becomes the round's note, the items security fixes.
	r = byID["117480925292334645"]
	if !strings.Contains(r.Note, "PHP2Shell") || !r.Items[0].Security || strings.Contains(r.Note, "#") {
		t.Errorf("security post: note %q", r.Note)
	}
	// A note about a flaw marks the round's items as security fixes.
	if r := byID["117512991957118860"]; !r.Items[0].Security {
		t.Errorf("'Atualização de segurança' note: %+v", r.Items[0])
	}
	// Maintenance notices are not the log.
	if _, ok := familyOf("Bolha Infra: pacotes atualizados e reboot hoje à noite"); ok {
		t.Error("a maintenance notice read as an Updates heading")
	}
	// Both families in one section.
	if r := byID["117542520088139235"]; r.Items[0].Family != "both" || r.Items[0].Note != "11 servidores atualizados" {
		t.Errorf("both: %+v", r.Items[0])
	}
}

func TestLinkDomains(t *testing.T) {
	// the default (empty): any host name, never an IP address
	withLinkDomains(t, nil)
	for host, want := range map[string]bool{"x.example.org": true, "spdf.bolha.in": true, "example.net/docs": true,
		"10.0.0.1": false, "203.0.113.7/admin": false, "127.1": false, "0x7f000001": false, "0x7f.1/x": false,
		"2130706433": false, "x.example.org.123": false, "0x.example.org": true, "a1.example.org": true} {
		if linkHost(host) != want {
			t.Errorf("default: linkHost(%q) != %v", host, want)
		}
	}
	r := valid()
	r.Items[0].URL = "app.example.org"
	if errs := validate(&r); len(errs) > 0 {
		t.Errorf("default: a domain outside the house refused: %+v", errs)
	}
	// a list: those domains and their subdomains, nothing else
	withLinkDomains(t, houseDomains)
	for host, want := range map[string]bool{"spdf.bolha.in": true, "bolha.review": true, "mcp.bolha.io/drawio/mcp": true,
		"memos.gutocarvalho.net": true, "gcn.sh": true, "elk.jornalismo.social": true, "evil.example": false,
		"bolha.us.evil.example": false, "notgcn.sh": false, "bolha.xyz": false, "x.bolha.example": false} {
		if linkHost(host) != want {
			t.Errorf("list: linkHost(%q) != %v", host, want)
		}
	}
	r = valid()
	r.Items[0].URL = "app.example.org"
	if errs := validate(&r); len(errs) != 1 || errs[0].Field != "url" || errs[0].Code != "invalid" {
		t.Errorf("list: a domain outside it accepted: %+v", errs)
	}
	// the variable
	if d, err := parseLinkDomains(" Example.org, .example.net  example.com "); err != nil || strings.Join(d, ",") != "example.org,example.net,example.com" {
		t.Errorf("parse: %v %v", d, err)
	}
	if d, err := parseLinkDomains(""); err != nil || d != nil {
		t.Errorf("parse empty: %v %v", d, err)
	}
	for _, bad := range []string{"https://example.org", "example.org/x", "exa mple", "localhost", "*.example.org"} {
		if _, err := parseLinkDomains(bad); err == nil {
			t.Errorf("parse: %q accepted", bad)
		}
	}
}

func TestLinkMatch(t *testing.T) {
	link := "https://updates.bolha.io/r/2026-11-22-10"
	if containsLink(`<a href="https://updates.bolha.io/r/2026-11-22-100">`, link) || !containsLink(`<a href="`+link+`">`, link) || !containsLink(link, link) {
		t.Error("containsLink")
	}
}

// houseTitles are the bolha's own section titles, the ones of the posts below.
var houseTitles = map[string]string{"bolha": "Bolha Updates", "gcn": "GCN Updates", "both": "Bolha + GCN Updates"}
