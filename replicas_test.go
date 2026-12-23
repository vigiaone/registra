package main

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/lease"
	"gitlab.gutocarvalho.net/open/base/goweb/pgkit/pgtest"
)

func authTarget(t *testing.T) string {
	if os.Getenv(pgtest.BackendEnv) == "postgres" {
		return pgtest.DSN(t)
	}
	return filepath.Join(t.TempDir(), "auth.db")
}

// TestReplicas: with REGISTRA_AUTH_DB two servers answer as one, the token command included,
// and what the data directory held is there (decision 0012).
func TestReplicas(t *testing.T) {
	target := authTarget(t)
	// a token from before scopes were stored, in the file
	old := newFixture(t, true)
	oldTok := old.token()
	path := filepath.Join(old.s.cfg.dataDir, "draft-tokens.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.ReplaceAll(b, []byte(`"drafts:write"`), nil)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := old.s.cfg
	cfg.authDB = target
	a := startFixture(t, cfg, old.s.st, old.masto, old.db)
	r := a.replica()

	// a sign-in that starts at one and comes back to the other
	w := a.get("/login?provider=bolha&next=/drafts")
	loc, _ := url.Parse(w.Header().Get("Location"))
	w = r.get("/auth/callback?code=good&state="+loc.Query().Get("state"), cookieNamed(w, "__Host-updates-state"))
	c := cookieNamed(w, "__Host-updates")
	if c == nil {
		t.Fatalf("no session: %d", w.Code)
	}
	if a.get("/drafts", c).Code != 200 || r.get("/drafts", c).Code != 200 {
		t.Fatal("signed in at one, unknown at the other")
	}
	if w := a.post("/logout", nil, "same-origin", c); w.Code != 303 {
		t.Fatalf("logout: %d", w.Code)
	}
	if a.get("/drafts", c).Code == 200 || r.get("/drafts", c).Code == 200 {
		t.Fatal("signed out at one, still in")
	}

	// tokens: the file's, and one the command makes and revokes now
	list := func(f *fixture, tok string) int {
		return f.do("GET", "/api/v1/drafts", nil, map[string]string{"Authorization": "Bearer " + tok}).Code
	}
	if list(a, oldTok) != 200 || list(r, oldTok) != 200 {
		t.Fatalf("the file's token: %d %d", list(a, oldTok), list(r, oldTok))
	}
	t.Setenv("REGISTRA_CONFIG", "")
	t.Setenv("REGISTRA_DATA_DIR", filepath.Join(t.TempDir(), "none"))
	t.Setenv(authDBEnv, target)
	var out bytes.Buffer
	if err := runCommand([]string{"token", "add", "new"}, &out); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimSpace(out.String())
	if !strings.HasPrefix(tok, "updates_") || list(a, tok) != 200 || list(r, tok) != 200 {
		t.Fatalf("the command's token: %d %d", list(a, tok), list(r, tok))
	}
	if err := runCommand([]string{"token", "revoke", strings.Split(tok, "_")[1]}, &out); err != nil {
		t.Fatal(err)
	}
	if list(a, tok) != 401 || list(r, tok) != 401 {
		t.Fatal("revoked, still accepted")
	}

	r.s.close() // a replica that lost the sign-in database takes no requests
	time.Sleep(1100 * time.Millisecond)
	if a.get("/readyz").Code != 200 || r.get("/readyz").Code != 503 {
		t.Fatalf("readyz: %d %d", a.get("/readyz").Code, r.get("/readyz").Code)
	}
}

// TestReplicasPublishOnce: the same click at two servers posts once, also with a Mastodon that
// has not stored the idempotency key yet.
func TestReplicasPublishOnce(t *testing.T) {
	a := newFixture(t, true)
	b := a.replica()
	a.masto.forget = true
	c := a.login("Magos")
	for _, from := range today[:2] {
		before := a.masto.postCount()
		d := a.draft(from)
		hash, csrf, cc := a.draftForm(d.ID, c)
		var wg sync.WaitGroup
		for i := range 6 {
			f := []*fixture{a, b}[i%2]
			wg.Go(func() { f.publish(d.ID, hash, csrf, c, cc) })
		}
		wg.Wait()
		if n := a.masto.postCount() - before; n != 1 {
			t.Fatalf("%d posts", n)
		}
	}
}

// TestReplicasDraftCap: the cap holds with requests in flight at two servers.
func TestReplicasDraftCap(t *testing.T) {
	if os.Getenv(pgtest.BackendEnv) != "postgres" {
		t.Skip("several replicas need PostgreSQL")
	}
	a := newFixture(t, false)
	b := a.replica()
	var wg sync.WaitGroup
	for i := range maxOpenDrafts + 10 {
		f := []*fixture{a, b}[i%2]
		wg.Go(func() {
			rd := today[0]
			rd.Status, rd.CreatedAt, rd.CreatedBy = statusDraft, f.s.now(), "token:claude"
			_ = f.s.st.createCapped(context.Background(), &rd, maxOpenDrafts)
		})
	}
	wg.Wait()
	var n int
	if err := a.s.st.db.DB.QueryRow(`SELECT COUNT(*) FROM rounds`).Scan(&n); err != nil || n != maxOpenDrafts {
		t.Fatalf("%d drafts, cap %d (%v)", n, maxOpenDrafts, err)
	}
}

// TestRoundBusy: a round someone is changing answers 409 after a short wait, changes nothing,
// and is free again afterwards; the lease outlives anything the request may do.
func TestRoundBusy(t *testing.T) {
	if roundLease < roundWork+20*time.Second+5*time.Second {
		t.Fatal("a request may outlive its lease")
	}
	f := newFixture(t, true)
	d := f.draft(today[0])
	c := f.login("Magos")
	hash, csrf, cc := f.draftForm(d.ID, c)
	st := &lease.Store{DB: f.s.st.db.DB}
	if ok, err := st.Take(context.Background(), "round:"+d.ID, "other", time.Minute); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if w := f.publish(d.ID, hash, csrf, c, cc); w.Code != 409 || f.masto.postCount() != 0 {
		t.Fatalf("busy: %d, %d posts", w.Code, f.masto.postCount())
	}
	if err := st.Release(context.Background(), "round:"+d.ID, "other"); err != nil {
		t.Fatal(err)
	}
	if w := f.publish(d.ID, hash, csrf, c, cc); w.Code != 303 || f.masto.postCount() != 1 {
		t.Fatalf("free again: %d, %d posts", w.Code, f.masto.postCount())
	}
}

// TestForeignTokenNeverLocks: a token's request for a round that isn't its own answers 404 at
// once, even with the round busy: it never waits for the lock nor takes it.
func TestForeignTokenNeverLocks(t *testing.T) {
	f := newFixture(t, true)
	d := f.draft(today[0]) // created by "test", not by a token
	st := &lease.Store{DB: f.s.st.db.DB}
	if ok, err := st.Take(context.Background(), "round:"+d.ID, "someone", time.Minute); !ok || err != nil {
		t.Fatal(ok, err)
	}
	h := map[string]string{"Authorization": "Bearer " + f.token(), "Content-Type": "application/json"}
	for _, method := range []string{"PUT", "DELETE"} {
		if w := f.do(method, "/api/v1/drafts/"+d.ID, strings.NewReader("{}"), h); w.Code != 404 {
			t.Errorf("%s someone else's round: %d, want 404", method, w.Code)
		}
	}
}
