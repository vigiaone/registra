package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLogoutEndsTheSession: after sign-out the same session cookie (a copy, say) no longer
// opens a signed-in page (goweb 0015).
func TestLogoutEndsTheSession(t *testing.T) {
	f := newFixture(t, false)
	c := f.login("Protetores")
	if w := f.get("/drafts", c); w.Code != 200 {
		t.Fatalf("drafts before sign-out: %d", w.Code)
	}
	if w := f.post("/logout", nil, "same-origin", c); w.Code != 303 {
		t.Fatalf("logout: %d", w.Code)
	}
	w := f.get("/drafts", c)
	if w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Fatalf("a copied cookie survived sign-out: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// TestSessionsFileInDataDir: the ended sessions are kept in <REGISTRA_DATA_DIR>/sessions.json,
// on the volume the draft tokens use, so they stay ended after a restart;
// sign_in.sessions_file moves it.
func TestSessionsFileInDataDir(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"REGISTRA_DATA_DIR": dir, "REGISTRA_SECRET": strings.Repeat("s", 32), "REGISTRA_CLIENT_SECRET": "secret"}
	doc := "base_url: https://updates.test\nsign_in:\n  instance: https://example.social\n  client_id: id\n  roles: [Owner=admin]\n"
	load := func(doc string) (config, error) {
		f, err := parseConfigFile([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		return loadConfigFrom(f.over(func(k string) string { return env[k] }), true)
	}
	c, err := load(doc)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "sessions.json"); c.auth.SessionsFile != want {
		t.Fatalf("sessions file: %q, want %q", c.auth.SessionsFile, want)
	}
	other := filepath.Join(dir, "elsewhere.json")
	if c, err := load(doc + "  sessions_file: " + other + "\n"); err != nil || c.auth.SessionsFile != other {
		t.Fatalf("override: %q %v", c.auth.SessionsFile, err)
	}
}
