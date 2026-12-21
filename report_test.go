package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// fakeCentral is the receiving side: it keeps the latest round per key, as the platform does.
type fakeCentral struct {
	mu     sync.Mutex
	rounds map[string]report.RegistraRound
	auth   string
}

func newFakeCentral(t *testing.T) (*fakeCentral, *httptest.Server) {
	c := &fakeCentral{rounds: map[string]report.RegistraRound{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != report.Path+"registra" {
			http.NotFound(w, r)
			return
		}
		b, err := report.ReadBatch(r.Body)
		if err != nil {
			http.Error(w, err.Error(), 422)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.auth = r.Header.Get("Authorization")
		for _, it := range b.Items {
			var rd report.RegistraRound
			dec := json.NewDecoder(strings.NewReader(string(it.Data)))
			dec.DisallowUnknownFields()
			if it.Kind != report.KindRegistraRound || dec.Decode(&rd) != nil {
				http.Error(w, "kind", 422)
				return
			}
			c.rounds[it.Key] = rd
		}
		w.WriteHeader(202)
	}))
	t.Cleanup(srv.Close)
	return c, srv
}

func reportingFixture(t *testing.T) (*fixture, *fakeCentral, *report.Reporter) {
	t.Helper()
	f := newFixture(t, false)
	c, srv := newFakeCentral(t)
	cfg := config{central: report.Settings{URL: srv.URL, TokenEnv: "VIGIA_CENTRAL_TOKEN"}, instanceName: "test"}
	rep, err := newReporter(cfg, f.s.st, func(k string) string {
		if k == "VIGIA_CENTRAL_TOKEN" {
			return "central-token"
		}
		return ""
	})
	if err != nil || rep == nil {
		t.Fatal(rep, err)
	}
	return f, c, rep
}

func drain(t *testing.T, r *report.Reporter) {
	t.Helper()
	for range 20 {
		n, err := r.SendOnce(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

// Only what the public pages show goes out: a published round with its items, a retracted one
// as status alone, never a draft or a discarded one, and nothing about who did it.
func TestReportPublicStateOnly(t *testing.T) {
	ctx := context.Background()
	f, c, rep := reportingFixture(t)
	pub := f.draft(Round{Note: "nota", Items: []Item{{App: "psono-server", Name: "Cofre", Family: "bolha", From: "6.1.0", To: "6.2.0"}}})
	if err := f.s.st.publishSiteOnly(ctx, pub.ID, "gutocarvalho", f.s.now()); err != nil {
		t.Fatal(err)
	}
	gone := f.draft(Round{Items: []Item{{App: "a", Name: "Alfa", Family: "gcn", From: "1.0", To: "1.1"}}})
	f.s.st.publishSiteOnly(ctx, gone.ID, "gutocarvalho", f.s.now())
	f.s.st.retract(ctx, gone.ID, "gutocarvalho", "motivo interno", f.s.now())
	draft := f.draft(Round{Items: []Item{{App: "b", Name: "Beta", Family: "gcn", From: "1.0", To: "1.1"}}})
	disc := f.draft(Round{Items: []Item{{App: "c", Name: "Gama", Family: "gcn", From: "1.0", To: "1.1"}}})
	f.s.st.discard(ctx, disc.ID)
	drain(t, rep)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.auth != "Bearer central-token" {
		t.Fatal("token not sent")
	}
	if len(c.rounds) != 2 {
		t.Fatalf("sent %d rounds", len(c.rounds))
	}
	got := c.rounds[pub.ID]
	if got.Status != "published" || got.Note != "nota" || len(got.Items) != 1 || got.Items[0].To != "6.2.0" || got.PublishedAt.IsZero() {
		t.Fatalf("%+v", got)
	}
	if r := c.rounds[gone.ID]; r.Status != "retracted" || r.RetractedAt.IsZero() || len(r.Items) != 0 || r.Note != "" {
		t.Fatalf("retracted carries more than its status: %+v", r)
	}
	if _, ok := c.rounds[draft.ID]; ok {
		t.Fatal("a draft was sent")
	}
	if _, ok := c.rounds[disc.ID]; ok {
		t.Fatal("a discarded round was sent")
	}
	raw, _ := json.Marshal(c.rounds)
	for _, s := range []string{"gutocarvalho", "motivo interno", "test"} {
		if strings.Contains(string(raw), `"`+s+`"`) {
			t.Fatalf("%q reached the platform", s)
		}
	}
}

// A later change of a published round (the security mark) is sent again; report-all queues
// everything public.
func TestReportChangesAndReportAll(t *testing.T) {
	ctx := context.Background()
	f, c, rep := reportingFixture(t)
	pub := f.draft(Round{Items: []Item{{App: "psono-server", Name: "Cofre", Family: "bolha", From: "6.1.0", To: "6.2.0"}}})
	f.s.st.publishSiteOnly(ctx, pub.ID, "x", f.s.now())
	drain(t, rep)
	if n, err := f.s.st.setSecurity(ctx, pub.ID, "psono-server", true); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	drain(t, rep)
	c.mu.Lock()
	if !c.rounds[pub.ID].Items[0].Security {
		t.Fatal("security change not sent")
	}
	c.rounds = map[string]report.RegistraRound{} // the platform lost its data
	c.mu.Unlock()
	if n, err := f.s.st.reportAll(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	drain(t, rep)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.rounds) != 1 {
		t.Fatal("report-all did not send it again")
	}
}

// Reporting off (the default): nothing is queued.
func TestReportOffQueuesNothing(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false)
	pub := f.draft(Round{Items: []Item{{App: "a", Name: "Alfa", Family: "gcn", From: "1.0", To: "1.1"}}})
	f.s.st.publishSiteOnly(ctx, pub.ID, "x", f.s.now())
	if n, err := f.s.st.rep.Pending(ctx); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestReportSettings(t *testing.T) {
	f, err := parseConfigFile([]byte("vigia_central:\n  url: https://central.example\n  token_env: VIGIA_CENTRAL_TOKEN\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(f.over(func(string) string { return "" }), false)
	if err != nil || cfg.central.URL != "https://central.example" || cfg.central.TokenEnv != "VIGIA_CENTRAL_TOKEN" {
		t.Fatal(cfg.central, err)
	}
	for _, bad := range []string{
		"vigia_central:\n  url: http://central.example\n  token_env: T\n",
		"vigia_central:\n  url: https://central.example\n",
		"vigia_central:\n  url: https://central.example\n  token: abc\n",
		"vigia_central:\n  url: https://central.example\n  token_env: not a name\n",
		// another secret of the app cannot be sent to the central
		"vigia_central:\n  url: https://central.example\n  token_env: UPDATES_MASTODON_TOKEN\n",
	} {
		if _, err := parseConfigFile([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	// an unset token variable stops the server at start, without the value in the error
	cfg.central.TokenEnv = "VIGIA_CENTRAL_TOKEN"
	if _, err := newReporter(cfg, nil, func(string) string { return "" }); err == nil {
		t.Fatal("started without a token")
	}
}
