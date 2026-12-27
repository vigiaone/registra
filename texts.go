package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// An installation says whose release log it is with its own words (registra.yaml's texts,
// decision 0013); without them the pages and the feeds speak of "the services" in general.

// ownTexts are the texts an installation may write, in the order the documentation lists them.
var ownTexts = []string{"kicker", "hero_a", "hero_b", "lede", "lede_post", "meta_description",
	"feed_title", "feed_author", "fam_bolha", "fam_gcn", "fam_both", "legend_family", "seg_bolha", "seg_gcn",
	"post_bolha", "post_gcn", "post_both"}

const maxText = 400 // characters in one text

// encodeTexts gives registra.yaml's texts as one setting; an error names the key, never the text.
func encodeTexts(in map[string]map[string]string) (string, error) {
	for _, lang := range slices.Sorted(maps.Keys(in)) {
		if translations[lang] == nil {
			return "", fmt.Errorf("texts: the languages are pt and en")
		}
		for _, k := range slices.Sorted(maps.Keys(in[lang])) {
			v := in[lang][k]
			switch {
			case !slices.Contains(ownTexts, k):
				return "", fmt.Errorf("texts.%s: a key registra does not know; the keys are %s", lang, strings.Join(ownTexts, ", "))
			case strings.TrimSpace(v) == "":
				return "", fmt.Errorf("texts.%s.%s: empty (leave the key out instead)", lang, k)
			case utf8.RuneCountInString(v) > maxText:
				return "", fmt.Errorf("texts.%s.%s: at most %d characters", lang, k, maxText)
			}
		}
	}
	b, err := json.Marshal(in) // sorted keys: the same texts always give the same setting
	return string(b), err
}

// siteTexts are the translations with the installation's own texts over them.
func siteTexts(own string) (map[string]map[string]string, error) {
	var over map[string]map[string]string
	if own != "" {
		if err := json.Unmarshal([]byte(own), &over); err != nil {
			return nil, fmt.Errorf("REGISTRA_TEXTS: not readable")
		}
	}
	out := map[string]map[string]string{}
	for lang, t := range translations {
		out[lang] = maps.Clone(t)
		for k, v := range over[lang] {
			out[lang][k] = strings.TrimSpace(v)
		}
	}
	return out, nil
}
