package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// idSecret is TestProductionIdentity's session secret.
var idSecret = strings.Repeat("s", 40)

// TestProductionIdentity: registra.bolha.io as infra-config's registra/setup.sh runs it
// (registra.env and db.env, registra.yaml and auth.yaml mounted at /config), built the way main
// builds it. What existing sessions, draft tokens and data depend on is pinned as literals: the
// cookie names and how the session cookie is signed (goweb's App, "updates"), the draft tokens'
// prefix and file, the sessions file, the provider ids, the language cookie, the default SQLite
// name, the tables and migrations. registra has no local accounts (TestNoLocalAccounts), so no
// AUTH_KEY and no TOTP sealing key to pin.
//
// The variables are named through envPrefix only, so this file is the same before and after the
// prefix's rename (decision 0011): keep it byte for byte. If it fails, an identity moved and
// production loses its sessions, tokens or data.
func TestProductionIdentity(t *testing.T) {
	configSettle = -1
	dir := t.TempDir()
	conf := filepath.Join(dir, "config")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	authYAML := writeFile(t, conf, "auth.yaml", `auth:
  providers:
    - id: mastodon
      type: mastodon
      label: bolha.us
      instance: https://bolha.us
      client_id_env: `+envPrefix+`CLIENT_ID
      client_secret_env: `+envPrefix+`CLIENT_SECRET
      roles: {Fundador: admin, Magos: editor, Sábios: viewer, Protetores: viewer}
    - id: vigia
      type: oidc
      label: Vigia
      issuer: https://central.vigia.one
      client_id_env: `+envPrefix+`LOGIN_CLIENT_ID
      client_secret_env: `+envPrefix+`LOGIN_CLIENT_SECRET
      scopes: [openid, profile, email]
      roles_claim: "urn:zitadel:iam:org:project:404566475311939586:roles"
      roles_org: "404566475563597826"
      roles: {owner: admin, admin: admin, editor: editor, viewer: viewer}
      end_session: true
`)
	yamlPath := writeFile(t, conf, "registra.yaml", `base_url: https://registra.bolha.io
lang: pt
family: gcn
feed_id_base: https://updates.bolha.io
link_domains: [bolha.us, bolha.io, gcn.sh]
trusted_proxies: [172.31.252.0/24]
sign_in:
  providers_file: `+authYAML+`
posting:
  instance: https://bolha.us
  visibility: public
  tags: ["#bolhaverso"]
  max_chars: 2400
`)
	data := filepath.Join(dir, "data") // the volume at /data
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"LISTEN": ":8080", "DATA_DIR": data, "CONFIG": yamlPath, "DB": testDB(t, dir),
		"SECRET": idSecret, "CLIENT_ID": "client-id", "CLIENT_SECRET": "client-secret", "MASTODON_TOKEN": "masto-token",
		"LOGIN_CLIENT_ID": "404946386711281668", "LOGIN_CLIENT_SECRET": "login-secret",
	} {
		t.Setenv(envPrefix+k, v)
	}

	// main's start, step by step
	st, err := openStore(dbTarget(os.Getenv))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cf, err := openConfigFile(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkEnv(cf.settings(), os.LookupEnv); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(cf.settings().over(os.Getenv), true)
	if err != nil {
		t.Fatal(fileError(err))
	}
	tmpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	s, err := newServer(cfg, st, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	h := s.routes()

	// sign-in: goweb's App names the cookies and is mixed into their signature
	if cfg.auth.App != "updates" {
		t.Fatalf("auth App %q, want updates (cookies __Host-updates*)", cfg.auth.App)
	}
	if !slices.Equal(cfg.auth.Secret, []byte(idSecret)) || cfg.auth.SessionTTL != 4*time.Hour {
		t.Fatal("session secret or TTL differs")
	}
	if cfg.auth.SessionsFile != filepath.Join(data, "sessions.json") {
		t.Fatalf("sessions file %q", cfg.auth.SessionsFile)
	}
	if ids := providerIDs(cfg); !slices.Equal(ids, []string{"mastodon", "mastodon", "vigia"}) { // Provider is Providers[0]
		t.Fatalf("provider ids %v", ids)
	}
	if m, ok := cfg.auth.Providers[0].(*auth.Mastodon); !ok || m.ClientID != "client-id" || m.ClientSecret != "client-secret" {
		t.Fatal("the bolha.us app's id and secret")
	}
	if o, ok := cfg.auth.Providers[1].(*auth.OIDC); !ok || o.ClientID != "404946386711281668" || o.ClientSecret != "login-secret" {
		t.Fatal("the vigia app's id and secret")
	}

	// the cookies the sign-in sets
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "https://registra.bolha.io/login?provider=mastodon&next=/drafts", nil))
	if c := cookieNamed(w, "__Host-updates-state"); c == nil {
		t.Fatalf("state cookie: %v", w.Header().Values("Set-Cookie"))
	}

	// a session cookie signed the way production's are (HMAC-SHA256 of the secret over
	// "goweb/updates/session\x00" + payload) opens the draft pages, for both providers
	now := time.Now()
	session := func(provider, kind, role string) *http.Cookie {
		raw, err := json.Marshal(map[string]any{"a": "109", "rs": []string{role}, "n": "ana", "p": provider, "k": kind,
			"e": now.Add(time.Hour), "i": "identity-" + provider, "t": now.UnixMilli()})
		if err != nil {
			t.Fatal(err)
		}
		payload := base64.RawURLEncoding.EncodeToString(raw)
		m := hmac.New(sha256.New, []byte(idSecret))
		m.Write([]byte("goweb/updates/session\x00" + payload))
		return &http.Cookie{Name: "__Host-updates", Value: payload + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))}
	}
	get := func(path string, cs ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://registra.bolha.io"+path, nil)
		for _, c := range cs {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, c := range []*http.Cookie{session("mastodon", "mastodon", "Fundador"), session("vigia", "oidc", "admin")} {
		if w := get("/drafts", c); w.Code != 200 {
			t.Fatalf("a production session cookie was refused: %d %q", w.Code, w.Header().Get("Location"))
		}
	}

	// draft tokens: prefix updates_, in draft-tokens.json in the data directory
	if s.tokens.Prefix != "updates" || s.tokens.Path != filepath.Join(data, "draft-tokens.json") {
		t.Fatalf("draft tokens %q %q", s.tokens.Prefix, s.tokens.Path)
	}
	tok, _, err := s.tokens.Create("claude", "identity", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok, "updates_") {
		t.Fatalf("token %q... does not start with updates_", tok[:8])
	}
	r := httptest.NewRequest("POST", "https://registra.bolha.io/api/v1/drafts", strings.NewReader(
		`{"items":[{"app":"identity","name":"Identity","family":"gcn","from":"1.0.0","to":"1.0.1"}]}`))
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("draft by token: %d %s", w.Code, w.Body.String())
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil || made.ID == "" {
		t.Fatalf("draft id: %v %s", err, w.Body.String())
	}
	// the draft page sets the CSRF cookie
	if w := get("/drafts/"+made.ID, session("mastodon", "mastodon", "Fundador")); w.Code != 200 || cookieNamed(w, "__Host-updates-csrf") == nil {
		t.Fatalf("draft page: %d %v", w.Code, w.Header().Values("Set-Cookie"))
	}

	// the language cookie
	if langCookie != "updates-lang" {
		t.Fatalf("language cookie %q", langCookie)
	}

	// the database: updates.db in the data directory when no DSN is given; the tables and the
	// PostgreSQL migrations
	if got := dbTarget(func(k string) string { return map[string]string{envPrefix + "DATA_DIR": "/data"}[k] }); got != "/data/updates.db" {
		t.Fatalf("default database %q", got)
	}
	if pgSchema[0].Name != "registra-1" {
		t.Fatalf("first migration %q", pgSchema[0].Name)
	}
	tables := map[string]bool{}
	q := `SELECT name FROM sqlite_master WHERE type = 'table'`
	if st.pg {
		q = `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema()`
	}
	rows, err := st.db.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables[n] = true
	}
	rows.Close()
	for _, n := range []string{"rounds", "items", "confkit_last_good"} {
		if !tables[n] {
			t.Errorf("table %s missing (have %v)", n, tables)
		}
	}
	if st.pg {
		var names []string
		rows, err := st.db.QueryContext(t.Context(), `SELECT name FROM schema_migrations ORDER BY name`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			names = append(names, n)
		}
		rows.Close()
		for _, n := range []string{"registra-1", "goweb-confkit-1"} {
			if !slices.Contains(names, n) {
				t.Errorf("migration %s missing (have %s)", n, fmt.Sprint(names))
			}
		}
	}
}
