package main

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// loadWith loads the server's settings the way main does: registra.yaml (doc) for the
// settings, env for the rest, the environment checked first.
func loadWith(t *testing.T, doc string, env map[string]string) (config, error) {
	t.Helper()
	f, err := parseConfigFile([]byte(doc))
	if err != nil {
		t.Fatalf("registra.yaml: %v", err)
	}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	if err := checkEnv(f, lookup); err != nil {
		return config{}, err
	}
	c, err := loadConfigFrom(f.over(func(k string) string { return env[k] }), true)
	return c, fileError(err)
}

func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func providerIDs(c config) []string {
	var ids []string
	for _, p := range append([]auth.Provider{c.auth.Provider}, c.auth.Providers...) {
		switch p := p.(type) {
		case *auth.Mastodon:
			ids = append(ids, cmp.Or(p.ID, "mastodon")) // empty ID = the kind
		case *auth.OIDC:
			ids = append(ids, cmp.Or(p.ID, "oidc"))
		}
	}
	return ids
}

// TestNoLocalAccounts: registra signs in through Mastodon or OIDC. goweb's local accounts,
// asked for by a local provider in the providers file, are refused when the server loads its
// settings: registra has no way to create those users and nothing that would end their tokens.
func TestNoLocalAccounts(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"UPDATES_SECRET": strings.Repeat("s", 32), "UPDATES_AUTH_KEY": strings.Repeat("k", 32),
		"UPDATES_DATA_DIR": dir, "UPDATES_CLIENT_SECRET": "secret", "REGISTRA_TEST_ID": "id", "REGISTRA_TEST_SECRET": "secret"}
	single := "base_url: https://registra.test\nsign_in:\n  instance: https://bolha.example\n  client_id: id\n  roles: [Magos=editor]\n"
	if _, err := loadWith(t, single, env); err != nil {
		t.Fatalf("mastodon sign-in refused: %v", err)
	}
	mastodon := `    - id: bolha
      type: mastodon
      instance: https://bolha.example
      client_id_env: REGISTRA_TEST_ID
      client_secret_env: REGISTRA_TEST_SECRET
      roles: {Magos: editor}
`
	withFile := func(name, body string) string {
		return "base_url: https://registra.test\nsign_in:\n  providers_file: " + writeFile(t, dir, name, body) + "\n"
	}
	if _, err := loadWith(t, withFile("mastodon.yaml", "auth:\n  providers:\n"+mastodon), env); err != nil {
		t.Fatalf("providers_file with mastodon refused: %v", err)
	}
	_, err := loadWith(t, withFile("local.yaml", "auth:\n  providers:\n    - id: local\n      type: local\n"+mastodon), env)
	if err == nil || !strings.Contains(err.Error(), "not supported") || !strings.Contains(err.Error(), "sign_in.providers_file") {
		t.Fatalf("providers_file with a local provider: %v", err)
	}
}

// TestProductionSettings: registra.bolha.io as infra-config's setup.sh runs it after 0.12.0:
// its env (step 5) without UPDATES_TRUSTED_PROXIES and UPDATES_AUTH_CONFIG, its registra.yaml
// with the keys that replace them, and its auth.yaml verbatim. The provider ids stay mastodon
// and vigia (the owners of sessions and tokens), and UPDATES_CLIENT_ID stays in the
// environment because auth.yaml names it.
func TestProductionSettings(t *testing.T) {
	dir := t.TempDir()
	authYAML := writeFile(t, dir, "auth.yaml", `auth:
  providers:
    - id: mastodon
      type: mastodon
      label: bolha.us
      instance: https://bolha.us
      client_id_env: UPDATES_CLIENT_ID
      client_secret_env: UPDATES_CLIENT_SECRET
      roles: {Fundador: admin, Magos: editor, Sábios: viewer, Protetores: viewer}
    - id: vigia
      type: oidc
      label: Vigia
      issuer: https://central.vigia.one
      client_id_env: UPDATES_LOGIN_CLIENT_ID
      client_secret_env: UPDATES_LOGIN_CLIENT_SECRET
      scopes: [openid, profile, email]
      roles_claim: "urn:zitadel:iam:org:project:404566475311939586:roles"
      roles_org: "404566475563597826"
      roles: {owner: admin, admin: admin, editor: editor, viewer: viewer}
      end_session: true
`)
	doc := `base_url: https://registra.bolha.io
lang: pt
family: gcn
feed_id_base: https://updates.bolha.io
link_domains: [bolha.us, bolha.io, gcn.sh]
trusted_proxies: [172.31.252.0/24]
sign_in:
  instance: https://bolha.us
  roles: [Fundador=admin, Magos=editor, Sábios, Protetores]
  providers_file: ` + authYAML + `
posting:
  instance: https://bolha.us
  visibility: public
  tags: ["#bolhaverso"]
  max_chars: 2400
`
	// (production's vigia_central block is report.go's: TestReportSettings; this test must
	// build without it, TestBuildsWithoutReport)
	env := map[string]string{
		"UPDATES_LISTEN": ":8080", "UPDATES_DATA_DIR": dir, "UPDATES_CONFIG": "/config/registra.yaml",
		"UPDATES_SECRET": strings.Repeat("s", 32), "UPDATES_CLIENT_ID": "client-id-value", "UPDATES_CLIENT_SECRET": "client-secret-value",
		"UPDATES_MASTODON_TOKEN": "masto-token-value", "VIGIA_CENTRAL_TOKEN": "central-token-value",
		"UPDATES_LOGIN_CLIENT_ID": "404946386711281668", "UPDATES_LOGIN_CLIENT_SECRET": "login-secret-value",
		"UPDATES_DB": "postgres://registra:pw@pg-kuma:5432/registra?sslmode=disable",
	}
	c, err := loadWith(t, doc, env)
	if err != nil {
		t.Fatalf("production settings refused: %v", err)
	}
	if ids := providerIDs(c); !slices.Equal(ids, []string{"mastodon", "mastodon", "vigia"}) { // Provider is Providers[0]
		t.Errorf("provider ids: %v", ids)
	}
	if m, ok := c.auth.Providers[0].(*auth.Mastodon); !ok || m.ClientID != "client-id-value" {
		t.Errorf("the bolha.us app's id did not come from UPDATES_CLIENT_ID")
	}
	if len(c.proxies) != 1 || c.proxies[0].String() != "172.31.252.0/24" {
		t.Errorf("proxies: %v", c.proxies)
	}
	if c.baseURL != "https://registra.bolha.io" || c.family != "gcn" || c.token != "masto-token-value" {
		t.Errorf("settings: base %q family %q", c.baseURL, c.family)
	}

	// today's env, before the change: the two former settings refuse the start, by name and key
	old := map[string]string{"UPDATES_TRUSTED_PROXIES": "172.31.252.0/24", "UPDATES_AUTH_CONFIG": "/config/auth.yaml"}
	for k, v := range old {
		env[k] = v
	}
	_, err = loadWith(t, doc, env)
	if err == nil || !strings.Contains(err.Error(), "UPDATES_TRUSTED_PROXIES -> trusted_proxies") ||
		!strings.Contains(err.Error(), "UPDATES_AUTH_CONFIG -> sign_in.providers_file") || strings.Contains(err.Error(), "172.31") {
		t.Fatalf("old env: %v", err)
	}

	// the single-provider way (no providers file): the id is still mastodon, the app's id comes
	// from sign_in.client_id, and UPDATES_CLIENT_ID in the environment is refused
	for k := range old {
		delete(env, k)
	}
	single := strings.Replace(doc, "  providers_file: "+authYAML+"\n", "  client_id: from-the-file\n", 1)
	if _, err := loadWith(t, single, env); err == nil || !strings.Contains(err.Error(), "UPDATES_CLIENT_ID -> sign_in.client_id") || strings.Contains(err.Error(), "client-id-value") {
		t.Fatalf("UPDATES_CLIENT_ID without a providers file naming it: %v", err)
	}
	delete(env, "UPDATES_CLIENT_ID")
	c, err = loadWith(t, single, env)
	if err != nil {
		t.Fatal(err)
	}
	if ids := providerIDs(c); !slices.Equal(ids, []string{"mastodon"}) {
		t.Errorf("single provider ids: %v", ids)
	}
	if m, ok := c.auth.Provider.(*auth.Mastodon); !ok || m.ClientID != "from-the-file" {
		t.Errorf("single provider client id not from sign_in.client_id")
	}
}

// TestEnvRefusesFormerSettings: every former setting variable, set in the environment, refuses
// the start, naming the variable and its key and never the value; empty counts as unset;
// where the app runs, the secrets and *_env-named variables are fine.
func TestEnvRefusesFormerSettings(t *testing.T) {
	const value = "value-that-must-not-show"
	for _, k := range fileKeys {
		err := checkEnv(fileSettings{}, func(n string) (string, bool) { return map[string]string{k.env: value}[n], n == k.env })
		if err == nil || !strings.Contains(err.Error(), k.env+" -> "+k.key) || strings.Contains(err.Error(), value) {
			t.Errorf("%s: %v", k.env, err)
		}
	}
	for _, name := range noFileKey {
		err := checkEnv(fileSettings{}, func(n string) (string, bool) { return value, n == name })
		if err == nil || !strings.Contains(err.Error(), name+" -> the providers file") || strings.Contains(err.Error(), value) {
			t.Errorf("%s: %v", name, err)
		}
	}
	fine := map[string]string{"UPDATES_LISTEN": ":8080", "UPDATES_DATA_DIR": "/data", "UPDATES_DB": "x", "UPDATES_CONFIG": "/c",
		"UPDATES_SECRET": value, "UPDATES_CLIENT_SECRET": value, "UPDATES_MASTODON_TOKEN": value, "UPDATES_AUTH_KEY": value,
		"UPDATES_LANG": "  ", "MY_TOKEN": value}
	f := fileSettings{"UPDATES_VIGIA_CENTRAL_TOKEN_ENV": "MY_TOKEN"}
	if err := checkEnv(f, func(n string) (string, bool) { v, ok := fine[n]; return v, ok }); err != nil {
		t.Errorf("allowed environment refused: %v", err)
	}
	// a *_env key can't bring a setting back from the environment
	f = fileSettings{"UPDATES_VIGIA_CENTRAL_TOKEN_ENV": "UPDATES_BASE_URL"}
	if f.over(func(string) string { return "https://env.example" })("UPDATES_BASE_URL") != "" {
		t.Error("token_env naming a setting read it from the environment")
	}
}

// TestEnvProvidersFileMissing: a providers_file that can't be read is the reason given, not
// the variables it would have named.
func TestEnvProvidersFileMissing(t *testing.T) {
	f := fileSettings{"UPDATES_AUTH_CONFIG": filepath.Join(t.TempDir(), "gone.yaml")}
	err := checkEnv(f, func(n string) (string, bool) { return "client-id-value", n == "UPDATES_CLIENT_ID" })
	if err == nil || !strings.Contains(err.Error(), "sign_in.providers_file: cannot read") || strings.Contains(err.Error(), "client-id-value") {
		t.Fatalf("missing providers file: %v", err)
	}
}

// TestCommandsRefuseFormerSettings: the one-off commands check the environment too.
func TestCommandsRefuseFormerSettings(t *testing.T) {
	t.Setenv("UPDATES_CONFIG", "")
	t.Setenv("UPDATES_DATA_DIR", t.TempDir())
	t.Setenv("UPDATES_ROLES", "Owner=admin")
	var out strings.Builder
	err := runCommand([]string{"token", "list"}, &out)
	if err == nil || !strings.Contains(err.Error(), "UPDATES_ROLES -> sign_in.roles") || strings.Contains(err.Error(), "Owner=admin") {
		t.Fatalf("token list with UPDATES_ROLES set: %v", err)
	}
}
