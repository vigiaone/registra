package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

// The feeds carry the last 30 published rounds, in the app's default language, for people
// who follow the rounds outside Mastodon.

const feedSize = 30

func (s *server) feedRounds(r *http.Request) ([]Round, error) {
	return s.st.published(r.Context(), "", feedSize, 0)
}

func (s *server) roundTitle(rd Round, lang string) string {
	t := translations[lang]
	return fmt.Sprintf("%s %s · %d %s", t["round"], rd.ID, len(rd.Items), t["items"])
}

// roundHTML is the round as a list, for feed readers. Every value is escaped.
func roundHTML(rd Round, lang string) string {
	var b strings.Builder
	if n := pick(rd.Note, rd.NoteEN, lang); n != "" {
		b.WriteString("<p>" + html.EscapeString(n) + "</p>")
	}
	b.WriteString("<ul>")
	for _, it := range rd.Items {
		b.WriteString("<li>" + html.EscapeString(it.label()))
		if v := it.versions(); v != "" {
			b.WriteString(" " + html.EscapeString(v))
		}
		if it.Security {
			b.WriteString(" [" + html.EscapeString(translations[lang]["security"]) + "]")
		}
		if it.URL != "" {
			b.WriteString(` · <a href="https://` + html.EscapeString(it.URL) + `">` + html.EscapeString(it.URL) + `</a>`)
		}
		if n := pick(it.Note, it.NoteEN, lang); n != "" {
			b.WriteString(" · " + html.EscapeString(n))
		}
		b.WriteString("</li>")
	}
	b.WriteString("</ul>")
	return b.String()
}

func pick(pt, en, lang string) string {
	if lang == "en" && en != "" {
		return en
	}
	return pt
}

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Author  atomAuthor  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomEntry struct {
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Link    atomLink    `xml:"link"`
	Content atomContent `xml:"content"`
}

type atomContent struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

func (s *server) handleAtom(w http.ResponseWriter, r *http.Request) {
	rs, err := s.feedRounds(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	lang, base, idBase := s.cfg.lang, s.cfg.baseURL, s.feedIDBase()
	f := atomFeed{Title: s.text(lang)["feed_title"], ID: idBase + "/", Author: atomAuthor{s.text(lang)["feed_author"]},
		Links: []atomLink{{Href: base + "/"}, {Href: base + "/feed.xml", Rel: "self"}}}
	f.Updated = time.Unix(0, 0).UTC().Format(time.RFC3339)
	if len(rs) > 0 {
		f.Updated = rs[0].PublishedAt.UTC().Format(time.RFC3339)
	}
	for _, rd := range rs {
		f.Entries = append(f.Entries, atomEntry{Title: s.roundTitle(rd, lang), ID: idBase + "/r/" + rd.ID,
			Updated: rd.PublishedAt.UTC().Format(time.RFC3339), Link: atomLink{Href: base + "/r/" + rd.ID},
			Content: atomContent{Type: "html", Body: roundHTML(rd, lang)}})
	}
	out, err := xml.MarshalIndent(f, "", "  ")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Write([]byte(xml.Header))
	w.Write(out) // #nosec G104 -- the client went away; nothing to do
}

func (s *server) handleJSONFeed(w http.ResponseWriter, r *http.Request) {
	rs, err := s.feedRounds(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	lang, base := s.cfg.lang, s.cfg.baseURL
	type jsonItem struct {
		ID            string `json:"id"`
		URL           string `json:"url"`
		Title         string `json:"title"`
		ContentHTML   string `json:"content_html"`
		DatePublished string `json:"date_published"`
		ExternalURL   string `json:"external_url,omitempty"`
		Items         []Item `json:"_updates"` // the structured items, for scripts
	}
	out := map[string]any{
		"version": "https://jsonfeed.org/version/1.1", "title": s.text(lang)["feed_title"],
		"home_page_url": base + "/", "feed_url": base + "/feed.json", "language": lang,
	}
	items := []jsonItem{}
	for _, rd := range rs {
		items = append(items, jsonItem{ID: s.feedIDBase() + "/r/" + rd.ID, URL: base + "/r/" + rd.ID, Title: s.roundTitle(rd, lang),
			ContentHTML: roundHTML(rd, lang), DatePublished: rd.PublishedAt.UTC().Format(time.RFC3339),
			ExternalURL: rd.MastodonURL, Items: rd.Items})
	}
	out["items"] = items
	w.Header().Set("Content-Type", "application/feed+json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

// feedIDBase is where the feed entry ids start. An id must never change, or feed readers show
// every round again: after a domain change REGISTRA_FEED_ID_BASE keeps the first domain.
func (s *server) feedIDBase() string {
	if s.cfg.feedIDBase != "" {
		return s.cfg.feedIDBase
	}
	return s.cfg.baseURL
}
