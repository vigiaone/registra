package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// TestSearch: every word must match, the filters narrow, drafts never show, LIKE wildcards are
// plain characters, and the page and the API give the same answer (on both databases).
func TestSearch(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	day := f.s.now()
	for i, r := range today {
		d := f.draft(r)
		// one round per day, the oldest first: dates to filter on
		if err := f.s.st.publishSiteOnly(ctx, d.ID, "x", day.AddDate(0, 0, i-2)); err != nil {
			t.Fatal(err)
		}
	}
	f.draft(Round{Note: "rascunho secreto", Items: []Item{{App: "memos", Name: "Memos", Family: "gcn", From: "26.11.2", To: "26.11.3"}}})
	odd := f.draft(Round{Note: "100% feito, modo_seguro", Items: []Item{{App: "odd", Name: "Odd", Family: "bolha", From: "1.0", To: "1.1"}}})
	if err := f.s.st.publishSiteOnly(ctx, odd.ID, "x", day); err != nil {
		t.Fatal(err)
	}

	type hit struct {
		Round string `json:"round"`
		App   string `json:"app"`
	}
	api := func(qs string) (int, []hit) {
		t.Helper()
		w := f.get("/api/v1/search?" + qs)
		var out struct {
			Total   int   `json:"total"`
			Results []hit `json:"results"`
		}
		if w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out.Total < len(out.Results) {
				t.Errorf("%s: total %d < %d results", qs, out.Total, len(out.Results))
			}
			return out.Total, out.Results
		}
		return -w.Code, nil
	}
	for _, c := range []struct {
		qs   string
		want int
	}{
		{"q=cofre", 4},                 // name, any case
		{"q=cofre+gcn", 2},             // every word: Cofre GCN (client and server)
		{"q=COFRE+7.5.12", 2},          // a version
		{"q=api%2Fbackend", 2},         // the part
		{"app=jitsi", 2},               // exact slug
		{"app=jits", 0},                // not a prefix
		{"q=jitsi", 4},                 // the app, and Etherpad's part "Jitsi"
		{"family=gcn&q=jitsi", 2},      // gcn items only
		{"security=true", 2},           // the two psono-server items
		{"security=1&family=bolha", 1}, //
		{"q=secreto", 0},               // a draft's note: never
		{"q=100%25", 1},                // "%" is a character, not a wildcard
		{"q=%25", 1},                   //
		{"q=o_s", 1},                   // "_" too (modo_seguro)
		{"q=doxs", 0},                  // and never a one-character wildcard
		{"from=" + day.In(saoPaulo).Format("2006-01-02"), 3},                 // today: HermitStash, BookWyrm... and Odd
		{"to=" + day.AddDate(0, 0, -2).In(saoPaulo).Format("2006-01-02"), 7}, // the oldest round
		{"from=2026-11-21&to=2026-11-21", 3},                                 // one day
	} {
		if n, _ := api(c.qs); n != c.want {
			t.Errorf("%s: %d results, want %d", c.qs, n, c.want)
		}
	}
	for _, bad := range []string{"family=x", "app=Bad%20App", "from=2026-13-01", "from=2026-11-22&to=2026-11-01",
		"security=maybe", "q=" + strings.Repeat("a", 101), "q=a+b+c+d+e+f+g", "limit=0"} {
		if n, _ := api(bad); n != -400 {
			t.Errorf("%s: %d, want 400", bad, -n)
		}
	}
	// paging, newest first
	_, page1 := api("q=cofre&limit=3")
	_, page2 := api("q=cofre&limit=3&offset=3")
	if len(page1) != 3 || len(page2) != 1 || page1[0].Round < page2[0].Round {
		t.Errorf("paging: %v %v", page1, page2)
	}

	// the page: empty form, results, bad input
	if w := f.get("/search"); w.Code != 200 || strings.Contains(w.Body.String(), `role="status"`) {
		t.Errorf("empty search page: %d", w.Code)
	}
	body := f.get("/search?q=cofre+gcn").Body.String()
	if !strings.Contains(body, "<strong>2</strong>") || !strings.Contains(body, "Cofre GCN") || strings.Contains(body, "Cofre Bolha") {
		t.Errorf("search page results")
	}
	// the pager keeps the filters (regression: the template once escaped the query twice)
	for i := 0; i <= searchPerPage; i++ {
		d := f.draft(Round{Items: []Item{{App: "kuma", Name: "Uptime Kuma", Family: "gcn", From: "2.0." + strconv.Itoa(i), To: "2.0." + strconv.Itoa(i+1)}}})
		f.s.st.publishSiteOnly(ctx, d.ID, "x", day)
	}
	body = f.get("/search?q=kuma&family=gcn").Body.String()
	if !strings.Contains(body, `href="/search?family=gcn&amp;page=2&amp;q=kuma"`) {
		t.Fatalf("pager link missing:\n%s", body)
	}
	if body := f.get("/search?family=gcn&page=2&q=kuma").Body.String(); !strings.Contains(body, "<strong>31</strong>") || !strings.Contains(body, "2.0.0") {
		t.Error("page 2 lost the query")
	}
	if w := f.get("/search?family=x"); w.Code != 400 || !strings.Contains(w.Body.String(), `role="alert"`) {
		t.Errorf("bad search page: %d", w.Code)
	}
	if w := f.get("/search?q=cofre"); w.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Errorf("search page cache: %q", w.Header().Get("Cache-Control"))
	}
}

// TestSearchBusy: with every search slot taken, the page and the API answer 503 with
// Retry-After instead of queueing (anyone may search, and a search scans every item).
func TestSearchBusy(t *testing.T) {
	f := newFixture(t, false)
	for i := 0; i < searchSlots; i++ {
		f.s.searches <- struct{}{}
	}
	for _, path := range []string{"/search?q=memos", "/api/v1/search?q=memos"} {
		w := f.get(path)
		if w.Code != 503 || w.Header().Get("Retry-After") == "" {
			t.Errorf("%s with the slots taken: %d, Retry-After %q", path, w.Code, w.Header().Get("Retry-After"))
		}
	}
	<-f.s.searches
	if w := f.get("/search?q=memos"); w.Code != 200 {
		t.Errorf("with a slot free: %d", w.Code)
	}
}
