package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoLocalAccounts: registra signs in through Mastodon or OIDC. goweb's local accounts,
// asked for by UPDATES_AUTH=local or by a local provider in UPDATES_AUTH_CONFIG, are refused
// when the server loads its settings: registra has no way to create those users and nothing
// that would end their tokens.
func TestNoLocalAccounts(t *testing.T) {
	dir := t.TempDir()
	base := map[string]string{
		"UPDATES_BASE_URL":      "https://registra.test",
		"UPDATES_SECRET":        strings.Repeat("s", 32),
		"UPDATES_AUTH_KEY":      strings.Repeat("k", 32),
		"UPDATES_DATA_DIR":      dir,
		"UPDATES_INSTANCE":      "https://bolha.example",
		"UPDATES_CLIENT_ID":     "id",
		"UPDATES_CLIENT_SECRET": "secret",
		"UPDATES_ROLES":         "Magos=editor",
	}
	with := func(extra map[string]string) func(string) string {
		return func(k string) string {
			if v, ok := extra[k]; ok {
				return v
			}
			return base[k]
		}
	}
	if _, err := loadConfigFrom(with(nil), true); err != nil {
		t.Fatalf("mastodon sign-in refused: %v", err)
	}
	if _, err := loadConfigFrom(with(map[string]string{"UPDATES_AUTH": "local"}), true); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("UPDATES_AUTH=local: %v", err)
	}

	file := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base["REGISTRA_TEST_ID"], base["REGISTRA_TEST_SECRET"] = "id", "secret" // read through the same getenv
	mastodon := `    - id: bolha
      type: mastodon
      instance: https://bolha.example
      client_id_env: REGISTRA_TEST_ID
      client_secret_env: REGISTRA_TEST_SECRET
      roles: {Magos: editor}
`
	noRoles := map[string]string{"UPDATES_INSTANCE": "", "UPDATES_CLIENT_ID": "", "UPDATES_CLIENT_SECRET": "", "UPDATES_ROLES": ""}
	noRoles["UPDATES_AUTH_CONFIG"] = file("mastodon.yaml", "auth:\n  providers:\n"+mastodon)
	if _, err := loadConfigFrom(with(noRoles), true); err != nil {
		t.Fatalf("AUTH_CONFIG with mastodon refused: %v", err)
	}
	noRoles["UPDATES_AUTH_CONFIG"] = file("local.yaml", "auth:\n  providers:\n    - id: local\n      type: local\n"+mastodon)
	if _, err := loadConfigFrom(with(noRoles), true); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("AUTH_CONFIG with a local provider: %v", err)
	}
}
