package main

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A round is one batch of upgrades: what goes in one post. It starts as a draft (sent by an
// agent through the API, or made on the web), and a person publishes it, to the site only or
// to the site and Mastodon. Drafts and discarded rounds never show on public pages.
type Round struct {
	ID          string // YYYY-MM-DD-NN, the day in America/Sao_Paulo
	Status      string // draft, publishing, published, discarded
	Note        string // optional paragraph shown on the site (not in the post)
	NoteEN      string
	Items       []Item
	CreatedAt   time.Time
	CreatedBy   string
	PublishedAt time.Time
	PublishedBy string
	MastodonID  string
	MastodonURL string
	LastError   string // why the last post attempt failed; never shown to the public
	Imported    bool   // came from the Mastodon history
	// Retracted: a published round taken back by an editor (decision 0004). It leaves every
	// public page and its post is deleted; the row stays for the record.
	RetractedAt     time.Time
	RetractedBy     string
	RetractedReason string
}

const (
	statusDraft      = "draft"
	statusPublishing = "publishing"
	statusPublished  = "published"
	statusDiscarded  = "discarded"
	statusRetracted  = "retracted"
)

// An item is one service that changed version.
type Item struct {
	App       string `json:"app"`                 // slug that groups the history: psono-server
	Name      string `json:"name"`                // what people know it as: Cofre Bolha
	Component string `json:"component,omitempty"` // part of a multi-part app: API/backend
	Family    string `json:"family"`              // bolha, gcn or both
	From      string `json:"from"`
	To        string `json:"to"`
	Level     string `json:"level,omitempty"` // patch, minor, major, rebuild; computed when empty
	Security  bool   `json:"security,omitempty"`
	Note      string `json:"note,omitempty"`
	NoteEN    string `json:"note_en,omitempty"`
	URL       string `json:"url,omitempty"`      // the service's address, without https://
	Upstream  string `json:"upstream,omitempty"` // the upstream release notes, https
	// Raw: an imported line that did not parse into name and versions. Only the importer
	// makes these; the API and the forms refuse them.
	Raw bool `json:"-"`
}

var (
	families = map[string]bool{"bolha": true, "gcn": true, "both": true}
	levels   = map[string]bool{"": true, "patch": true, "minor": true, "major": true, "rebuild": true}

	reApp     = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,47}$`)
	reVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,39}$`)
	// A host, maybe with a path: what the posts show under an item (spdf.bolha.in).
	reHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(/[A-Za-z0-9._~/-]*)?$`)
	// Names and components go into a post on an official account: letters, digits and a
	// few marks, never anything Markdown or Mastodon reads (@ # * _ [ ] ( ) < > ` | ~ \).
	// Latin letters only, so a lookalike ("Cоfre" with a Cyrillic о) cannot slip past a rule.
	reName = regexp.MustCompile(`^[\p{Latin}\p{N}][\p{Latin}\p{N} .+/&',-]*$`)
	// "1. x" or "2) x" would start a numbered list inside the post's item.
	reListStart = regexp.MustCompile(`^\d+[.)]\s`)
)

const (
	maxItems    = 40
	maxName     = 60
	maxNote     = 280
	maxRoundNot = 500
	maxURL      = 100
	maxUpstream = 300
)

// FieldError says which field of which item is wrong (Item -1: the round itself).
type FieldError struct {
	Item  int    `json:"item"`
	Field string `json:"field"`
	Code  string `json:"code"` // required, too_long, invalid, cofre_url, too_many, empty
}

// singleLine is text with no line breaks or control characters.
func singleLine(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return utf8.ValidString(s)
}

// normalize trims every field and fills the level when the versions tell it.
func (it *Item) normalize() {
	for _, p := range []*string{&it.App, &it.Name, &it.Component, &it.Family, &it.From, &it.To,
		&it.Level, &it.Note, &it.NoteEN, &it.URL, &it.Upstream} {
		*p = strings.TrimSpace(*p)
	}
	it.Family = strings.ToLower(it.Family)
	it.Level = strings.ToLower(it.Level)
	it.URL = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(it.URL), "https://"), "/")
	if it.Level == "" {
		it.Level = levelOf(it.From, it.To)
	}
}

// validate checks a round that a person or an agent sent. Everything a post carries is
// checked here, because the post goes out on an official account.
func validate(r *Round) []FieldError {
	var errs []FieldError
	add := func(i int, f, c string) { errs = append(errs, FieldError{i, f, c}) }
	r.Note, r.NoteEN = strings.TrimSpace(r.Note), strings.TrimSpace(r.NoteEN)
	for _, n := range []struct{ f, v string }{{"note", r.Note}, {"note_en", r.NoteEN}} {
		if utf8.RuneCountInString(n.v) > maxRoundNot {
			add(-1, n.f, "too_long")
		} else if !singleLine(n.v) {
			add(-1, n.f, "invalid")
		}
	}
	switch {
	case len(r.Items) == 0:
		add(-1, "items", "empty")
	case len(r.Items) > maxItems:
		add(-1, "items", "too_many")
	}
	for i := range r.Items {
		it := &r.Items[i]
		it.normalize()
		if it.Raw {
			add(i, "name", "invalid")
			continue
		}
		if it.App == "" {
			add(i, "app", "required")
		} else if !reApp.MatchString(it.App) {
			add(i, "app", "invalid")
		}
		checkName := func(f, v string, required bool) {
			switch {
			case v == "" && required:
				add(i, f, "required")
			case v == "":
			case utf8.RuneCountInString(v) > maxName:
				add(i, f, "too_long")
			case !reName.MatchString(v) || reListStart.MatchString(v):
				add(i, f, "invalid")
			}
		}
		checkName("name", it.Name, true)
		checkName("component", it.Component, false)
		if !families[it.Family] {
			add(i, "family", "invalid")
		}
		for _, v := range []struct{ f, v string }{{"from", it.From}, {"to", it.To}} {
			if v.v == "" {
				add(i, v.f, "required")
			} else if !reVersion.MatchString(v.v) {
				add(i, v.f, "invalid")
			}
		}
		if !levels[it.Level] {
			add(i, "level", "invalid")
		}
		for _, n := range []struct{ f, v string }{{"note", it.Note}, {"note_en", it.NoteEN}} {
			if utf8.RuneCountInString(n.v) > maxNote {
				add(i, n.f, "too_long")
			} else if !singleLine(n.v) {
				add(i, n.f, "invalid")
			}
		}
		if it.URL != "" {
			if len(it.URL) > maxURL || !reHost.MatchString(it.URL) || !linkHost(it.URL) {
				add(i, "url", "invalid")
			} else if isCofre(it.Name) {
				add(i, "url", "cofre_url") // the vaults never get a link or a domain in a post
			}
		}
		if it.Upstream != "" && !httpsURL(it.Upstream) {
			add(i, "upstream", "invalid")
		}
	}
	return errs
}

// linkDomains: the only addresses a post may show (REGISTRA_LINK_DOMAINS, set once at start,
// before serving). A domain also allows its subdomains. A post on the official account never
// points somewhere else, even if an agent proposes it. Empty: any public host name (never an
// IP address).
var linkDomains []string

// numericHost: a host a browser reads as an IPv4 address although netip refuses it (127.1,
// 0x7f000001, 2130706433): the WHATWG URL rule, a last label that is a number.
func numericHost(host string) bool {
	last := strings.ToLower(host[strings.LastIndex(host, ".")+1:])
	if last == "" {
		return false
	}
	if strings.HasPrefix(last, "0x") {
		last = last[2:]
		return strings.Trim(last, "0123456789abcdef") == ""
	}
	return strings.Trim(last, "0123456789") == ""
}

func linkHost(hostPath string) bool {
	host := strings.SplitN(hostPath, "/", 2)[0]
	if _, err := netip.ParseAddr(host); err == nil || numericHost(host) {
		return false
	}
	if len(linkDomains) == 0 {
		return true
	}
	for _, d := range linkDomains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// parseLinkDomains reads REGISTRA_LINK_DOMAINS: domains separated by commas or spaces, such as
// "example.org, example.net". Empty: any host.
func parseLinkDomains(v string) ([]string, error) {
	var out []string
	for _, d := range strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return r == ',' || r == ' ' }) {
		d = strings.TrimPrefix(strings.TrimSpace(d), ".")
		if !reHost.MatchString(d) || strings.Contains(d, "/") {
			return nil, fmt.Errorf("REGISTRA_LINK_DOMAINS must be domains like example.org, separated by commas, got %q", d)
		}
		out = append(out, d)
	}
	return out, nil
}

func isCofre(name string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "cofre")
}

func httpsURL(s string) bool {
	if len(s) > maxUpstream || strings.ContainsAny(s, " \t\r\n\"'<>") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// levelOf compares two versions part by part (a leading v ignored): a different first
// number is a major, then minor, then patch. The same numbers with a different suffix
// (stable-11509 → stable-11509-1) is a rebuild. Anything else: unknown ("").
func levelOf(from, to string) string {
	a, sa, pa, okA := numbers(from)
	b, sb, pb, okB := numbers(to)
	if !okA || !okB || len(a) == 0 || len(b) == 0 {
		return ""
	}
	n := max(len(a), len(b))
	for i := 0; i < n; i++ {
		if at(a, i) != at(b, i) {
			if pa || pb {
				return "" // build counters (prod-15 → prod-17): no semantic size
			}
			return [3]string{"major", "minor", "patch"}[min(i, 2)]
		}
	}
	if len(a) != len(b) || sa != sb || strings.TrimPrefix(from, "v") != strings.TrimPrefix(to, "v") {
		return "rebuild"
	}
	return ""
}

func at(v []int, i int) int {
	if i < len(v) {
		return v[i]
	}
	return 0
}

// numbers reads the dotted numbers at the start of a version ("1.12.0-753" → [1 12 0], "-753";
// "stable-11509-1" → [11509], "-1", prefixed). prefixed: the version starts with a word.
func numbers(v string) ([]int, string, bool, bool) {
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	prefixed := false
	if i := strings.IndexFunc(v, unicode.IsDigit); i > 0 && strings.HasSuffix(v[:i], "-") {
		v, prefixed = v[i:], true // stable-11509 → 11509
	}
	var out []int
	for v != "" {
		j := strings.IndexFunc(v, func(r rune) bool { return !unicode.IsDigit(r) })
		if j == 0 {
			break
		}
		if j < 0 {
			j = len(v)
		}
		n, err := strconv.Atoi(v[:j])
		if err != nil {
			return nil, "", false, false
		}
		out = append(out, n)
		v = v[j:]
		if !strings.HasPrefix(v, ".") || len(v) < 2 || !unicode.IsDigit(rune(v[1])) {
			break
		}
		v = v[1:]
	}
	return out, v, prefixed, true
}

// saoPaulo is the clock the rounds are dated by.
var saoPaulo = func() *time.Location {
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		panic(err) // time/tzdata is embedded: this cannot fail
	}
	return l
}()
