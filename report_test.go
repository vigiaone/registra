package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	cfg := config{reportConfig: reportConfig{central: report.Settings{URL: srv.URL, TokenEnv: "VIGIA_CENTRAL_TOKEN"}, instanceName: "test"}}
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
	if n, err := (&report.Store{DB: f.s.st.db.DB}).Pending(ctx); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestReportSettings(t *testing.T) {
	f, err := parseConfigFile([]byte("vigia_central:\n  url: https://central.example\n  token_env: VIGIA_CENTRAL_TOKEN\ninstance_name: registra-1\n"))
	if err != nil {
		t.Fatal(err)
	}
	// the settings from the file only (0.12.0): the old variables are not read
	cfg, err := loadConfigFrom(f.over(func(k string) string {
		return map[string]string{"REGISTRA_VIGIA_CENTRAL_URL": "https://old.example", "REGISTRA_INSTANCE_NAME": "old"}[k]
	}), false)
	if err != nil || cfg.central.URL != "https://central.example" || cfg.central.TokenEnv != "VIGIA_CENTRAL_TOKEN" || cfg.instanceName != "registra-1" {
		t.Fatal(cfg.central, cfg.instanceName, err)
	}
	// the variable token_env names is a secret, fine in the environment
	if err := checkEnv(f, func(n string) (string, bool) { return "tok", n == "VIGIA_CENTRAL_TOKEN" }); err != nil {
		t.Fatalf("the token's variable refused: %v", err)
	}
	for _, bad := range []string{
		"vigia_central:\n  url: http://central.example\n  token_env: T\n",
		"vigia_central:\n  url: https://central.example\n",
		"vigia_central:\n  url: https://central.example\n  token: abc\n",
		"vigia_central:\n  url: https://central.example\n  token_env: not a name\n",
		// another secret of the app cannot be sent to the central
		"vigia_central:\n  url: https://central.example\n  token_env: REGISTRA_MASTODON_TOKEN\n",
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

// reportFiles are the files of the reporting part.
var reportFiles = []string{"report.go", "report_test.go"}

// reportless is how TestBuildsWithoutReport runs the app without reporting: `registra token
// list`, which reads the whole config from the environment.
func reportless(_ *testing.T, dir string) (env, args []string) {
	return []string{"REGISTRA_DATA_DIR=" + dir, "REGISTRA_DB=" + filepath.Join(dir, "updates.db"), "REGISTRA_CONFIG="}, []string{"token", "list"}
}

// TestBuildsWithoutReport removes reporting as report.go says (reportFiles deleted, the lines
// marked "remove this line with report.go" dropped), then vets every package with its tests,
// builds the app and runs it (reportless): the part plugs in from its init and nothing else
// needs it, goweb/report included.
func TestBuildsWithoutReport(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil || testing.Short() {
		t.Skip("needs the go command (and not -short): it builds the app")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	replace := map[string]string{}
	for _, f := range reportFiles {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Fatalf("%s: %v (reportFiles is out of date)", f, err)
		}
		replace[filepath.Join(root, f)] = "" // deleted
	}
	marked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if _, gone := replace[path]; gone {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var kept []string
		for _, l := range strings.SplitAfter(string(b), "\n") {
			if strings.HasSuffix(strings.TrimSpace(l), "// remove this line with report.go") {
				marked++
				continue
			}
			kept = append(kept, l)
		}
		if len(kept) == len(strings.SplitAfter(string(b), "\n")) {
			return nil
		}
		out := filepath.Join(dir, fmt.Sprintf("%d.go", len(replace)))
		replace[path] = out
		return os.WriteFile(out, []byte(strings.Join(kept, "")), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if marked == 0 {
		t.Fatal("no line marked \"remove this line with report.go\"")
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": replace})
	ov := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(ov, overlay, 0o600); err != nil {
		t.Fatal(err)
	}
	env, args := reportless(t, dir)
	run := func(env []string, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), env...)
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, b)
		}
		return string(b)
	}
	if deps := run(nil, goBin, "list", "-overlay", ov, "-deps", "."); strings.Contains(deps, "goweb/report") {
		t.Fatal("without report.go the app still depends on goweb/report")
	}
	run(nil, goBin, "vet", "-overlay", ov, "./...")
	bin := filepath.Join(dir, "app")
	run(nil, goBin, "build", "-overlay", ov, "-o", bin, ".")
	run(env, bin, args...) // the environment only for the app: the go commands keep theirs
}

// TestReportIdentity: what the central platform knows registra by does not follow the env
// prefix's rename (TestProductionIdentity has the rest): the component, the variable the token
// is in, and the queue's tables and migration.
func TestReportIdentity(t *testing.T) {
	f, _, rep := reportingFixture(t)
	if rep.Component != "registra" || report.TokenEnvPrefix != "VIGIA_CENTRAL_" {
		t.Fatalf("component %q, token prefix %q", rep.Component, report.TokenEnvPrefix)
	}
	if report.PostgresMigrations[0].Name != "goweb-report-1" {
		t.Fatalf("report migration %q", report.PostgresMigrations[0].Name)
	}
	for _, table := range []string{"report_queue", "report_dropped"} {
		var n int
		if err := f.s.st.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			t.Errorf("table %s: %v", table, err)
		}
	}
}
