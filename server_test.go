package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/vigia/registra/internal/relnotes"
)

// fakeMastodon is bolha.us for the tests: OAuth for the sign-in, the statuses endpoint for
// posting (it records every post) and public timelines for the import.
type fakeMastodon struct {
	mu       sync.Mutex
	role     string
	posts    []url.Values
	keys     []string
	fail     bool // answer 500 without posting
	refuse   bool // answer 422 without posting
	lose     bool // post, then answer 502 (the answer is lost)
	forget   bool // no idempotency memory (the key expired)
	deleted  map[string]bool
	deletes  int  // DELETE calls that reached the instance
	delFail  bool // answer 500 to a delete, deleting nothing
	timeline []status
	srv      *httptest.Server
}

func newFakeMastodon(t *testing.T) *fakeMastodon {
	f := &fakeMastodon{role: "Magos", deleted: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code") != "good" || r.Form.Get("code_verifier") == "" {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": "user-token"})
	})
	mux.HandleFunc("GET /api/v1/accounts/verify_credentials", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") == "Bearer official-token" {
			json.NewEncoder(w).Encode(map[string]string{"id": "official", "acct": "atualizacoes"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"acct": "ana", "role": map[string]string{"name": f.role}})
	})
	mux.HandleFunc("POST /oauth/revoke", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /api/v1/statuses", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond) // like a real instance: the post takes a while, outside any lock
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer official-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if f.refuse {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		r.ParseForm()
		key := r.Header.Get("Idempotency-Key")
		for i, k := range f.keys { // like Mastodon: the same key returns the same post
			if k == key && !f.forget {
				json.NewEncoder(w).Encode(map[string]string{"id": fmt.Sprint(100 + i), "url": fmt.Sprintf("https://bolha.test/@atualizacoes/%d", 100+i)})
				return
			}
		}
		f.posts, f.keys = append(f.posts, r.Form), append(f.keys, key)
		n := 100 + len(f.posts) - 1
		if f.lose {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": fmt.Sprint(n), "url": fmt.Sprintf("https://bolha.test/@atualizacoes/%d", n)})
	})
	mux.HandleFunc("DELETE /api/v1/statuses/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer official-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.deletes++
		if f.delFail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		id := r.PathValue("id")
		var n int
		if _, err := fmt.Sscan(id, &n); err != nil || n < 100 || n >= 100+len(f.posts) || f.deleted[id] {
			w.WriteHeader(http.StatusNotFound) // like Mastodon: a post that is not (or no longer) there
			return
		}
		f.deleted[id] = true
		json.NewEncoder(w).Encode(map[string]string{"id": id})
	})
	mux.HandleFunc("GET /api/v1/accounts/lookup", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"id": "acct-" + r.URL.Query().Get("acct")})
	})
	mux.HandleFunc("GET /api/v1/accounts/{id}/statuses", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.PathValue("id") == "official" { // the official account's own posts, newest first
			out := []status{}
			for i := len(f.posts) - 1; i >= 0; i-- {
				out = append(out, status{ID: fmt.Sprint(100 + i), URL: fmt.Sprintf("https://bolha.test/@atualizacoes/%d", 100+i),
					Content: "<p>" + strings.ReplaceAll(f.posts[i].Get("status"), "\n", "<br>") + "</p>"})
			}
			json.NewEncoder(w).Encode(out)
			return
		}
		if r.PathValue("id") != "acct-updates" || r.URL.Query().Get("max_id") != "" {
			w.Write([]byte("[]"))
			return
		}
		json.NewEncoder(w).Encode(f.timeline)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeMastodon) postCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.posts)
}

type fixture struct {
	t      *testing.T
	s      *server
	h      http.Handler
	masto  *fakeMastodon
	tokens *auth.Tokens
	db     string // the database, for replica
}

func newFixture(t *testing.T, posting bool) *fixture { return newFixtureWith(t, posting, "") }

// replica is a second server on the same databases, with its own connections and no folder.
func (f *fixture) replica() *fixture {
	f.t.Helper()
	st, err := openStore(f.db)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { st.Close() })
	cfg := f.s.cfg
	cfg.dataDir = filepath.Join(f.t.TempDir(), "none")
	cfg.auth.SessionsFile = ""
	return startFixture(f.t, cfg, st, f.masto, f.db)
}

func newFixtureWith(t *testing.T, posting bool, authDB string) *fixture {
	t.Helper()
	fm := newFakeMastodon(t)
	dir := t.TempDir()
	db := testDB(t, dir)
	st, err := openStore(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config{authDB: authDB, listen: ":0", lang: "pt", family: "bolha", dataDir: dir, baseURL: "https://updates.test",
		maxChars: 2400, instance: fm.srv.URL, visibility: "public", tags: "#bolhaverso",
		auth: auth.Config{App: "updates", Secret: []byte(strings.Repeat("k", 32)), Providers: []auth.Provider{
			&auth.Mastodon{ProviderInfo: auth.ProviderInfo{ID: "bolha", Label: "bolha.us",
				Roles: auth.RoleMap{"fundador": auth.Admin, "magos": auth.Editor, "protetores": auth.Viewer}},
				Instance: fm.srv.URL, ClientID: "id", ClientSecret: "secret"},
		}}}
	if posting {
		cfg.token = "official-token"
	}
	return startFixture(t, cfg, st, fm, db)
}

func startFixture(t *testing.T, cfg config, st *store, fm *fakeMastodon, db string) *fixture {
	t.Helper()
	tmpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	s, err := newServer(cfg, st, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 11, 22, 15, 0, 0, 0, time.UTC) }
	// a request with a token records its last use in the background: wait for that write
	// before TempDir removes the directory (registered after TempDir, so it runs first)
	t.Cleanup(s.close)
	t.Cleanup(s.tokens.Wait)
	return &fixture{t: t, s: s, h: s.routes(), masto: fm, tokens: s.tokens, db: db}
}

func (f *fixture) do(method, path string, body io.Reader, header map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, body)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		if c != nil {
			r.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f *fixture) get(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return f.do("GET", path, nil, nil, cookies...)
}

// post sends a form from the same site (as a browser does), unless site says otherwise.
func (f *fixture) post(path string, form url.Values, site string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return f.do("POST", path, strings.NewReader(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Sec-Fetch-Site": site}, cookies...)
}

func cookieNamed(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// login signs in at the fake bolha.us with a role and returns the session cookie.
func (f *fixture) login(role string) *http.Cookie {
	f.t.Helper()
	f.masto.mu.Lock()
	f.masto.role = role
	f.masto.mu.Unlock()
	w := f.get("/login?provider=bolha&next=/drafts")
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil || loc.Query().Get("state") == "" {
		f.t.Fatalf("login redirect %d %q", w.Code, w.Header().Get("Location"))
	}
	w = f.get("/auth/callback?code=good&state="+loc.Query().Get("state"), cookieNamed(w, "__Host-updates-state"))
	c := cookieNamed(w, "__Host-updates")
	if c == nil {
		f.t.Fatalf("no session: %d %s", w.Code, w.Body.String())
	}
	return c
}

func (f *fixture) token() string {
	f.t.Helper()
	v, _, err := f.tokens.Create("claude", "test", 0)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fixture) apiDraft(token string, body string) *httptest.ResponseRecorder {
	h := map[string]string{"Content-Type": "application/json"}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return f.do("POST", "/api/drafts", strings.NewReader(body), h)
}

func (f *fixture) draft(r Round) Round {
	f.t.Helper()
	if errs := validate(&r); len(errs) > 0 {
		f.t.Fatalf("draft: %+v", errs)
	}
	r.Status, r.CreatedAt, r.CreatedBy = statusDraft, f.s.now(), "test"
	if err := f.s.st.create(context.Background(), &r); err != nil {
		f.t.Fatal(err)
	}
	return r
}

var reHash = regexp.MustCompile(`name="hash" value="([0-9a-f]{64})"`)
var reCSRF = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// draftForm opens a draft as the person would and returns the hash and CSRF token it shows.
func (f *fixture) draftForm(id string, c *http.Cookie) (hash, csrf string, csrfCookie *http.Cookie) {
	f.t.Helper()
	w := f.get("/drafts/"+id, c)
	if w.Code != 200 {
		f.t.Fatalf("draft page %d", w.Code)
	}
	if m := reHash.FindStringSubmatch(w.Body.String()); m != nil {
		hash = m[1]
	}
	if m := reCSRF.FindStringSubmatch(w.Body.String()); m != nil {
		csrf = m[1]
	}
	for _, ck := range w.Result().Cookies() {
		if strings.Contains(ck.Name, "csrf") {
			csrfCookie = ck
		}
	}
	return hash, csrf, csrfCookie
}

// ---------------------------------------------------------------- the template's rules

func TestSecurityHeadersEverywhere(t *testing.T) {
	f := newFixture(t, false)
	for _, path := range []string{"/", "/apps", "/search?q=memos", "/search?family=x", "/api/v1/config", "/api/v1/search?q=a", "/feed.xml", "/feed.json", "/release-notes", "/release-notes.json", "/healthz", "/assets/style.css", "/nope", "/drafts"} {
		h := f.get(path).Header()
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", path)
		}
		csp := h.Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe-inline") {
			t.Errorf("%s: weak CSP %q", path, csp)
		}
		if h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: no Referrer-Policy", path)
		}
	}
	res := f.apiDraft("", "{}")
	if res.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("api: no nosniff")
	}
}

func TestFontsServed(t *testing.T) {
	f := newFixture(t, false)
	w := f.get("/assets/fonts/ubuntu-latin-400-normal.woff2")
	if w.Code != 200 || w.Body.Len() == 0 || w.Header().Get("Content-Type") != "font/woff2" {
		t.Fatalf("font: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "font-src 'self'") {
		t.Error("CSP without font-src 'self'")
	}
}

func TestPagesHaveNothingInline(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[1])
	c := f.login("Magos")
	f.s.st.publishSiteOnly(context.Background(), f.draft(today[2]).ID, "x", f.s.now())
	for _, path := range []string{"/", "/apps", "/apps/memos", "/search", "/search?q=memos", "/release-notes", "/api-docs", "/nope", "/drafts", "/drafts/new", "/drafts/" + d.ID} {
		body := f.get(path, c).Body.String()
		for _, bad := range []string{"<script>", "<style", " style=", " onclick=", " onload="} {
			if strings.Contains(body, bad) {
				t.Errorf("%s has inline %q, which the CSP blocks", path, bad)
			}
		}
	}
}

func TestReleaseNotes(t *testing.T) {
	f := newFixture(t, false)
	if w := f.get("/release-notes"); w.Code != 200 || !strings.Contains(w.Body.String(), `id="v`+releases[0].Version+`"`) {
		t.Fatalf("/release-notes: %d", w.Code)
	}
	if w := f.get("/release-notes.json"); w.Code != 200 || !strings.Contains(w.Body.String(), `"app": "registra"`) {
		t.Fatalf("/release-notes.json: %d", w.Code)
	} // the family's header links the release notes on every page
	if w := f.get("/"); !strings.Contains(w.Body.String(), `class="toggle" href="/release-notes"`) {
		t.Error("no release notes link in the header")
	}
}

func TestChangelogHasVersion(t *testing.T) {
	if err := relnotes.Check(changelog, versionFile); err != nil {
		t.Fatal(err)
	}
}

func TestLanguage(t *testing.T) {
	f := newFixture(t, false)
	if body := f.do("GET", "/", nil, map[string]string{"Accept-Language": "en-US,en;q=0.9"}).Body.String(); !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "What was") {
		t.Fatal("Accept-Language en did not give English")
	}
	if body := f.do("GET", "/", nil, map[string]string{"Accept-Language": "de"}).Body.String(); !strings.Contains(body, `lang="pt"`) {
		t.Fatal("unknown language did not fall back to REGISTRA_LANG")
	}
	w := f.do("GET", "/?lang=en", nil, map[string]string{"Accept-Language": "pt"})
	c := cookieNamed(w, langCookie)
	if !strings.Contains(w.Body.String(), `lang="en"`) || c == nil || c.Value != "en" || !c.HttpOnly || !c.Secure {
		t.Fatalf("?lang=en: cookie %+v", c)
	}
}

func TestTextsInBothLanguages(t *testing.T) {
	for key := range translations["en"] {
		if translations["pt"][key] == "" {
			t.Errorf("%q missing in pt", key)
		}
	}
	for key := range translations["pt"] {
		if translations["en"][key] == "" {
			t.Errorf("%q missing in en", key)
		}
	}
	// Keys the templates build from data (field_*, err_*, status_*, msg_*, level_*, fam_*, auth_*).
	var keys []string
	for _, f := range []string{"items", "note", "note_en", "app", "name", "component", "family", "from", "to", "level", "url", "upstream"} {
		keys = append(keys, "field_"+f)
	}
	for _, c := range []string{"required", "too_long", "invalid", "cofre_url", "too_many", "empty"} {
		keys = append(keys, "err_"+c)
	}
	for _, s := range []string{statusDraft, statusPublishing, statusPublished, statusDiscarded} {
		keys = append(keys, "status_"+s)
	}
	for _, m := range []string{"saved", "created", "post_failed", "changed", "not_draft", "posting_off", "too_long"} {
		keys = append(keys, "msg_"+m)
	}
	for l := range levels {
		if l != "" {
			keys = append(keys, "level_"+l)
		}
	}
	for fam := range families {
		keys = append(keys, "fam_"+fam)
	}
	for _, k := range []string{auth.ErrExpired, auth.ErrDenied, auth.ErrUpstream, auth.ErrRole, auth.ErrForm, auth.ErrInternal} {
		keys = append(keys, "auth_"+k)
	}
	for _, k := range keys {
		if translations["pt"][k] == "" || translations["en"][k] == "" {
			t.Errorf("%q missing", k)
		}
	}
}

func TestPanicIsContained(t *testing.T) {
	h := recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret detail") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("panic: %d %q", rec.Code, rec.Body.String())
	}
}

func TestHealthURL(t *testing.T) {
	for listen, want := range map[string]string{
		":8080": "http://127.0.0.1:8080/healthz", "0.0.0.0:9000": "http://127.0.0.1:9000/healthz",
		"[::]:9000": "http://127.0.0.1:9000/healthz", "127.0.0.1:7000": "http://127.0.0.1:7000/healthz",
		"[::1]:7000": "http://[::1]:7000/healthz",
	} {
		if got, err := healthURL(listen); err != nil || got != want {
			t.Errorf("healthURL(%q) = %q, %v; want %q", listen, got, err, want)
		}
	}
	if _, err := healthURL("8080"); err == nil {
		t.Error("a bare port without ':' must be rejected")
	}
}

// TestConfig: the defaults and the checks, read as loadConfigFrom reads them (registra.yaml's
// values by variable name, fileSettings.over).
func TestConfig(t *testing.T) {
	set := map[string]string{}
	load := func(withAuth bool) (config, error) {
		return loadConfigFrom(func(k string) string { return set[k] }, withAuth)
	}
	c, err := load(false)
	if err != nil || c.listen != ":8080" || c.lang != "pt" || c.family != "gcn" || c.maxChars != 2400 || c.visibility != "public" || c.token != "" || c.tags != "" ||
		c.instance != "" || c.links != nil {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	// posting needs to know where: a token without an instance does not start, and says why
	set["REGISTRA_MASTODON_TOKEN"] = "tok"
	if _, err := load(false); err == nil || !strings.Contains(fileError(err).Error(), "posting.instance is required") || strings.Contains(err.Error(), "tok") {
		t.Fatalf("token without instance: %v", err)
	}
	set["REGISTRA_MASTODON_INSTANCE"] = "https://example.social/"
	if c, err := load(false); err != nil || c.instance != "https://example.social" {
		t.Fatalf("instance: %q %v", c.instance, err)
	}
	clear(set)
	set["REGISTRA_LINK_DOMAINS"] = "example.org,example.net"
	if c, err := load(false); err != nil || strings.Join(c.links, " ") != "example.org example.net" {
		t.Fatalf("link domains: %v %v", c.links, err)
	}
	clear(set)
	for k, v := range map[string]string{"REGISTRA_FAMILY": "rabi", "REGISTRA_LISTEN": "8080", "REGISTRA_LANG": "de",
		"REGISTRA_MASTODON_INSTANCE": "http://bolha.us", "REGISTRA_POST_VISIBILITY": "everyone", "REGISTRA_MAX_CHARS": "10", "REGISTRA_POST_TAGS": "bolhaverso",
		"REGISTRA_LINK_DOMAINS": "https://example.org", "REGISTRA_TRUSTED_PROXIES": "not-an-address"} {
		t.Run(k, func(t *testing.T) {
			set := map[string]string{k: v}
			if _, err := loadConfigFrom(func(k string) string { return set[k] }, false); err == nil {
				t.Fatalf("%s=%s accepted", k, v)
			}
		})
	}
	set["REGISTRA_POST_TAGS"] = "#bolhaverso, #fediverso"
	if c, err := load(false); err != nil || c.tags != "#bolhaverso #fediverso" {
		t.Fatalf("tags: %q %v", c.tags, err)
	}
	clear(set)
	if _, err := load(true); err == nil || !strings.Contains(fileError(err).Error(), "base_url is required") {
		t.Fatalf("the server started without base_url: %v", err)
	}
}

// ---------------------------------------------------------------- public pages

// A draft, an interrupted post or a discarded round never shows on a public page or feed.
func TestOnlyPublishedRoundsArePublic(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	pub := f.draft(Round{Items: []Item{{App: "visible-app", Name: "Visible", Family: "bolha", From: "1.0.0", To: "1.0.1"}}})
	if err := f.s.st.publishSiteOnly(ctx, pub.ID, "x", f.s.now()); err != nil {
		t.Fatal(err)
	}
	draft := f.draft(Round{Items: []Item{{App: "secret-draft", Name: "SecretDraft", Family: "bolha", From: "1.0.0", To: "1.0.1"}}})
	gone := f.draft(Round{Items: []Item{{App: "secret-gone", Name: "SecretGone", Family: "gcn", From: "1.0.0", To: "1.0.1"}}})
	f.s.st.discard(ctx, gone.ID)
	stuck := f.draft(Round{Items: []Item{{App: "secret-stuck", Name: "SecretStuck", Family: "gcn", From: "1.0.0", To: "1.0.1"}}})
	f.s.st.startPosting(ctx, stuck.ID)
	back := f.draft(Round{Items: []Item{{App: "secret-back", Name: "SecretBack", Family: "bolha", From: "1.0.0", To: "1.0.1"}}})
	f.s.st.publishSiteOnly(ctx, back.ID, "x", f.s.now())
	if err := f.s.st.retract(ctx, back.ID, "x", "", f.s.now()); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/", "/?f=bolha", "/?f=gcn", "/apps", "/feed.xml", "/feed.json", "/r/" + pub.ID} {
		w := f.get(path)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		if strings.Contains(w.Body.String(), "Secret") {
			t.Errorf("%s shows an unpublished round", path)
		}
		if !strings.Contains(w.Body.String(), "Visible") && path != "/?f=gcn" {
			t.Errorf("%s misses the published round", path)
		}
	}
	for _, id := range []string{draft.ID, gone.ID, stuck.ID, back.ID} {
		if w := f.get("/r/" + id); w.Code != 404 {
			t.Errorf("/r/%s: %d", id, w.Code)
		}
	}
	for _, app := range []string{"secret-draft", "secret-gone", "secret-stuck", "secret-back"} {
		if w := f.get("/apps/" + app); w.Code != 404 {
			t.Errorf("/apps/%s: %d", app, w.Code)
		}
	}
	// The drafts pages need sign-in.
	if w := f.get("/drafts/" + draft.ID); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("/drafts/%s without sign-in: %d", draft.ID, w.Code)
	}
	// Anonymous public pages may be cached; signed-in pages never.
	if cc := f.get("/").Header().Get("Cache-Control"); cc != "public, max-age=60" {
		t.Errorf("public page Cache-Control %q", cc)
	}
	c := f.login("Protetores")
	if cc := f.get("/drafts", c).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("drafts Cache-Control %q", cc)
	}
	if cc := f.get("/", c).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("signed-in home Cache-Control %q", cc)
	}
}

func TestFiltersAndAppHistory(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	for _, r := range today {
		d := f.draft(r)
		f.s.st.publishSiteOnly(ctx, d.ID, "x", f.s.now())
	}
	if body := f.get("/?f=sec").Body.String(); !strings.Contains(body, "Cofre GCN") || strings.Contains(body, "BookWyrm") {
		t.Error("security filter")
	}
	if body := f.get("/?f=gcn").Body.String(); !strings.Contains(body, "Memos") || strings.Contains(body, "Stirling") {
		t.Error("gcn filter")
	}
	body := f.get("/apps/psono-server").Body.String()
	if strings.Count(body, "7.5.12") != 2 {
		t.Errorf("app history: %d", strings.Count(body, "7.5.12"))
	}
	if w := f.get("/apps/Bad%20App"); w.Code != 404 {
		t.Errorf("bad app slug: %d", w.Code)
	}
	var feed struct {
		Items []struct {
			Title   string `json:"title"`
			Updates []Item `json:"_updates"`
		} `json:"items"`
	}
	if err := json.Unmarshal(f.get("/feed.json").Body.Bytes(), &feed); err != nil || len(feed.Items) != 3 {
		t.Fatalf("feed.json: %v %d", err, len(feed.Items))
	}
	if w := f.get("/feed.xml"); !strings.Contains(w.Body.String(), "<feed xmlns=\"http://www.w3.org/2005/Atom\">") {
		t.Error("atom")
	}
	// After a domain change the entry ids stay on the first domain; the links follow the new one.
	f.s.cfg.feedIDBase = "https://updates.bolha.io"
	atom := f.get("/feed.xml").Body.String()
	if !strings.Contains(atom, "<id>https://updates.bolha.io/r/") || !strings.Contains(atom, `href="https://updates.test/r/`) {
		t.Errorf("atom ids/links after a domain change:\n%s", atom)
	}
	js := f.get("/feed.json").Body.String()
	if !strings.Contains(js, `"id": "https://updates.bolha.io/r/`) || !strings.Contains(js, `"url": "https://updates.test/r/`) {
		t.Errorf("json feed ids/urls after a domain change:\n%s", js)
	}
}

// ---------------------------------------------------------------- the API

func TestAPIDrafts(t *testing.T) {
	f := newFixture(t, true)
	good := `{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"26.11.1","to":"26.11.2","url":"memos.gutocarvalho.net"}]}`

	if w := f.apiDraft("", good); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
	// A browser session without the header never reaches the handler (no CSRF on this route).
	c := f.login("Fundador")
	w := f.do("POST", "/api/drafts", strings.NewReader(good), map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, c)
	if w.Code != 401 {
		t.Errorf("session without token: %d", w.Code)
	}
	if w := f.apiDraft("updates_0000000000000000_bad", good); w.Code != 401 {
		t.Errorf("bad token: %d", w.Code)
	}
	tok := f.token()
	w = f.apiDraft(tok, good)
	if w.Code != 201 {
		t.Fatalf("good draft: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		ID, Status, URL, Preview string
		Chars                    int
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.ID != "2026-11-22-01" || out.Status != "draft" || !strings.HasSuffix(out.Preview, "https://updates.test/r/2026-11-22-01\n\n#bolhaverso") {
		t.Fatalf("answer: %+v", out)
	}
	rd, _ := f.s.st.get(context.Background(), out.ID)
	if rd.CreatedBy != "token:claude" || rd.Items[0].Level != "patch" {
		t.Errorf("stored: %+v", rd)
	}
	for name, body := range map[string]string{
		"unknown field": `{"items":[],"publish":true}`,
		"not json":      `items`,
		"invalid":       `{"items":[{"app":"x","name":"@guto","family":"gcn","from":"1","to":"2"}]}`,
		"cofre url":     `{"items":[{"app":"psono","name":"Cofre GCN","family":"gcn","from":"1","to":"2","url":"cofre.carvalho.life"}]}`,
	} {
		if w := f.apiDraft(tok, body); w.Code != 400 && w.Code != 422 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	big := `{"items":[` + strings.Repeat(`{"app":"x","name":"`+strings.Repeat("a", 50)+`","family":"gcn","from":"1","to":"2","url":"`+strings.Repeat("a", 60)+`.bolha.io"},`, 39) +
		`{"app":"x","name":"a","family":"gcn","from":"1","to":"2"}]}`
	if w := f.apiDraft(tok, big); w.Code != 422 || !strings.Contains(w.Body.String(), "too_long") {
		t.Errorf("post over the limit: %d %s", w.Code, w.Body.String())
	}
	// A token opens no page and publishes nothing.
	h := map[string]string{"Authorization": "Bearer " + tok, "Content-Type": "application/x-www-form-urlencoded", "Sec-Fetch-Site": "same-origin"}
	if w := f.do("POST", "/drafts/"+out.ID+"/publish", strings.NewReader("mode=site"), h); w.Code != 403 {
		t.Errorf("token publishing: %d", w.Code)
	}
	if w := f.do("GET", "/drafts", nil, map[string]string{"Authorization": "Bearer " + tok}); w.Code == 200 {
		t.Error("token opened the drafts page")
	}
	if rd, _ := f.s.st.get(context.Background(), out.ID); rd.Status != statusDraft {
		t.Errorf("status %s", rd.Status)
	}
	if f.masto.postCount() != 0 {
		t.Error("something was posted")
	}
}

// ---------------------------------------------------------------- publishing

func TestPublishToMastodon(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[1])
	c := f.login("Magos")
	hash, csrf, cc := f.draftForm(d.ID, c)
	if hash == "" {
		t.Fatal("no publish form for an editor")
	}

	// From another site: CSRF refuses.
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}}, "cross-site", c); w.Code != 403 {
		t.Errorf("cross-site publish: %d", w.Code)
	}
	// A stale page (another hash): nothing goes out.
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {strings.Repeat("0", 64)}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc); w.Code != 409 {
		t.Errorf("stale hash: %d", w.Code)
	}
	if f.masto.postCount() != 0 {
		t.Fatal("posted with a stale hash")
	}
	// registra.yaml changed the visibility after the page was opened: refused, never posted
	// with a visibility the person did not see.
	cfg := f.s.cfg
	cfg.visibility = "direct"
	f.s.setPosting(cfg)
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc); w.Code != 409 || f.masto.postCount() != 0 {
		t.Fatalf("visibility changed under the page: %d, %d posts", w.Code, f.masto.postCount())
	}
	f.s.setPosting(f.s.cfg)
	ps := *f.s.live.Load()
	ps.titles = houseTitles
	f.s.live.Store(&ps)
	hash, csrf, cc = f.draftForm(d.ID, c)
	w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc)
	if w.Code != 303 || w.Header().Get("Location") != "/r/"+d.ID {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	if f.masto.postCount() != 1 {
		t.Fatalf("%d posts", f.masto.postCount())
	}
	p := f.masto.posts[0]
	want := golden(t, "toot-02.md") + "\n\nhttps://updates.test/r/" + d.ID + "\n\n#bolhaverso"
	if p.Get("status") != want || p.Get("content_type") != "text/markdown" || p.Get("visibility") != "public" || f.masto.keys[0] != "updates-"+d.ID {
		t.Errorf("post: %q %v key %q", p.Get("status"), p, f.masto.keys[0])
	}
	rd, _ := f.s.st.get(context.Background(), d.ID)
	if rd.Status != statusPublished || rd.MastodonURL == "" || rd.PublishedBy != "bolha:ana" {
		t.Errorf("round after publish: %+v", rd)
	}
	if body := f.get("/r/" + d.ID).Body.String(); !strings.Contains(body, rd.MastodonURL) {
		t.Error("round page without the post link")
	}
	// A second click never posts twice.
	f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc)
	if f.masto.postCount() != 1 {
		t.Error("posted twice")
	}
}

// Two clicks at the same time (or two editors) post once.
func TestConcurrentPublishPostsOnce(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[1])
	c := f.login("Magos")
	hash, csrf, cc := f.draftForm(d.ID, c)
	f.masto.forget = true // Mastodon stores the key only after the post: requests in flight both miss it
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); f.publish(d.ID, hash, csrf, c, cc) }()
	}
	wg.Wait()
	if n := f.masto.postCount(); n != 1 {
		t.Fatalf("%d posts", n)
	}
}

// A leaked draft token fills the list up to a cap, never more.
func TestDraftCapPerToken(t *testing.T) {
	f := newFixture(t, false)
	tok := f.token()
	body := `{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"1.0.0","to":"1.0.1"}]}`
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for i := 0; i < maxOpenDrafts+10; i++ { // all at once: the cap holds under concurrency
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := f.apiDraft(tok, body); w.Code == 201 {
				mu.Lock()
				created++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if created != maxOpenDrafts {
		t.Fatalf("%d drafts created, cap %d", created, maxOpenDrafts)
	}
}

func TestViewerCannotPublishOrEdit(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[2])
	c := f.login("Protetores")
	w := f.get("/drafts/"+d.ID, c)
	if w.Code != 200 || reHash.MatchString(w.Body.String()) || strings.Contains(w.Body.String(), `action="/drafts/`+d.ID+`"`) {
		t.Fatalf("viewer page: %d", w.Code)
	}
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {roundHash(d, toot(d, f.s.link(d.ID), f.s.cfg.tags, f.s.posting().titles), "public")}, "mode": {"mastodon"}}, "same-origin", c); w.Code != 403 {
		t.Errorf("viewer publish: %d", w.Code)
	}
	if w := f.post("/drafts/"+d.ID+"/discard", nil, "same-origin", c); w.Code != 403 {
		t.Errorf("viewer discard: %d", w.Code)
	}
	if f.masto.postCount() != 0 {
		t.Error("viewer posted")
	}
}

func TestPostingOffAndSiteOnly(t *testing.T) {
	f := newFixture(t, false)
	d := f.draft(today[2])
	c := f.login("Fundador")
	hash, csrf, cc := f.draftForm(d.ID, c)
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc); w.Code != 409 {
		t.Errorf("posting off: %d", w.Code)
	}
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {hash}, "mode": {"site"}, "csrf": {csrf}}, "same-origin", c, cc); w.Code != 303 {
		t.Fatalf("site only: %d", w.Code)
	}
	if rd, _ := f.s.st.get(context.Background(), d.ID); rd.Status != statusPublished || rd.MastodonURL != "" {
		t.Errorf("site only: %+v", rd)
	}
	if f.masto.postCount() != 0 {
		t.Error("site only posted")
	}
}

func (f *fixture) publish(id, hash, csrf string, c, cc *http.Cookie) *httptest.ResponseRecorder {
	return f.post("/drafts/"+id+"/publish", url.Values{"hash": {hash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc)
}

// A 5xx without a post: the round stays locked (it may have gone out), and the retry finds
// nothing on the account and posts once.
func TestFailedPostCanBeRetried(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[0])
	c := f.login("Magos")
	hash, csrf, cc := f.draftForm(d.ID, c)
	f.masto.fail = true
	w := f.publish(d.ID, hash, csrf, c, cc)
	if w.Code != 303 || !strings.Contains(w.Header().Get("Location"), "post_failed") {
		t.Fatalf("failed post: %d %q", w.Code, w.Header().Get("Location"))
	}
	rd, _ := f.s.st.get(context.Background(), d.ID)
	if rd.Status != statusPublishing || rd.LastError == "" {
		t.Fatalf("after an uncertain failure: %+v", rd)
	}
	if f.get("/r/"+d.ID).Code != 404 {
		t.Error("failed round is public")
	}
	if w := f.post("/drafts/"+d.ID, url.Values{"csrf": {csrf}, "rows": {"1"}, "app_0": {"x"}, "name_0": {"X"}, "family_0": {"gcn"}, "from_0": {"1"}, "to_0": {"2"}}, "same-origin", c, cc); w.Code != 409 {
		t.Errorf("edit of a locked round: %d", w.Code)
	}
	f.masto.fail = false
	f.publish(d.ID, hash, csrf, c, cc)
	if rd, _ := f.s.st.get(context.Background(), d.ID); rd.Status != statusPublished || f.masto.postCount() != 1 {
		t.Fatalf("retry: %+v, %d posts", rd, f.masto.postCount())
	}
}

// The post went out but the answer was lost, and the key is no longer remembered: the retry
// finds the post on the account by the round's link and records it, without a second post.
func TestLostAnswerNeverPostsTwice(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[1])
	c := f.login("Magos")
	hash, csrf, cc := f.draftForm(d.ID, c)
	f.masto.lose, f.masto.forget = true, true
	f.publish(d.ID, hash, csrf, c, cc)
	if rd, _ := f.s.st.get(context.Background(), d.ID); rd.Status != statusPublishing || f.masto.postCount() != 1 {
		t.Fatalf("after the lost answer: %+v, %d posts", rd, f.masto.postCount())
	}
	f.masto.lose = false
	f.publish(d.ID, hash, csrf, c, cc)
	rd, _ := f.s.st.get(context.Background(), d.ID)
	if f.masto.postCount() != 1 || rd.Status != statusPublished || rd.MastodonURL != "https://bolha.test/@atualizacoes/100" {
		t.Fatalf("retry posted again or did not record: %d posts, %+v", f.masto.postCount(), rd)
	}
}

// A refusal (4xx) means nothing went out: the round is a draft again, editable.
func TestRefusedPostIsEditableAgain(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[2])
	c := f.login("Magos")
	hash, csrf, cc := f.draftForm(d.ID, c)
	f.masto.refuse = true
	f.publish(d.ID, hash, csrf, c, cc)
	if rd, _ := f.s.st.get(context.Background(), d.ID); rd.Status != statusDraft || !strings.Contains(rd.LastError, "422") {
		t.Fatalf("after a refusal: %+v", rd)
	}
}

func TestEditDraft(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[2])
	c := f.login("Magos")
	oldHash, csrf, cc := f.draftForm(d.ID, c)
	form := url.Values{"csrf": {csrf}, "rows": {"3"}, "note": {"Rodada de teste"},
		"app_0": {"bookwyrm"}, "name_0": {"BookWyrm"}, "family_0": {"bolha"}, "from_0": {"0.9.4"}, "to_0": {"0.9.5"}, "url_0": {"bolha.review"},
		"app_1": {"hermitstash"}, "name_1": {"HermitStash"}, "family_1": {"bolha"}, "from_1": {"1.16.1"}, "to_1": {"1.16.2"}, "remove_1": {"on"},
	}
	if w := f.post("/drafts/"+d.ID, form, "same-origin", c, cc); w.Code != 303 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	rd, _ := f.s.st.get(context.Background(), d.ID)
	if len(rd.Items) != 1 || rd.Note != "Rodada de teste" {
		t.Fatalf("saved: %+v", rd)
	}
	// The page opened before the edit can no longer publish.
	if w := f.post("/drafts/"+d.ID+"/publish", url.Values{"hash": {oldHash}, "mode": {"mastodon"}, "csrf": {csrf}}, "same-origin", c, cc); w.Code != 409 {
		t.Errorf("publish with the old preview: %d", w.Code)
	}
	// Invalid input comes back with the errors, nothing saved.
	form.Set("name_0", "Book@Wyrm")
	w := f.post("/drafts/"+d.ID, form, "same-origin", c, cc)
	if w.Code != 422 || !strings.Contains(w.Body.String(), translations["pt"]["err_invalid"]) {
		t.Errorf("invalid save: %d", w.Code)
	}
	// A new round from the web.
	form.Set("name_0", "BookWyrm")
	if w := f.post("/drafts", form, "same-origin", c, cc); w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/drafts/2026-11-22-02") {
		t.Errorf("create: %d %q", w.Code, w.Header().Get("Location"))
	}
	// Discard.
	if w := f.post("/drafts/"+d.ID+"/discard", url.Values{"csrf": {csrf}}, "same-origin", c, cc); w.Code != 303 {
		t.Errorf("discard: %d", w.Code)
	}
	if w := f.post("/drafts/"+d.ID, form, "same-origin", c, cc); w.Code != 409 {
		t.Errorf("edit after discard: %d", w.Code)
	}
}

// The edit form keeps what was typed when a save is refused: the error at its field in the
// right row, the removal still marked, the notes on one line.
func TestEditFormErrors(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[2])
	c := f.login("Magos")
	_, csrf, cc := f.draftForm(d.ID, c)
	form := url.Values{"csrf": {csrf}, "rows": {"4"},
		"app_0": {"a"}, "name_0": {"Alfa"}, "family_0": {"bolha"}, "from_0": {"1"}, "to_0": {"2"}, "remove_0": {"on"},
		"app_3": {"b"}, "name_3": {"Beta"}, "family_3": {"gcn"}, "from_3": {"1 0"}, "to_3": {"2"}, "note_3": {"uma\r\nnota"},
	}
	w := f.post("/drafts/"+d.ID, form, "same-origin", c, cc)
	body := w.Body.String()
	if w.Code != 422 {
		t.Fatalf("save: %d", w.Code)
	}
	for _, want := range []string{`href="#from_1"`, `id="from_1_err"`, `name="remove_0" data-f="remove" checked`, "uma nota", " data-unsaved"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{`id="from_0_err"`, `/publish"`} {
		if strings.Contains(body, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	form.Set("from_3", "1.0")
	if w := f.post("/drafts/"+d.ID, form, "same-origin", c, cc); w.Code != 303 {
		t.Fatalf("save: %d", w.Code)
	}
	rd, _ := f.s.st.get(context.Background(), d.ID)
	if len(rd.Items) != 1 || rd.Items[0].App != "b" || rd.Items[0].Note != "uma nota" {
		t.Fatalf("saved: %+v", rd.Items)
	}
}

// The form suggests published services only, each name and part once, newest first.
func TestKnownServices(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	f.s.st.publishSiteOnly(ctx, f.draft(Round{Items: []Item{{App: "a", Name: "Alfa", Family: "gcn", From: "1.0", To: "1.1", URL: "a.bolha.in"}}}).ID, "x", f.s.now())
	f.s.st.publishSiteOnly(ctx, f.draft(Round{Items: []Item{{App: "a", Name: "Alfa", Family: "gcn", From: "1.1", To: "1.2"}}}).ID, "x", f.s.now().Add(time.Hour))
	f.draft(Round{Items: []Item{{App: "s", Name: "Secreto", Family: "gcn", From: "1", To: "2"}}})
	got, err := f.s.st.known(ctx)
	if err != nil || len(got) != 1 || got[0].To != "1.2" {
		t.Fatalf("known: %+v %v", got, err)
	}
	c := f.login("Magos")
	if body := f.get("/drafts/new", c).Body.String(); !strings.Contains(body, `data-to="1.2"`) || strings.Contains(body, "Secreto") {
		t.Error("the form does not suggest exactly the published services")
	}
}

// ---------------------------------------------------------------- import

func TestImportIsIdempotentAndNeverPosts(t *testing.T) {
	f := newFixture(t, true)
	f.masto.timeline = fixturePosts(t)
	m := &mastodon{instance: f.masto.srv.URL, client: http.DefaultClient}
	var out bytes.Buffer
	if err := importMastodon(context.Background(), f.s.st, m, []string{"updates"}, true, &out); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.s.st.stats(context.Background(), f.s.now()); st.Rounds != 0 {
		t.Fatal("dry run wrote")
	}
	if err := importMastodon(context.Background(), f.s.st, m, []string{"updates"}, false, &out); err != nil {
		t.Fatal(err)
	}
	st, _ := f.s.st.stats(context.Background(), f.s.now())
	if st.Rounds != 35 {
		t.Fatalf("%d rounds imported", st.Rounds)
	}
	out.Reset()
	if err := importMastodon(context.Background(), f.s.st, m, []string{"updates"}, false, &out); err != nil {
		t.Fatal(err)
	}
	if st2, _ := f.s.st.stats(context.Background(), f.s.now()); st2.Rounds != 35 || !strings.Contains(out.String(), "0 posts added, 35 already in") {
		t.Fatalf("second import: %d rounds, %q", st2.Rounds, out.String())
	}
	if f.masto.postCount() != 0 {
		t.Fatal("the import posted")
	}
	// Lines that did not parse are shown, but make no app and no link.
	if w := f.get("/apps/vitrine-de-servidores-mcp"); w.Code != 404 || strings.Contains(f.get("/apps").Body.String(), "Vitrine de servidores") {
		t.Error("a raw line became an app")
	}
	if n, err := f.s.st.setSecurity(context.Background(), "2026-11-22-02", "psono-server", true); err != nil || n != 2 {
		t.Errorf("setSecurity: %d %v", n, err)
	}
	// Imported rounds are dated by their posts and link to them.
	body := f.get("/").Body.String()
	if !strings.Contains(body, "https://bolha.us/@atualizacoes/117661044170965781") {
		t.Error("home without the imported post link")
	}
}

// TestDraftsLinkSignedOut: the drafts link is in the header for everyone, so a person who
// publishes finds the way in; signed out it leads to the sign-in and back to /drafts.
func TestDraftsLinkSignedOut(t *testing.T) {
	f := newFixture(t, false)
	if body := f.get("/").Body.String(); !strings.Contains(body, `<a class="toggle" href="/drafts">`) {
		t.Fatal("no drafts link in the header for a signed-out visitor")
	}
	w := f.get("/drafts")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/login?next=/drafts" {
		t.Fatalf("signed-out /drafts: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// TestFormBodyLimit: every draft form's body is capped before the CSRF check reads it, discard
// included: a form past maxForm is refused and changes nothing; the same form, short, works.
func TestFormBodyLimit(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[2])
	c := f.login("Magos")
	_, csrf, cc := f.draftForm(d.ID, c)
	big := url.Values{"csrf": {csrf}, "pad": {strings.Repeat("x", maxForm)}}
	// no Sec-Fetch-Site: the CSRF check reads the token from the body
	if w := f.post("/drafts/"+d.ID+"/discard", big, "", c, cc); w.Code == 303 {
		t.Fatal("a discard past the body limit went through")
	}
	if rd, _ := f.s.st.get(context.Background(), d.ID); rd.Status != statusDraft {
		t.Fatalf("status after a refused discard: %s", rd.Status)
	}
	if w := f.post("/drafts/"+d.ID+"/discard", url.Values{"csrf": {csrf}}, "", c, cc); w.Code != 303 {
		t.Fatalf("discard: %d", w.Code)
	}
}

// TestFamily: the look follows REGISTRA_FAMILY (VISUAL.md): the accent and the "part of" link;
// any other family is refused, in the environment and in registra.yaml.
func TestFamily(t *testing.T) {
	for fam, link := range map[string]string{"bolha": "https://bolha.io", "gcn": "https://gutocarvalho.net"} {
		f := newFixture(t, false)
		f.s.cfg.family = fam
		body := f.get("/").Body.String()
		for _, want := range []string{`data-family="` + fam + `"`, `href="` + link + `"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: page lacks %q", fam, want)
			}
		}
	}
	if _, err := loadConfigFrom(func(k string) string { return map[string]string{"REGISTRA_FAMILY": "blue"}[k] }, false); err == nil {
		t.Error("REGISTRA_FAMILY=blue accepted")
	}
	if _, err := parseConfigFile([]byte("family: blue\n")); err == nil {
		t.Error("family: blue accepted in registra.yaml")
	}
}
