package main

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
)

// The search (pages /search and GET /api/v1/search): published items, never a draft, newest
// first. Every word must appear somewhere in the item or its round (app, name, part, versions,
// notes); the other fields narrow it down. Written once for both databases (decision 0006):
// LIKE with an escaped pattern on LOWER(...), arguments only.

type searchQuery struct {
	Q        string    // words, all of them must match
	App      string    // the app slug, exact
	Family   string    // bolha | gcn (items of both count for either)
	Security bool      // only security fixes
	From, To time.Time // published on or after From, before the end of To's day (zero: open)
}

const (
	maxSearchQuery = 100
	maxSearchWords = 6
)

var errSearch = errors.New("search: q up to 100 characters and 6 words; app a slug; family bolha or gcn; dates YYYY-MM-DD, from not after to")

// parseSearch reads the query from a form or the API's parameters (the same names).
func parseSearch(get func(string) string) (searchQuery, error) {
	q := searchQuery{Q: strings.Join(strings.Fields(get("q")), " "), App: strings.TrimSpace(get("app")),
		Family: get("family")}
	if utf8.RuneCountInString(q.Q) > maxSearchQuery || len(strings.Fields(q.Q)) > maxSearchWords {
		return q, errSearch
	}
	if q.App != "" && !reApp.MatchString(q.App) {
		return q, errSearch
	}
	if q.Family != "" && q.Family != "bolha" && q.Family != "gcn" {
		return q, errSearch
	}
	switch get("security") {
	case "", "false", "0":
	case "true", "1", "on":
		q.Security = true
	default:
		return q, errSearch
	}
	for _, d := range []struct {
		name string
		to   *time.Time
	}{{"from", &q.From}, {"to", &q.To}} {
		if v := get(d.name); v != "" {
			t, err := time.ParseInLocation("2006-01-02", v, saoPaulo)
			if err != nil || t.Year() < 2000 || t.Year() > 2100 {
				return q, errSearch
			}
			*d.to = t
		}
	}
	if !q.From.IsZero() && !q.To.IsZero() && q.To.Before(q.From) {
		return q, errSearch
	}
	return q, nil
}

// empty: nothing asked yet (the page shows only the form).
func (q searchQuery) empty() bool {
	return q.Q == "" && q.App == "" && q.Family == "" && !q.Security && q.From.IsZero() && q.To.IsZero()
}

// likeWord is a word as a LIKE pattern matching it anywhere, its wildcards escaped.
func likeWord(w string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.ToLower(w)) + "%"
}

// searchText is everything a word may match, lower-cased (SQLite's LOWER changes ASCII only, so
// an accented capital matches its own case there).
const searchText = `LOWER(i.app || ' ' || i.name || ' ' || i.component || ' ' || i.from_v || ' ' || i.to_v || ' ' ||
	i.note || ' ' || i.note_en || ' ' || r.note || ' ' || r.note_en || ' ' || r.id)`

func (s *store) searchWhere(q searchQuery) (string, []any) {
	where := ` FROM items i JOIN rounds r ON r.id = i.round_id WHERE r.status = 'published' AND NOT i.raw`
	var args []any
	for _, w := range strings.Fields(q.Q) {
		where += ` AND ` + searchText + ` LIKE ? ESCAPE '\'`
		args = append(args, likeWord(w))
	}
	if q.App != "" {
		where += ` AND i.app = ?`
		args = append(args, q.App)
	}
	if q.Family != "" {
		where += ` AND (i.family = ? OR i.family = 'both')`
		args = append(args, q.Family)
	}
	if q.Security {
		where += ` AND i.security`
	}
	if !q.From.IsZero() {
		where += ` AND r.published_at >= ?`
		args = append(args, s.at(q.From))
	}
	if !q.To.IsZero() {
		where += ` AND r.published_at < ?`
		args = append(args, s.at(q.To.AddDate(0, 0, 1)))
	}
	return where, args
}

// search returns one page of matching items (newest first) and how many match in all.
func (s *store) search(ctx context.Context, q searchQuery, limit, offset int) ([]appVersion, int, error) {
	where, args := s.searchWhere(q)
	var total int
	// #nosec G202 -- where is built from constant fragments; every value goes as an argument
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	// #nosec G202 -- as above
	rows, err := s.db.QueryContext(ctx, `SELECT `+roundCols+`, i.app, i.name, i.component, i.family, i.from_v, i.to_v,
		i.level, i.security, i.note, i.note_en, i.url, i.upstream, i.raw`+where+`
		ORDER BY r.published_at DESC, r.id DESC, i.pos LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []appVersion
	for rows.Next() {
		v, err := scanAppVersion(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, rows.Err()
}

const searchPerPage = 30

type searchData struct {
	Query   searchQuery
	From    string // the form's values as typed back
	To      string
	Asked   bool
	Bad     bool
	Results []appVersion
	Total   int
	Page    int
	Prev    int
	Next    int
	PrevURL template.URL // the pager links, built here: the template would escape the query again
	NextURL template.URL
}

// handleSearch: the form, and the results when something was asked. Public and cacheable like
// the other pages (the answer depends only on the URL).
func (s *server) handleSearch(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	d := searchData{From: v.Get("from"), To: v.Get("to"), Page: 1}
	q, err := parseSearch(v.Get)
	d.Query = q
	status := http.StatusOK
	switch {
	case err != nil:
		d.Bad, status = true, http.StatusBadRequest
	case !q.empty():
		d.Asked = true
		if n, _ := strconv.Atoi(v.Get("page")); n > 1 && n <= 1000 {
			d.Page = n
		}
		rs, total, err := s.runSearch(r.Context(), q, searchPerPage, (d.Page-1)*searchPerPage)
		if searchUnavailable(err) {
			w.Header().Set("Retry-After", "5")
			s.renderError(w, r, http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d.Results, d.Total = rs, total
		if d.Page > 1 {
			d.Prev = d.Page - 1
		}
		if d.Page*searchPerPage < total {
			d.Next = d.Page + 1
		}
		keep := url.Values{}
		for _, k := range []string{"q", "app", "family", "security", "from", "to"} {
			if x := v.Get(k); x != "" {
				keep.Set(k, x)
			}
		}
		page := func(n int) template.URL {
			k := url.Values{}
			for key, vals := range keep {
				k[key] = vals
			}
			k.Set("page", strconv.Itoa(n))
			return template.URL("/search?" + k.Encode()) // #nosec G203 -- every value went through url.Values.Encode
		}
		if d.Prev > 0 {
			d.PrevURL = page(d.Prev)
		}
		if d.Next > 0 {
			d.NextURL = page(d.Next)
		}
	}
	p := s.newPage(w, r)
	p.Data = d
	s.render(w, status, "search.html", p)
}

type apiSearchHit struct {
	Round       string  `json:"round"`
	URL         string  `json:"url"`
	PublishedAt *string `json:"published_at"`
	Item
}

// A search scans every item's text (LIKE '%word%'), and anyone may ask: at most searchSlots run at
// once, each within searchBudget; past that the answer is 503 with Retry-After, never a queue.
const (
	searchSlots  = 2
	searchBudget = 3 * time.Second
)

var errSearchBusy = errors.New("search: too many searches running")

// runSearch runs one search within the slots and the budget.
func (s *server) runSearch(ctx context.Context, q searchQuery, limit, offset int) ([]appVersion, int, error) {
	select {
	case s.searches <- struct{}{}:
		defer func() { <-s.searches }()
	default:
		return nil, 0, errSearchBusy
	}
	ctx, cancel := context.WithTimeout(ctx, searchBudget)
	defer cancel()
	return s.st.search(ctx, q, limit, offset)
}

func searchUnavailable(err error) bool {
	return errors.Is(err, errSearchBusy) || errors.Is(err, context.DeadlineExceeded)
}

// GET /api/v1/search?q=&app=&family=&security=&from=&to=&limit=&offset=
func (s *server) apiSearch(w http.ResponseWriter, r *http.Request) {
	q, err := parseSearch(r.URL.Query().Get)
	page, perr := api.ParsePage(r)
	if err != nil || perr != nil {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, errSearch.Error()+"; limit 1-200; offset 0-1000000")
		return
	}
	rs, total, err := s.runSearch(r.Context(), q, page.Limit, page.Offset)
	if searchUnavailable(err) {
		w.Header().Set("Retry-After", "5")
		api.Error(w, http.StatusServiceUnavailable, "busy", "too many searches at once; try again in a few seconds")
		return
	}
	if err != nil {
		s.apiFail(w, "search", err)
		return
	}
	out := []apiSearchHit{}
	for _, v := range rs {
		out = append(out, apiSearchHit{Round: v.Round.ID, URL: s.link(v.Round.ID), PublishedAt: api.Time(v.Round.PublishedAt), Item: v.Item})
	}
	api.JSON(w, http.StatusOK, struct {
		Version string `json:"version"`
		api.List
		Results []apiSearchHit `json:"results"`
	}{version, api.List{Total: total, Limit: page.Limit, Offset: page.Offset}, out})
}
