package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodYAML = `
base_url: https://registra.bolha.io
lang: en
family: gcn
feed_id_base: https://updates.bolha.io
link_domains: [bolha.us, gcn.sh]
sign_in:
  instance: https://bolha.us
  roles: [Fundador=admin, Magos=editor, Sábios, Protetores]
posting:
  instance: https://bolha.us
  visibility: unlisted
  tags: ["#bolhaverso", "#fediverso"]
  max_chars: 500
`

func TestConfigFileParse(t *testing.T) {
	f, err := parseConfigFile([]byte(goodYAML))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"REGISTRA_LANG": "en", "REGISTRA_FAMILY": "gcn", "REGISTRA_ROLES": "Fundador=admin,Magos=editor,Sábios,Protetores",
		"REGISTRA_POST_TAGS": "#bolhaverso #fediverso", "REGISTRA_MAX_CHARS": "500", "REGISTRA_POST_VISIBILITY": "unlisted",
		"REGISTRA_BASE_URL": "https://registra.bolha.io", "REGISTRA_INSTANCE": "https://bolha.us",
		"REGISTRA_LINK_DOMAINS": "bolha.us,gcn.sh"}
	for k, v := range want {
		if f[k] != v {
			t.Errorf("%s = %q, want %q", k, f[k], v)
		}
	}
	if len(f.keys()) != 11 {
		t.Errorf("keys: %v", f.keys())
	}
	// settings from the file only (decision 0010): a setting variable is never read, even for
	// a key the file leaves out; where the app runs and the secrets come from the environment
	env := map[string]string{"REGISTRA_LANG": "pt", "REGISTRA_FEED_ID_BASE": "https://elsewhere.example", "REGISTRA_LISTEN": ":9000", "REGISTRA_MASTODON_TOKEN": "tok"}
	delete(f, "REGISTRA_FEED_ID_BASE")
	c, err := loadConfigFrom(f.over(func(k string) string { return env[k] }), false)
	if err != nil || c.lang != "en" || c.feedIDBase != "" || c.listen != ":9000" || c.token != "tok" || c.maxChars != 500 || c.tags != "#bolhaverso #fediverso" ||
		strings.Join(c.links, ",") != "bolha.us,gcn.sh" {
		t.Errorf("over: %+v %v", c, err)
	}
	// empty file: nothing set
	if f, err := parseConfigFile([]byte("{}")); err != nil || len(f) != 0 {
		t.Errorf("{}: %v %v", f, err)
	}

	for doc, want := range map[string]string{
		"secret: abc":                      "secret",             // secrets are not settings: unknown key
		"posting:\n  token: abc":           "token",              //
		"lang: fr":                         "lang must be",       // the variables' checks, in the file's words
		"family: blue":                     "family must be",     //
		"posting:\n  visibility: everyone": "posting.visibility", //
		"posting:\n  max_chars: 10":        "posting.max_chars",  //
		"posting:\n  tags: [bolhaverso]":   "posting.tags",       //
		"posting:\n  tags: ['#a #b']":      "posting.tags",       //
		"sign_in:\n  roles: ['A,B']":       "sign_in.roles",      //
		"sign_in:\n  roles: [A=boss]":      "sign_in.roles",      //
		"sign_in:\n  instance: http://x":   "sign_in.instance",   //
		"base_url: ftp://x":                "base_url",           //
		"link_domains: ['a.org, b.org']":   "link_domains",       //
		"link_domains: [https://a.org]":    "link_domains",       //
		"lang: '  '":                       "lang: empty",        //
		"trusted_proxies: ['a, b']":        "trusted_proxies",    //
		"trusted_proxies: [nonsense]":      "trusted_proxies",    //
		"sign_in:\n  client_id: ''":        "sign_in.client_id",  //
		"sign_in:\n  client_secret: abc":   "client_secret",      // the secret stays in REGISTRA_CLIENT_SECRET
		"instance_name: ' '":               "instance_name",      //
		"lang: pt\n---\nlang: en":          "more than one",      //
	} {
		_, err := parseConfigFile([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", doc, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "abc") {
			t.Errorf("%q: the error shows the value: %v", doc, err)
		}
	}
}

// TestConfigFileReload: the posting settings change at once, the rest waits for a restart, a
// bad file keeps the last good one, and a restart with a bad file starts on that one.
func TestConfigFileReload(t *testing.T) {
	f := newFixture(t, true)
	path := filepath.Join(t.TempDir(), "registra.yaml")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path+".tmp", []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
	}
	write("posting:\n  tags: ['#bolhaverso']\n  max_chars: 2400\n")
	t.Setenv("REGISTRA_CONFIG", path)
	configSettle = -1
	t.Cleanup(func() { configSettle = 0 })
	cf, err := openConfigFile(f.s.st)
	if err != nil {
		t.Fatal(err)
	}
	f.s.file = cf
	cfg := func() map[string]any {
		t.Helper()
		w := f.get("/api/v1/config")
		if w.Code != 200 {
			t.Fatalf("config: %d", w.Code)
		}
		return decode(t, w.Body.Bytes())
	}
	got := cfg()
	file := got["file"].(map[string]any)
	if file["refused"] != false || len(file["sets"].([]any)) != 2 || len(file["restart_pending"].([]any)) != 0 {
		t.Errorf("config at start: %v", got)
	}

	write("lang: en\nposting:\n  visibility: unlisted\n  tags: ['#bolha', '#teste']\n  max_chars: 600\n")
	if changed, err := cf.rl.Check(); !changed || err != nil {
		t.Fatalf("check: %v %v", changed, err)
	}
	nf, _ := cf.rl.Current()
	f.s.applyConfig(nf)
	if p := f.s.posting(); p.visibility != "unlisted" || p.tags != "#bolha #teste" || p.maxChars != 600 {
		t.Errorf("live settings: %+v", p)
	}
	got = cfg()
	posting := got["settings"].(map[string]any)["posting"].(map[string]any)
	if posting["max_chars"] != float64(600) || posting["visibility"] != "unlisted" {
		t.Errorf("config posting: %v", posting)
	}
	if p := got["file"].(map[string]any)["restart_pending"].([]any); len(p) != 1 || p[0] != "lang" {
		t.Errorf("restart pending: %v", p)
	}
	if got["settings"].(map[string]any)["lang"] != "pt" {
		t.Error("lang changed without a restart")
	}
	// the new tags are in the next draft's preview
	w := f.do("POST", "/api/v1/drafts", strings.NewReader(`{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"1","to":"2"}]}`),
		map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + f.token()})
	if p, _ := decode(t, w.Body.Bytes())["preview"].(string); !strings.HasSuffix(p, "#bolha #teste") {
		t.Errorf("preview after reload: %q", p)
	}

	// a bad file: refused, the last good one stays
	write("lang: fr\n")
	if changed, err := cf.rl.Check(); changed || err == nil {
		t.Fatalf("bad file: %v %v", changed, err)
	}
	if p := f.s.posting(); p.maxChars != 600 {
		t.Error("a refused file changed the settings")
	}
	if file := cfg()["file"].(map[string]any); file["refused"] != true || file["refused_at"] == nil {
		t.Errorf("refused not shown: %v", file)
	}
	if b := f.get("/api/v1/config").Body.String(); strings.Contains(b, "must be") || strings.Contains(b, `"fr"`) {
		t.Error("/config shows the refusal's detail")
	}
	// a restart with the bad file starts on the last good copy
	cf2, err := openConfigFile(f.s.st)
	if err != nil {
		t.Fatalf("restart with a bad file: %v", err)
	}
	if s, st := cf2.rl.Current(); !st.FromLastGood || s["REGISTRA_MAX_CHARS"] != "600" {
		t.Errorf("last good: %v %+v", s, st)
	}
	// without a file, /config says so
	f.s.file = &configFile{}
	if got := cfg(); got["file"] != nil {
		t.Errorf("no file: %v", got["file"])
	}
}

// TestConfigFile: config.example.yaml, the file the README points to, is a valid registra.yaml
// for the real parser, and its sign-in and posting keys say what they say.
func TestConfigFile(t *testing.T) {
	example, err := os.ReadFile("config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseConfigFile(example)
	if err != nil {
		t.Fatalf("config.example.yaml: %v", err)
	}
	for k, v := range map[string]string{"REGISTRA_FAMILY": "gcn", "REGISTRA_INSTANCE": "https://bolha.us", "REGISTRA_POST_TAGS": "#bolhaverso"} {
		if f[k] != v {
			t.Errorf("%s = %q, want %q", k, f[k], v)
		}
	}
	// settings from the file, secrets from the environment (decision 0010)
	get := f.over(func(k string) string {
		return map[string]string{"REGISTRA_FAMILY": "bolha", "REGISTRA_MASTODON_TOKEN": "tok"}[k]
	})
	if get("REGISTRA_FAMILY") != "gcn" || get("REGISTRA_MASTODON_TOKEN") != "tok" {
		t.Errorf("over the env: family %q, token kept %v", get("REGISTRA_FAMILY"), get("REGISTRA_MASTODON_TOKEN") == "tok")
	}
}

// TestAuthExample: auth.example.yaml, named by the example's commented providers_file, loads
// with the variables panel.env.example lists, and names none of the old UPDATES_* ones.
func TestAuthExample(t *testing.T) {
	path, err := filepath.Abs("auth.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseConfigFile([]byte("base_url: https://registra.example\nsign_in:\n  providers_file: " + path + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"REGISTRA_SECRET": strings.Repeat("s", 32), "REGISTRA_DATA_DIR": t.TempDir(),
		"REGISTRA_CLIENT_ID": "id", "REGISTRA_CLIENT_SECRET": "secret", "REGISTRA_LOGIN_CLIENT_ID": "id", "REGISTRA_LOGIN_CLIENT_SECRET": "secret"}
	if err := checkEnv(f, func(k string) (string, bool) { v, ok := env[k]; return v, ok }); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfigFrom(f.over(func(k string) string { return env[k] }), true)
	if err != nil {
		t.Fatal(fileError(err))
	}
	if len(c.auth.Providers) != 2 || c.auth.App != "updates" {
		t.Fatalf("providers %d, app %q", len(c.auth.Providers), c.auth.App)
	}
	example, err := os.ReadFile("config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(example), "# providers_file: /config/auth.yaml") {
		t.Error("config.example.yaml no longer points at /config/auth.yaml")
	}
}
