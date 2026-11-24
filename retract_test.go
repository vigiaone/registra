package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// published publishes a draft to the site and Mastodon as an editor would, and returns it.
func (f *fixture) published(r Round, c *http.Cookie) Round {
	f.t.Helper()
	d := f.draft(r)
	hash, csrf, cc := f.draftForm(d.ID, c)
	if w := f.publish(d.ID, hash, csrf, c, cc); w.Code != 303 {
		f.t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	rd, err := f.s.st.get(context.Background(), d.ID)
	if err != nil || rd.Status != statusPublished {
		f.t.Fatalf("published: %+v %v", rd, err)
	}
	return rd
}

// retractForm opens a published round as an editor and returns the CSRF it shows, failing
// when the page has no retract form.
func (f *fixture) retractForm(id string, c *http.Cookie) (csrf string, cc *http.Cookie) {
	f.t.Helper()
	w := f.get("/drafts/"+id, c)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `action="/drafts/`+id+`/retract"`) {
		f.t.Fatalf("no retract form: %d", w.Code)
	}
	_, csrf, cc = f.draftForm(id, c)
	return csrf, cc
}

func (f *fixture) retract(id string, form url.Values, site string, cookies ...*http.Cookie) *http.Response {
	return f.post("/drafts/"+id+"/retract", form, site, cookies...).Result()
}

func (f *fakeMastodon) deleteCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deletes
}

func TestRetractDeletesPostAndHidesRound(t *testing.T) {
	f := newFixture(t, true)
	c := f.login("Magos")
	rd := f.published(Round{Items: []Item{{App: "wrong-app", Name: "WrongApp", Family: "bolha", From: "1.0.0", To: "1.0.1"}}}, c)
	keep := f.published(Round{Items: []Item{{App: "right-app", Name: "RightApp", Family: "gcn", From: "2.0.0", To: "2.0.1"}}}, c)
	csrf, cc := f.retractForm(rd.ID, c)

	// From another site: CSRF refuses.
	if res := f.retract(rd.ID, url.Values{"confirm": {"on"}, "reason": {"teste"}}, "cross-site", c, cc); res.StatusCode != 403 {
		t.Errorf("cross-site retract: %d", res.StatusCode)
	}
	// Without the confirmation nothing happens.
	if res := f.retract(rd.ID, url.Values{"csrf": {csrf}}, "same-origin", c, cc); res.StatusCode != 422 {
		t.Errorf("unconfirmed retract: %d", res.StatusCode)
	}
	// The form makes both fields required, and the server refuses a missing or too short reason.
	if body := f.get("/drafts/"+rd.ID, c).Body.String(); !strings.Contains(body, `name="reason" minlength="3" maxlength="200" required`) ||
		!strings.Contains(body, `name="confirm" required`) {
		t.Error("retract form without required fields")
	}
	for _, reason := range []string{"", "  ", "ab"} {
		if res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {reason}}, "same-origin", c, cc); res.StatusCode != 422 {
			t.Errorf("reason %q: %d", reason, res.StatusCode)
		}
	}
	// A reason with a line break is refused too.
	if res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"a\nb"}}, "same-origin", c, cc); res.StatusCode != 422 {
		t.Errorf("two-line reason: %d", res.StatusCode)
	}
	if f.masto.deleteCount() != 0 {
		t.Fatal("deleted before a confirmed retract")
	}

	res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"Grafana com o domínio errado"}}, "same-origin", c, cc)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/drafts/"+rd.ID+"?m=retracted" {
		t.Fatalf("retract: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if f.masto.deleteCount() != 1 || !f.masto.deleted[rd.MastodonID] {
		t.Errorf("post not deleted: %d calls, %v", f.masto.deleteCount(), f.masto.deleted)
	}
	got, _ := f.s.st.get(context.Background(), rd.ID)
	if got.Status != statusRetracted || got.RetractedBy != "bolha:ana" || got.RetractedReason != "Grafana com o domínio errado" || got.RetractedAt.IsZero() {
		t.Errorf("round after retract: %+v", got)
	}
	// The importer still knows the post, so it never brings the round back.
	if ok, err := f.s.st.hasMastodon(context.Background(), rd.MastodonID); !ok || err != nil {
		t.Errorf("hasMastodon after retract: %v %v", ok, err)
	}
	// Gone from every public page; the other round stays.
	for _, path := range []string{"/", "/?f=bolha", "/apps", "/feed.xml", "/feed.json"} {
		body := f.get(path).Body.String()
		if strings.Contains(body, "WrongApp") {
			t.Errorf("%s still shows the retracted round", path)
		}
		if path != "/?f=bolha" && !strings.Contains(body, "RightApp") {
			t.Errorf("%s lost the other round", path)
		}
	}
	if w := f.get("/r/" + rd.ID); w.Code != 404 {
		t.Errorf("/r of a retracted round: %d", w.Code)
	}
	if w := f.get("/apps/wrong-app"); w.Code != 404 {
		t.Errorf("/apps of a retracted round: %d", w.Code)
	}
	if w := f.get("/r/" + keep.ID); w.Code != 200 {
		t.Errorf("/r of the other round: %d", w.Code)
	}
	// The signed-in pages show it as retracted, with who and why.
	if body := f.get("/drafts/"+rd.ID, c).Body.String(); !strings.Contains(body, "Grafana com o domínio errado") || strings.Contains(body, `/retract"`) {
		t.Error("retracted round page")
	}
	if body := f.get("/drafts", c).Body.String(); !strings.Contains(body, rd.ID) || !strings.Contains(body, translations["pt"]["status_retracted"]) {
		t.Error("drafts page misses the retracted round")
	}
	// A second retract changes nothing and deletes nothing more.
	if res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"teste"}}, "same-origin", c, cc); res.StatusCode != 409 {
		t.Errorf("second retract: %d", res.StatusCode)
	}
	if f.masto.deleteCount() != 1 {
		t.Error("deleted twice")
	}
}

// If Mastodon fails the delete, the round stays published and can be retracted again.
func TestRetractKeepsRoundWhenDeleteFails(t *testing.T) {
	f := newFixture(t, true)
	c := f.login("Magos")
	rd := f.published(today[1], c)
	csrf, cc := f.retractForm(rd.ID, c)
	f.masto.mu.Lock()
	f.masto.delFail = true
	f.masto.mu.Unlock()
	if res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"teste"}}, "same-origin", c, cc); res.StatusCode != 502 {
		t.Fatalf("failed delete: %d", res.StatusCode)
	}
	if got, _ := f.s.st.get(context.Background(), rd.ID); got.Status != statusPublished {
		t.Fatalf("round after a failed delete: %s", got.Status)
	}
	if w := f.get("/r/" + rd.ID); w.Code != 200 {
		t.Errorf("public page after a failed delete: %d", w.Code)
	}
	f.masto.mu.Lock()
	f.masto.delFail = false
	f.masto.mu.Unlock()
	if res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"teste"}}, "same-origin", c, cc); res.StatusCode != 303 {
		t.Fatalf("retry: %d", res.StatusCode)
	}
}

// A post already removed by hand (Mastodon answers 404) counts as deleted.
func TestRetractWhenPostIsAlreadyGone(t *testing.T) {
	f := newFixture(t, true)
	c := f.login("Fundador")
	rd := f.published(today[1], c)
	f.masto.mu.Lock()
	f.masto.deleted[rd.MastodonID] = true
	f.masto.mu.Unlock()
	csrf, cc := f.retractForm(rd.ID, c)
	if res := f.retract(rd.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"teste"}}, "same-origin", c, cc); res.StatusCode != 303 {
		t.Fatalf("retract of a gone post: %d", res.StatusCode)
	}
	if got, _ := f.s.st.get(context.Background(), rd.ID); got.Status != statusRetracted {
		t.Errorf("status %s", got.Status)
	}
}

// Rounds with no post of ours (site only, or imported from the old account) leave the site
// without any call to Mastodon.
func TestRetractWithoutOwnPost(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	c := f.login("Magos")
	site := f.draft(today[2])
	if err := f.s.st.publishSiteOnly(ctx, site.ID, "x", f.s.now()); err != nil {
		t.Fatal(err)
	}
	imp := Round{ID: "2026-10-01-01", Status: statusPublished, CreatedAt: f.s.now(), CreatedBy: "import", PublishedAt: f.s.now(),
		MastodonID: "555", MastodonURL: "https://bolha.test/@updates/555", Imported: true,
		Items: []Item{{App: "memos", Name: "Memos", Family: "gcn", From: "1.0.0", To: "1.0.1"}}}
	if err := f.s.st.create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	for id, help := range map[string]string{site.ID: "retract_help", imp.ID: "retract_help_imported"} {
		if body := f.get("/drafts/"+id, c).Body.String(); !strings.Contains(body, translations["pt"][help]) {
			t.Errorf("%s: page without %s", id, help)
		}
		csrf, cc := f.retractForm(id, c)
		res := f.retract(id, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"teste"}}, "same-origin", c, cc)
		if res.StatusCode != 303 || !strings.HasSuffix(res.Header.Get("Location"), "?m=retracted_site") {
			t.Errorf("%s: %d %s", id, res.StatusCode, res.Header.Get("Location"))
		}
	}
	if f.masto.deleteCount() != 0 {
		t.Errorf("%d deletes for rounds without a post of ours", f.masto.deleteCount())
	}
}

// Viewers neither see the form nor retract; a draft cannot be retracted.
func TestRetractNeedsEditorAndPublishedRound(t *testing.T) {
	f := newFixture(t, true)
	ed := f.login("Magos")
	rd := f.published(today[1], ed)
	v := f.login("Protetores")
	if w := f.get("/drafts/"+rd.ID, v); w.Code != 303 || w.Header().Get("Location") != "/r/"+rd.ID {
		t.Errorf("viewer on a published round: %d %s", w.Code, w.Header().Get("Location"))
	}
	if res := f.retract(rd.ID, url.Values{"confirm": {"on"}, "reason": {"teste"}}, "same-origin", v); res.StatusCode != 403 {
		t.Errorf("viewer retract: %d", res.StatusCode)
	}
	if res := f.retract(rd.ID, url.Values{"confirm": {"on"}, "reason": {"teste"}}, "same-origin"); res.StatusCode != 302 && res.StatusCode != 401 && res.StatusCode != 403 {
		t.Errorf("anonymous retract: %d", res.StatusCode)
	}
	d := f.draft(today[2])
	_, csrf, cc := f.draftForm(d.ID, ed)
	if res := f.retract(d.ID, url.Values{"csrf": {csrf}, "confirm": {"on"}, "reason": {"teste"}}, "same-origin", ed, cc); res.StatusCode != 409 {
		t.Errorf("draft retract: %d", res.StatusCode)
	}
	if f.masto.deleteCount() != 0 {
		t.Error("a refused retract deleted a post")
	}
	if got, _ := f.s.st.get(context.Background(), rd.ID); got.Status != statusPublished {
		t.Errorf("status %s", got.Status)
	}
}

// A database from 0.1.0 (no retract columns) opens and gains them.
func TestOldDatabaseGainsRetractColumns(t *testing.T) {
	f := newFixture(t, false)
	path := f.s.cfg.dataDir + "/old.db"
	st, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"retracted_at", "retracted_by", "retract_reason"} {
		if _, err := st.db.Exec(`ALTER TABLE rounds DROP COLUMN ` + col); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	st, err = openStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	r := Round{Status: statusDraft, CreatedAt: f.s.now(), CreatedBy: "x", Items: []Item{{App: "memos", Name: "Memos", Family: "gcn", From: "1.0.0", To: "1.0.1"}}}
	if err := st.create(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	if _, err := st.get(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
}
