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
// One section per family (Bolha, GCN, then Bolha + GCN). An item with an address shows the
// versions on its line and the address below; one without (the vaults never have one) shows
// the versions below. A link to the round on the site follows, and the hashtags of
// REGISTRA_POST_TAGS (#bolhaverso on bolha.us), if any, close the post.

var sections = []struct{ family, title string }{
	{"bolha", "Bolha Updates"},
	{"gcn", "GCN Updates"},
	{"both", "Bolha + GCN Updates"},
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
func toot(r Round, link, tags string) string {
	var b strings.Builder
	for _, s := range sections {
		first := true
		for _, it := range r.Items {
			if it.Family != s.family {
				continue
			}
			if first {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString("## " + s.title + "\n\n")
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
