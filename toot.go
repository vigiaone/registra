package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// The post is Markdown (bolha.us renders it when sent as text/markdown), in the format the
// @atualizacoes account has used since 2026-10:
//
//	## Bolha Updates
//
//	- Stirling PDF 3.4.0→3.5.0
//	  - spdf.bolha.in
//	- Cofre Bolha (web UI)
//	  - 4.9.7→4.9.8
//
// One section per family (bolha, gcn, then both), under the installation's own titles (post_bolha,
// post_gcn and post_both in registra.yaml's texts; those above are the bolha's). An item with an address shows the
// versions on its line and the address below; one without (the vaults never have one) shows
// the versions below. A link to the round on the site follows, and the hashtags of
// REGISTRA_POST_TAGS (#bolhaverso on bolha.us), if any, close the post.

var sectionOrder = []string{"bolha", "gcn", "both"}

// sectionTitles are the post's titles by family, in the language of the installation.
func sectionTitles(t map[string]string) map[string]string {
	out := map[string]string{}
	for _, f := range sectionOrder {
		out[f] = t["post_"+f]
	}
	return out
}

func (it Item) label() string {
	if it.Component != "" {
		return it.Name + " (" + it.Component + ")"
	}
	return it.Name
}

func (it Item) versions() string {
	if it.From == "" && it.To == "" {
		return ""
	}
	return it.From + "→" + it.To
}

// toot is the text of the post for a round. link is the round's page ("" = no link); tags
// are the hashtags that close it ("" = none).
func toot(r Round, link, tags string, titles map[string]string) string {
	var b strings.Builder
	for _, family := range sectionOrder {
		first := true
		for _, it := range r.Items {
			if it.Family != family {
				continue
			}
			if first {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString("## " + titles[family] + "\n\n")
				first = false
			}
			v := it.versions()
			switch {
			case it.URL != "" && v != "":
				b.WriteString("- " + it.label() + " " + v + "\n  - " + it.URL + "\n")
			case it.URL != "":
				b.WriteString("- " + it.label() + "\n  - " + it.URL + "\n")
			case v != "":
				b.WriteString("- " + it.label() + "\n  - " + v + "\n")
			default:
				b.WriteString("- " + it.label() + "\n")
			}
		}
	}
	out := strings.TrimRight(b.String(), "\n")
	if link != "" {
		out += "\n\n" + link
	}
	if tags != "" {
		out += "\n\n" + tags
	}
	return out
}

// plainToot is the same post for an account whose instance does not render Markdown
// (posting.markdown: false): no marks, and one line per item, because Mastodon collapses the
// spaces that would indent a second one.
//
//	Bolha Updates
//
//	• Stirling PDF 3.4.0→3.5.0 · spdf.bolha.in
//	• Cofre Bolha (web UI) 4.9.7→4.9.8
func plainToot(r Round, link, tags string, titles map[string]string) string {
	var parts []string
	for _, family := range sectionOrder {
		var lines []string
		for _, it := range r.Items {
			if it.Family != family {
				continue
			}
			line := "• " + it.label()
			if v := it.versions(); v != "" {
				line += " " + v
			}
			if it.URL != "" {
				line += " · " + it.URL
			}
			lines = append(lines, line)
		}
		if len(lines) > 0 {
			parts = append(parts, titles[family]+"\n\n"+strings.Join(lines, "\n"))
		}
	}
	for _, end := range []string{link, tags} {
		if end != "" {
			parts = append(parts, end)
		}
	}
	return strings.Join(parts, "\n\n")
}

// text is the post for a round under the settings in force.
func (p postSettings) text(r Round, link string) string {
	if p.plain {
		return plainToot(r, link, p.tags, p.titles)
	}
	return toot(r, link, p.tags, p.titles)
}

// contentType is the format sent with the post. Plain text is said out loud: left out, an
// instance that renders Markdown falls back to the account's own default, which may be Markdown.
func (p postSettings) contentType() string {
	if p.plain {
		return "text/plain"
	}
	return "text/markdown"
}

// roundHash binds a publish form to what the page showed: the post's text and everything
// else the site will show (notes, levels, security marks). If the round changed after the
// page was opened, the hash no longer matches and nothing is published. The visibility is in
// it too: registra.yaml can change it while the page is open.
func roundHash(r Round, text, visibility string) string {
	data, _ := json.Marshal(struct {
		Text, Note, NoteEN string
		Items              []Item
		Visibility         string
	}{text, r.Note, r.NoteEN, r.Items, visibility})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
