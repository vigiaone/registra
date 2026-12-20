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

// TestSessionsFileInDataDir: the ended sessions are kept in <UPDATES_DATA_DIR>/sessions.json,
// on the volume the draft tokens use, so they stay ended after a restart;
// UPDATES_SESSIONS_FILE moves it.
func TestSessionsFileInDataDir(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"UPDATES_DATA_DIR": dir, "UPDATES_BASE_URL": "https://updates.test",
		"UPDATES_SECRET": strings.Repeat("s", 32), "UPDATES_INSTANCE": "https://example.social",
		"UPDATES_CLIENT_ID": "id", "UPDATES_CLIENT_SECRET": "secret", "UPDATES_ROLES": "Owner=admin"}
	get := func(k string) string { return env[k] }
	c, err := loadConfigFrom(get, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "sessions.json"); c.auth.SessionsFile != want {
		t.Fatalf("sessions file: %q, want %q", c.auth.SessionsFile, want)
	}
	env["UPDATES_SESSIONS_FILE"] = filepath.Join(dir, "elsewhere.json")
	if c, err := loadConfigFrom(get, true); err != nil || c.auth.SessionsFile != env["UPDATES_SESSIONS_FILE"] {
		t.Fatalf("override: %q %v", c.auth.SessionsFile, err)
	}
}
