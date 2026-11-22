package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

// The importer reads the "Updates" posts already on Mastodon (the @updates account from
// 2026-10-19, then @atualizacoes) and stores each as a published round, keyed by the post's
// id so running it again adds only what is new. Posts in other formats are left out.
// The HTML came in four shapes over time: Markdown headings and lists with the address on a
// <br> line or in a nested list, and plain paragraphs with the Markdown left as text.

// htmlLines turns a post's HTML into Markdown-like lines: "## heading", "- item",
// "  - detail" and plain text.
func htmlLines(content string) []string {
	doc, err := html.Parse(strings.NewReader(content))
	if err != nil {
		return nil
	}
	var lines []string
	var cur strings.Builder
	prefix := ""
	flush := func() {
		t := strings.TrimRight(strings.TrimLeft(cur.String(), "\r\n"), " \t\r\n")
		cur.Reset()
		if strings.TrimSpace(t) == "" {
			return
		}
		// Markdown sent as plain text keeps its indentation: "  - detail" stays a detail.
		if prefix == "" && reIndented.MatchString(t) {
			lines = append(lines, "  - "+strings.TrimSpace(reIndented.ReplaceAllString(t, "")))
			return
		}
		lines = append(lines, prefix+strings.TrimSpace(t))
	}
	var walk func(n *html.Node, depth int)
	walk = func(n *html.Node, depth int) {
		if n.Type == html.TextNode {
			cur.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode && n.Type != html.DocumentNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, depth)
			}
			return
		}
		switch n.Data {
		case "p":
			flush()
			prefix = ""
			if strings.Contains(attr(n, "class"), "md-heading") {
				prefix = "## "
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, depth)
			}
			flush()
			prefix = ""
			return
		case "br":
			flush()
			// Inside a list item the line after <br> is the item's detail; in a paragraph
			// the text keeps its own "- " and "  - " (Markdown sent as plain text).
			if depth > 0 {
				prefix = "  - "
			}
			return
		case "ul", "ol":
			flush()
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, depth+1)
			}
			return
		case "li":
			flush()
			prefix = "- "
			if depth > 1 {
				prefix = "  - "
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, depth)
			}
			flush()
			prefix = ""
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth)
		}
	}
	walk(doc, 0)
	flush()
	return lines
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

var (
	reIndented = regexp.MustCompile(`^[ \t\x{a0}]{2,}[-*]\s+`)
	reHeading  = regexp.MustCompile(`^#{1,3}\s+(.+)$`)
	reItem     = regexp.MustCompile(`^(.+?)\s+([^\s→]+)\s*→\s*([^\s→()]+)(?:\s+\((.+)\))?$`)
	reBare     = regexp.MustCompile(`^([^\s→]+)\s*→\s*([^\s→]+)$`)
	reComp     = regexp.MustCompile(`^(.+?)\s+\(([^()]+)\)$`)
	reTags     = regexp.MustCompile(`^(#[\p{L}\p{N}_]+\s*)+$`)
	reSlugBad  = regexp.MustCompile(`[^a-z0-9]+`)
	// A round whose note talks about a flaw is a round of security fixes.
	reSecNote = regexp.MustCompile(`(?i)segurança|security|\bCVE-\d|\bGHSA-`)
)

// appAliases: names whose history should live under the image's name.
var appAliases = map[string]string{
	"cofre bolha|api/backend": "psono-server", "cofre gcn|api/backend": "psono-server",
	"cofre bolha|web ui": "psono-client", "cofre gcn|web ui": "psono-client",
	"cofre bolha|": "psono", "cofre gcn|": "psono",
}

func slugFor(name, component string) string {
	if a, ok := appAliases[strings.ToLower(name)+"|"+strings.ToLower(component)]; ok {
		return a
	}
	s := strings.Trim(reSlugBad.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if s == "" {
		s = "app"
	}
	return s
}

func familyOf(heading string) (string, bool) {
	h := strings.ToLower(heading)
	// "Updates", "Security Update", "Atualizações": the log. Not maintenance notices
	// ("pacotes atualizados e reboot"), which belong to @avisos.
	if !strings.Contains(h, "update") && !strings.Contains(h, "atualizaç") {
		return "", false
	}
	b, g := strings.Contains(h, "bolha"), strings.Contains(h, "gcn")
	switch {
	case b && g:
		return "both", true
	case g:
		return "gcn", true
	case b:
		return "bolha", true
	}
	return "", false
}

// parsePost reads one post. ok is false when it is not an "Updates" post.
func parsePost(content string) (r Round, ok bool) {
	family, security := "", false
	var note []string
	var cur *Item
	done := func() {
		if cur == nil {
			return
		}
		if m := reComp.FindStringSubmatch(cur.Name); m != nil && cur.Component == "" {
			cur.Name, cur.Component = m[1], m[2]
		}
		cur.App = slugFor(cur.Name, cur.Component)
		cur.Raw = cur.From == "" || cur.To == "" || strings.Contains(cur.Name, "→")
		cur.normalize()
		r.Items = append(r.Items, *cur)
		cur = nil
	}
	for _, line := range htmlLines(content) {
		switch {
		case reHeading.MatchString(line):
			done()
			h := reHeading.FindStringSubmatch(line)[1]
			if strings.Contains(strings.ToLower(h), "security") || strings.Contains(strings.ToLower(h), "segurança") {
				security = true
			}
			if f, isUpd := familyOf(h); isUpd {
				family, ok = f, true
			}
		case strings.HasPrefix(line, "  - "):
			if cur == nil {
				continue
			}
			t := strings.TrimSpace(strings.TrimPrefix(line, "  - "))
			host := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(t), "https://"), "/")
			switch {
			case cur.From == "" && reBare.MatchString(t):
				m := reBare.FindStringSubmatch(t)
				cur.From, cur.To = m[1], m[2]
			case cur.URL == "" && reHost.MatchString(host):
				cur.URL = host
			default:
				cur.Note = strings.TrimSpace(cur.Note + " " + t)
			}
		case strings.HasPrefix(line, "- "):
			done()
			if family == "" {
				continue
			}
			t := strings.TrimSpace(strings.TrimPrefix(line, "- "))
			cur = &Item{Family: family, Security: security, Name: t}
			if m := reItem.FindStringSubmatch(t); m != nil {
				cur.Name, cur.From, cur.To, cur.Note = m[1], m[2], m[3], m[4]
			}
		default:
			done()
			if reTags.MatchString(line) {
				continue
			}
			note = append(note, line)
		}
	}
	done()
	r.Note = strings.Join(note, " ")
	if reSecNote.MatchString(r.Note) {
		security = true
	}
	if security {
		for i := range r.Items {
			r.Items[i].Security = true
		}
	}
	return r, ok && len(r.Items) > 0
}

// importMastodon reads the accounts' timelines and stores the "Updates" posts not yet in.
// With dryRun it only reports. It never posts anything.
func importMastodon(ctx context.Context, st *store, m *mastodon, accounts []string, dryRun bool, out io.Writer) error {
	var all []status
	for _, a := range accounts {
		sts, err := m.timeline(ctx, a)
		if err != nil {
			return err
		}
		all = append(all, sts...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.Before(all[j].CreatedAt) })
	var added, skipped, raw int
	for _, s := range all {
		r, ok := parsePost(s.Content)
		if !ok {
			continue
		}
		have, err := st.hasMastodon(ctx, s.ID)
		if err != nil {
			return err
		}
		if have {
			skipped++
			continue
		}
		r.Status, r.Imported = statusPublished, true
		r.CreatedAt, r.PublishedAt = s.CreatedAt.In(saoPaulo), s.CreatedAt.In(saoPaulo)
		r.CreatedBy, r.PublishedBy = "import", "import"
		r.MastodonID, r.MastodonURL = s.ID, s.URL
		n := 0
		for _, it := range r.Items {
			if it.Raw {
				n++
				fmt.Fprintf(out, "  raw  %s %s: %q\n", s.CreatedAt.In(saoPaulo).Format("2006-01-02"), s.ID, it.Name)
			}
		}
		raw += n
		fmt.Fprintf(out, "%s %s %s: %d items (%d raw)\n", map[bool]string{true: "would add", false: "add"}[dryRun],
			s.CreatedAt.In(saoPaulo).Format("2006-01-02 15:04"), s.ID, len(r.Items), n)
		if !dryRun {
			if err := st.create(ctx, &r); err != nil {
				return err
			}
		}
		added++
	}
	fmt.Fprintf(out, "%d posts %s, %d already in, %d raw items\n", added, map[bool]string{true: "to add", false: "added"}[dryRun], skipped, raw)
	return nil
}
