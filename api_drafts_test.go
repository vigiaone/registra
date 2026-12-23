package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// TestAPIOwnDrafts: a draft token sees, changes and discards its own drafts and nothing else;
// a round that is no longer a draft does not change; a session never gets in.
func TestAPIOwnDrafts(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	good := `{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"26.11.1","to":"26.11.2"}]}`
	h := func(tok string) map[string]string {
		return map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + tok}
	}
	mine := f.token() // "claude"
	other, _, err := f.tokens.CreateScoped("other", "test", 0, []string{scopeDrafts})
	if err != nil {
		t.Fatal(err)
	}
	reader, _, _ := f.tokens.CreateScoped("reader", "test", 0, []string{auth.ScopeRead})
	create := func(tok string) string {
		t.Helper()
		w := f.do("POST", "/api/v1/drafts", strings.NewReader(good), h(tok))
		if w.Code != 201 {
			t.Fatalf("create: %d %s", w.Code, w.Body.String())
		}
		return decode(t, w.Body.Bytes())["id"].(string)
	}
	a, b := create(mine), create(mine)
	theirs := create(other)
	person := f.draft(Round{Items: []Item{{App: "kuma", Name: "Kuma", Family: "gcn", From: "2.0", To: "2.1"}}}).ID

	// the list: mine only
	w := f.do("GET", "/api/v1/drafts", nil, h(mine))
	var list struct {
		Drafts []apiDraft `json:"drafts"`
	}
	json.Unmarshal(w.Body.Bytes(), &list)
	if w.Code != 200 || len(list.Drafts) != 2 {
		t.Fatalf("list: %d %d %s", w.Code, len(list.Drafts), w.Body.String())
	}
	for _, d := range list.Drafts {
		if d.ID != a && d.ID != b || !strings.HasSuffix(d.Preview, "#bolhaverso") || d.Max != 2400 {
			t.Errorf("listed: %+v", d)
		}
	}
	// someone else's round is not found, whatever the verb
	for _, id := range []string{theirs, person, "2099-01-01-01", "nope", "2026-11-22-01x"} {
		for _, m := range []string{"GET", "PUT", "DELETE"} {
			if w := f.do(m, "/api/v1/drafts/"+id, strings.NewReader(good), h(mine)); w.Code != 404 {
				t.Errorf("%s %s by another token: %d", m, id, w.Code)
			}
		}
	}
	// no token, a bad one, a read token, a session: never in
	for _, hd := range []map[string]string{{}, h("updates_0000000000000000_bad")} {
		if w := f.do("GET", "/api/v1/drafts/"+a, nil, hd); w.Code != 401 {
			t.Errorf("unauthenticated: %d", w.Code)
		}
	}
	if w := f.do("DELETE", "/api/v1/drafts/"+a, nil, h(reader)); w.Code != 403 {
		t.Errorf("read token: %d", w.Code)
	}
	c := f.login("Fundador")
	if w := f.do("DELETE", "/api/v1/drafts/"+a, nil, map[string]string{"Sec-Fetch-Site": "same-origin"}, c); w.Code != 401 {
		t.Errorf("session: %d", w.Code)
	}

	// change: checked like a new one
	changed := `{"note":"nova nota","items":[{"app":"memos","name":"Memos","family":"gcn","from":"26.11.1","to":"26.11.3","security":true}]}`
	w = f.do("PUT", "/api/v1/drafts/"+a, strings.NewReader(changed), h(mine))
	if w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body.String())
	}
	if rd, _ := f.s.st.get(ctx, a); rd.Note != "nova nota" || rd.Items[0].To != "26.11.3" || !rd.Items[0].Security || rd.CreatedBy != "token:claude" {
		t.Errorf("after put: %+v", rd)
	}
	for body, code := range map[string]int{
		`{"items":[]}`: 422,
		`{"items":[{"app":"Bad App","name":"x","family":"gcn","from":"1","to":"2"}]}`:                        422,
		`{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"1","to":"2"}],"status":"published"}`: 400, // no other field
		`{"items":[]} {"items":[]}`: 400,
		`nope`:                      400,
		`{"note":"` + strings.Repeat("x", 600) + `","items":[{"app":"memos","name":"Memos","family":"gcn","from":"1","to":"2","note":"` + strings.Repeat("y", 2500) + `"}]}`: 422,
	} {
		if w := f.do("PUT", "/api/v1/drafts/"+a, strings.NewReader(body), h(mine)); w.Code != code {
			t.Errorf("put %.40s: %d, want %d (%s)", body, w.Code, code, w.Body.String())
		}
	}
	if rd, _ := f.s.st.get(ctx, a); rd.Note != "nova nota" {
		t.Error("a refused put changed the draft")
	}

	// discard frees a place; a discarded or published round no longer changes
	if w := f.do("DELETE", "/api/v1/drafts/"+b, nil, h(mine)); w.Code != 204 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if w := f.do("DELETE", "/api/v1/drafts/"+b, nil, h(mine)); w.Code != 409 || decode(t, w.Body.Bytes())["status"] != statusDiscarded {
		t.Errorf("second delete: %d %s", w.Code, w.Body.String())
	}
	if err := f.s.st.publishSiteOnly(ctx, a, "gutocarvalho", f.s.now()); err != nil {
		t.Fatal(err)
	}
	if w := f.do("PUT", "/api/v1/drafts/"+a, strings.NewReader(good), h(mine)); w.Code != 409 {
		t.Errorf("put on a published round: %d", w.Code)
	}
	if w := f.do("DELETE", "/api/v1/drafts/"+a, nil, h(mine)); w.Code != 409 {
		t.Errorf("delete of a published round: %d", w.Code)
	}
	// the agent learns where its round went
	got := decode(t, f.do("GET", "/api/v1/drafts/"+a, nil, h(mine)).Body.Bytes())
	if got["status"] != statusPublished || got["public_url"] != "https://updates.test/r/"+a {
		t.Errorf("get published: %v", got)
	}
	json.Unmarshal(f.do("GET", "/api/v1/drafts", nil, h(mine)).Body.Bytes(), &list)
	if len(list.Drafts) != 0 {
		t.Errorf("waiting after publish and discard: %d", len(list.Drafts))
	}
	// nothing of this reached the official account
	if f.masto.postCount() != 0 {
		t.Error("the API posted")
	}
}

// TestDraftAPIFailuresCountPerClient: behind the proxy, five bad tokens from one client must
// not lock the other agents out (they all arrive from the proxy's address).
func TestDraftAPIFailuresCountPerClient(t *testing.T) {
	fs, err := parseConfigFile([]byte("trusted_proxies: [192.0.2.1]\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(fs.over(func(string) string { return "" }), false)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, true)
	withProxies := f.s.cfg
	withProxies.proxies = cfg.proxies
	s, err := newServer(withProxies, f.s.st, f.s.tmpl)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.tokens.Wait)
	if len(s.tokens.TrustedProxies) != 1 {
		t.Fatalf("trusted_proxies not passed to the draft tokens: %v", s.tokens.TrustedProxies)
	}
	f.s.tokens.TrustedProxies = s.tokens.TrustedProxies
	good := f.token()
	call := func(client, tok string) int {
		// httptest's RemoteAddr is 192.0.2.1, the proxy
		return f.do("GET", "/api/v1/drafts", nil, map[string]string{"X-Forwarded-For": client, "Authorization": "Bearer " + tok}).Code
	}
	for i := 0; i < 8; i++ {
		call("203.0.113.9", "updates_wrong")
	}
	if code := call("203.0.113.9", "updates_wrong"); code != 429 {
		t.Errorf("the failing client: %d, want 429", code)
	}
	if code := call("198.51.100.7", good); code != 200 {
		t.Errorf("another agent with a good token: %d, want 200", code)
	}
}

// TestRoundLocksForgotten: made-up ids from a draft token leave no lock behind, and an id
// past the 999th of a day keeps working.
func TestRoundLocksForgotten(t *testing.T) {
	f := newFixture(t, true)
	tok := f.token()
	h := map[string]string{"Authorization": "Bearer " + tok}
	for i := 100; i < 160; i++ {
		if w := f.do("DELETE", "/api/v1/drafts/3001-01-01-"+strconv.Itoa(i), nil, h); w.Code != 404 {
			t.Fatalf("DELETE a made-up id: %d", w.Code)
		}
	}
	var n int
	if err := f.s.st.db.DB.QueryRow(`SELECT COUNT(*) FROM leases`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d locks left after the requests ended", n)
	}
	if !reRoundID.MatchString("2026-11-22-1000") || reRoundID.MatchString("2026-11-22-10000") {
		t.Error("ids up to maxRoundsPerDay take 2 to 4 digits")
	}
}
