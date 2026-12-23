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
	env := map[string]string{"REGISTRA_SECRET": strings.Repeat("s", 32), "REGISTRA_AUTH_KEY": strings.Repeat("k", 32),
		"REGISTRA_DATA_DIR": dir, "REGISTRA_CLIENT_SECRET": "secret", "REGISTRA_TEST_ID": "id", "REGISTRA_TEST_SECRET": "secret"}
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
// its env (step 5) without REGISTRA_TRUSTED_PROXIES and REGISTRA_AUTH_CONFIG, its registra.yaml
// with the keys that replace them, and its auth.yaml verbatim. The provider ids stay mastodon
// and vigia (the owners of sessions and tokens), and REGISTRA_CLIENT_ID stays in the
// environment because auth.yaml names it.
func TestProductionSettings(t *testing.T) {
	dir := t.TempDir()
	authYAML := writeFile(t, dir, "auth.yaml", `auth:
  providers:
    - id: mastodon
      type: mastodon
      label: bolha.us
      instance: https://bolha.us
      client_id_env: REGISTRA_CLIENT_ID
      client_secret_env: REGISTRA_CLIENT_SECRET
      roles: {Fundador: admin, Magos: editor, Sábios: viewer, Protetores: viewer}
    - id: vigia
      type: oidc
      label: Vigia
      issuer: https://central.vigia.one
      client_id_env: REGISTRA_LOGIN_CLIENT_ID
      client_secret_env: REGISTRA_LOGIN_CLIENT_SECRET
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
		"REGISTRA_LISTEN": ":8080", "REGISTRA_DATA_DIR": dir, "REGISTRA_CONFIG": "/config/registra.yaml",
		"REGISTRA_SECRET": strings.Repeat("s", 32), "REGISTRA_CLIENT_ID": "client-id-value", "REGISTRA_CLIENT_SECRET": "client-secret-value",
		"REGISTRA_MASTODON_TOKEN": "masto-token-value", "VIGIA_CENTRAL_TOKEN": "central-token-value",
		"REGISTRA_LOGIN_CLIENT_ID": "404946386711281668", "REGISTRA_LOGIN_CLIENT_SECRET": "login-secret-value",
		"REGISTRA_DB": "postgres://registra:pw@pg-kuma:5432/registra?sslmode=disable",
	}
	c, err := loadWith(t, doc, env)
	if err != nil {
		t.Fatalf("production settings refused: %v", err)
	}
	if ids := providerIDs(c); !slices.Equal(ids, []string{"mastodon", "mastodon", "vigia"}) { // Provider is Providers[0]
		t.Errorf("provider ids: %v", ids)
	}
	if m, ok := c.auth.Providers[0].(*auth.Mastodon); !ok || m.ClientID != "client-id-value" {
		t.Errorf("the bolha.us app's id did not come from REGISTRA_CLIENT_ID")
	}
	if len(c.proxies) != 1 || c.proxies[0].String() != "172.31.252.0/24" {
		t.Errorf("proxies: %v", c.proxies)
	}
	if c.baseURL != "https://registra.bolha.io" || c.family != "gcn" || c.token != "masto-token-value" {
		t.Errorf("settings: base %q family %q", c.baseURL, c.family)
	}

	// today's env, before the change: the two former settings refuse the start, by name and key
	old := map[string]string{"REGISTRA_TRUSTED_PROXIES": "172.31.252.0/24", "REGISTRA_AUTH_CONFIG": "/config/auth.yaml"}
	for k, v := range old {
		env[k] = v
	}
	_, err = loadWith(t, doc, env)
	if err == nil || !strings.Contains(err.Error(), "REGISTRA_TRUSTED_PROXIES -> trusted_proxies") ||
		!strings.Contains(err.Error(), "REGISTRA_AUTH_CONFIG -> sign_in.providers_file") || strings.Contains(err.Error(), "172.31") {
		t.Fatalf("old env: %v", err)
	}

	// the single-provider way (no providers file): the id is still mastodon, the app's id comes
	// from sign_in.client_id, and REGISTRA_CLIENT_ID in the environment is refused
	for k := range old {
		delete(env, k)
	}
	single := strings.Replace(doc, "  providers_file: "+authYAML+"\n", "  client_id: from-the-file\n", 1)
	if _, err := loadWith(t, single, env); err == nil || !strings.Contains(err.Error(), "REGISTRA_CLIENT_ID -> sign_in.client_id") || strings.Contains(err.Error(), "client-id-value") {
		t.Fatalf("REGISTRA_CLIENT_ID without a providers file naming it: %v", err)
	}
	delete(env, "REGISTRA_CLIENT_ID")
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
	fine := map[string]string{"REGISTRA_LISTEN": ":8080", "REGISTRA_DATA_DIR": "/data", "REGISTRA_DB": "x", "REGISTRA_AUTH_DB": "x", "REGISTRA_CONFIG": "/c",
		"REGISTRA_SECRET": value, "REGISTRA_CLIENT_SECRET": value, "REGISTRA_MASTODON_TOKEN": value, "REGISTRA_AUTH_KEY": value,
		"REGISTRA_LANG": "  ", "MY_TOKEN": value}
	f := fileSettings{"REGISTRA_VIGIA_CENTRAL_TOKEN_ENV": "MY_TOKEN"}
	if err := checkEnv(f, func(n string) (string, bool) { v, ok := fine[n]; return v, ok }); err != nil {
		t.Errorf("allowed environment refused: %v", err)
	}
	// a *_env key can't bring a setting back from the environment
	f = fileSettings{"REGISTRA_VIGIA_CENTRAL_TOKEN_ENV": "REGISTRA_BASE_URL"}
	if f.over(func(string) string { return "https://env.example" })("REGISTRA_BASE_URL") != "" {
		t.Error("token_env naming a setting read it from the environment")
	}
}

// TestEnvProvidersFileMissing: a providers_file that can't be read is the reason given, not
// the variables it would have named.
func TestEnvProvidersFileMissing(t *testing.T) {
	f := fileSettings{"REGISTRA_AUTH_CONFIG": filepath.Join(t.TempDir(), "gone.yaml")}
	err := checkEnv(f, func(n string) (string, bool) { return "client-id-value", n == "REGISTRA_CLIENT_ID" })
	if err == nil || !strings.Contains(err.Error(), "sign_in.providers_file: cannot read") || strings.Contains(err.Error(), "client-id-value") {
		t.Fatalf("missing providers file: %v", err)
	}
}

// TestCommandsRefuseFormerSettings: the one-off commands check the environment too.
func TestCommandsRefuseFormerSettings(t *testing.T) {
	t.Setenv("REGISTRA_CONFIG", "")
	t.Setenv("REGISTRA_DATA_DIR", t.TempDir())
	t.Setenv("REGISTRA_ROLES", "Owner=admin")
	var out strings.Builder
	err := runCommand([]string{"token", "list"}, &out)
	if err == nil || !strings.Contains(err.Error(), "REGISTRA_ROLES -> sign_in.roles") || strings.Contains(err.Error(), "Owner=admin") {
		t.Fatalf("token list with REGISTRA_ROLES set: %v", err)
	}
}

// TestOldNamesRefused: 1.0.0 renamed the prefix UPDATES_ to REGISTRA_ (decision 0011). Each
// UPDATES_* variable production set refuses the start with its new name (a former setting
// with its key), never its value; an empty one counts as unset; a *_env key naming an
// UPDATES_* variable is refused too; the server and the commands both check.
func TestOldNamesRefused(t *testing.T) {
	const value = "value-that-must-not-show"
	want := map[string]string{
		"UPDATES_LISTEN": "rename it to REGISTRA_LISTEN", "UPDATES_DATA_DIR": "rename it to REGISTRA_DATA_DIR",
		"UPDATES_CONFIG": "rename it to REGISTRA_CONFIG", "UPDATES_DB": "rename it to REGISTRA_DB",
		"UPDATES_SECRET": "rename it to REGISTRA_SECRET", "UPDATES_CLIENT_ID": "rename it to REGISTRA_CLIENT_ID",
		"UPDATES_CLIENT_SECRET": "rename it to REGISTRA_CLIENT_SECRET", "UPDATES_MASTODON_TOKEN": "rename it to REGISTRA_MASTODON_TOKEN",
		"UPDATES_LOGIN_CLIENT_ID": "rename it to REGISTRA_LOGIN_CLIENT_ID", "UPDATES_LOGIN_CLIENT_SECRET": "rename it to REGISTRA_LOGIN_CLIENT_SECRET",
		"UPDATES_BASE_URL": "set base_url in registra.yaml", "UPDATES_AUTH_CONFIG": "set sign_in.providers_file in registra.yaml",
		"UPDATES_OIDC_ISSUER": "say it in the providers file",
	}
	var environ []string
	for name := range want {
		environ = append(environ, name+"="+value)
	}
	environ = append(environ, "UPDATES_LANG=", "REGISTRA_SECRET="+value, "VIGIA_CENTRAL_TOKEN="+value, "HOME=/x")
	err := checkOldNames(environ)
	if err == nil || strings.Contains(err.Error(), value) || strings.Contains(err.Error(), "UPDATES_LANG") {
		t.Fatalf("old names: %v", err)
	}
	for name, msg := range want {
		if !strings.Contains(err.Error(), name+" is no longer read: "+msg) {
			t.Errorf("%s: want %q in %v", name, msg, err)
		}
	}
	if err := checkOldNames([]string{"REGISTRA_SECRET=" + value, "VIGIA_CENTRAL_TOKEN=" + value, "UPDATES_X="}); err != nil {
		t.Errorf("new names refused: %v", err)
	}

	// a providers file still naming UPDATES_* variables (production's auth.yaml before 1.0.0)
	dir := t.TempDir()
	p := writeFile(t, dir, "auth.yaml", `auth:
  providers:
    - id: mastodon
      type: mastodon
      instance: https://bolha.example
      client_id_env: UPDATES_CLIENT_ID
      client_secret_env: UPDATES_CLIENT_SECRET
      roles: {Magos: editor}
`)
	err = checkEnv(fileSettings{"REGISTRA_AUTH_CONFIG": p}, func(string) (string, bool) { return "", false })
	if err == nil || !strings.Contains(err.Error(), "sign_in.providers_file: provider mastodon client_id_env names UPDATES_CLIENT_ID, which is no longer read: rename it to REGISTRA_CLIENT_ID") ||
		!strings.Contains(err.Error(), "client_secret_env names UPDATES_CLIENT_SECRET") {
		t.Fatalf("providers file with old names: %v", err)
	}

	// the commands
	t.Setenv("REGISTRA_CONFIG", "")
	t.Setenv("UPDATES_SECRET", value)
	var out strings.Builder
	if err := runCommand([]string{"token", "list"}, &out); err == nil || !strings.Contains(err.Error(), "UPDATES_SECRET is no longer read: rename it to REGISTRA_SECRET") || strings.Contains(err.Error(), value) {
		t.Fatalf("token list with UPDATES_SECRET set: %v", err)
	}
}
