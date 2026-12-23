package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/lease"
)

const perPage = 15

// ---------------------------------------------------------------- public pages

type dayGroup struct {
	Day    time.Time
	Rounds []Round
}

type indexData struct {
	Filter     string
	Days       []dayGroup
	Stats      stats
	Page       int
	Prev, Next int // 0 = none
}

func groupByDay(rs []Round) []dayGroup {
	var out []dayGroup
	for _, r := range rs {
		d := r.PublishedAt.In(saoPaulo)
		if n := len(out); n > 0 && sameDay(out[n-1].Day, d) {
			out[n-1].Rounds = append(out[n-1].Rounds, r)
			continue
		}
		out = append(out, dayGroup{Day: d, Rounds: []Round{r}})
	}
	return out
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	f := r.URL.Query().Get("f")
	if f != "" && f != "bolha" && f != "gcn" && f != "sec" {
		f = ""
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if n < 1 || n > 1000 {
		n = 1
	}
	rs, err := s.st.published(r.Context(), f, perPage+1, (n-1)*perPage)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := indexData{Filter: f, Page: n}
	if len(rs) > perPage {
		rs, d.Next = rs[:perPage], n+1
	}
	if n > 1 {
		d.Prev = n - 1
	}
	if n > 1 && len(rs) == 0 {
		s.renderError(w, r, http.StatusNotFound)
		return
	}
	d.Days = groupByDay(rs)
	if d.Stats, err = s.st.stats(r.Context(), s.now()); err != nil {
		s.fail(w, r, err)
		return
	}
	p := s.newPage(w, r)
	p.Data = d
	s.render(w, http.StatusOK, "index.html", p)
}

// handleRound shows a published round. Drafts are not here: /drafts/{id} is behind sign-in.
func (s *server) handleRound(w http.ResponseWriter, r *http.Request) {
	rd, err := s.st.get(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNotFound) || (err == nil && rd.Status != statusPublished) {
		s.renderError(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := s.newPage(w, r)
	p.Data = rd
	s.render(w, http.StatusOK, "round.html", p)
}

func (s *server) handleApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.st.apps(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := s.newPage(w, r)
	p.Data = apps
	s.render(w, http.StatusOK, "apps.html", p)
}

type appData struct {
	App, Name string
	History   []appVersion
}

func (s *server) handleApp(w http.ResponseWriter, r *http.Request) {
	app := r.PathValue("app")
	if !reApp.MatchString(app) {
		s.renderError(w, r, http.StatusNotFound)
		return
	}
	h, err := s.st.appHistory(r.Context(), app)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(h) == 0 {
		s.renderError(w, r, http.StatusNotFound)
		return
	}
	p := s.newPage(w, r)
	p.Data = appData{App: app, Name: h[0].Item.Name, History: h}
	s.render(w, http.StatusOK, "app.html", p)
}

// ---------------------------------------------------------------- drafts

type draftsData struct {
	Drafts []Round
	Recent []Round // latest published or retracted rounds: where an editor retracts one
}

func (s *server) handleDrafts(w http.ResponseWriter, r *http.Request) {
	rs, err := s.st.drafts(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	recent, err := s.st.recent(r.Context(), 10)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := s.newPage(w, r)
	s.private(w, r, &p)
	p.Data = draftsData{Drafts: rs, Recent: recent}
	s.render(w, http.StatusOK, "drafts.html", p)
}

type errView struct {
	Item  int // 1-based row of the form; 0 = the round
	Name  string
	Field string
	Code  string
}

type draftData struct {
	Round   Round
	New     bool
	Rows    []formRow   // the form: the items and one empty row
	Known   []knownItem // published services, to fill a new item from its name
	Editing bool        // the form is on the page (an editor, a draft or a new round)
	Errors  []errView
	Message string // a key in T: saved, changed, post_failed...
	Preview string
	Link    string // the round's page, at the end of the post
	Hash    string
	Chars   int
	Max     int
	TooLong bool
	Posting bool   // a Mastodon token is configured
	Tags    string // for the live preview, as Plain
	Plain   bool
}

// formRow is one item of the edit form, as it was typed.
type formRow struct {
	Item
	Remove bool              // marked to leave the round on save
	Blank  bool              // the empty row a page without JavaScript adds items with
	Open   bool              // shown unfolded
	Errs   map[string]string // field -> error code
}

func blankRow() formRow { return formRow{Item: Item{Family: "bolha"}, Blank: true} }

// BlankRow and MaxItems are what the form's script adds an item with.
func (d draftData) BlankRow() formRow { r := blankRow(); r.Open = true; return r }
func (d draftData) MaxItems() int     { return maxItems }

func formRows(items []Item) []formRow {
	rows := make([]formRow, len(items))
	for i, it := range items {
		rows[i].Item = it
	}
	return rows
}

func (s *server) link(id string) string {
	if s.cfg.baseURL == "" {
		return ""
	}
	return s.cfg.baseURL + "/r/" + id
}

func (s *server) draftPage(w http.ResponseWriter, r *http.Request, status int, d draftData) {
	if d.Rows == nil {
		d.Rows = append(formRows(d.Round.Items), blankRow())
		d.Rows[0].Open = true
	}
	if !d.New {
		d.Link = s.link(d.Round.ID)
		d.Preview = s.posting().text(d.Round, d.Link)
		d.Hash = roundHash(d.Round, d.Preview, s.posting().visibility)
		d.Chars = utf8.RuneCountInString(d.Preview)
	}
	d.Max = s.posting().maxChars
	d.Tags, d.Plain = s.posting().tags, s.posting().plain
	d.TooLong = d.Chars > d.Max
	d.Posting = s.masto.enabled()
	p := s.newPage(w, r)
	s.private(w, r, &p)
	d.Editing = p.Editor && (d.New || d.Round.Status == statusDraft)
	if d.Editing {
		known, err := s.st.known(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d.Known = known
	}
	p.Data = d
	s.render(w, status, "draft.html", p)
}

func (s *server) loadDraft(w http.ResponseWriter, r *http.Request) (Round, bool) {
	rd, err := s.st.get(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		s.renderError(w, r, http.StatusNotFound)
		return rd, false
	}
	if err != nil {
		s.fail(w, r, err)
		return rd, false
	}
	return rd, true
}

func (s *server) handleDraft(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.loadDraft(w, r)
	if !ok {
		return
	}
	// A published round opens here only for editors, who may retract it (decision 0004);
	// everyone else goes to its public page.
	if rd.Status == statusPublished {
		if u, ok := s.auth.User(r); !ok || u.Level < auth.Editor {
			http.Redirect(w, r, "/r/"+rd.ID, http.StatusSeeOther)
			return
		}
	}
	d := draftData{Round: rd}
	if m := r.URL.Query().Get("m"); m == "saved" || m == "created" || m == "post_failed" || m == "retracted" || m == "retracted_site" {
		d.Message = m
	}
	s.draftPage(w, r, http.StatusOK, d)
}

func (s *server) handleNewDraft(w http.ResponseWriter, r *http.Request) {
	rows := []formRow{blankRow(), blankRow(), blankRow()}
	rows[0].Open = true
	s.draftPage(w, r, http.StatusOK, draftData{New: true, Rows: rows})
}

// oneLine turns the line breaks a textarea allows into spaces: a note is one line.
var oneLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace

// readForm reads the draft form: note, note_en and rows of indexed fields (app_0, name_0...).
// Empty rows and rows marked for removal are dropped. at[i] is the row item i came from.
func readForm(r *http.Request) (rd Round, rows []formRow, at []int) {
	rd.Note, rd.NoteEN = oneLine(r.PostFormValue("note")), oneLine(r.PostFormValue("note_en"))
	n, _ := strconv.Atoi(r.PostFormValue("rows"))
	n = min(max(n, 0), maxRows)
	for i := 0; i < n; i++ {
		v := func(f string) string { return r.PostFormValue(fmt.Sprintf("%s_%d", f, i)) }
		it := Item{App: v("app"), Name: v("name"), Component: v("component"), Family: v("family"),
			From: v("from"), To: v("to"), Level: v("level"), Security: v("security") == "on",
			Note: oneLine(v("note")), NoteEN: oneLine(v("note_en")), URL: v("url"), Upstream: v("upstream")}
		if strings.TrimSpace(it.App+it.Name+it.Component+it.From+it.To+it.URL+it.Upstream+it.Note+it.NoteEN) == "" {
			continue
		}
		row := formRow{Item: it, Remove: v("remove") == "on"}
		rows = append(rows, row)
		if !row.Remove {
			rd.Items = append(rd.Items, it)
			at = append(at, len(rows)-1)
		}
	}
	return rd, rows, at
}

// rejectForm shows the form again as it was typed, each error at its field.
func (s *server) rejectForm(w http.ResponseWriter, r *http.Request, d draftData, rows []formRow, at []int, errs []FieldError) {
	d.Errors = toErrViews(errs)
	for k, e := range errs {
		if e.Item < 0 {
			continue
		}
		i := at[e.Item]
		d.Errors[k].Item, d.Errors[k].Name = i+1, rows[i].Name
		if rows[i].Errs == nil {
			rows[i].Errs = map[string]string{}
		}
		rows[i].Errs[e.Field] = e.Code
		rows[i].Open = true
	}
	d.Rows = append(rows, blankRow())
	if len(rows) == 0 {
		d.Rows[0].Open = true
	}
	s.draftPage(w, r, http.StatusUnprocessableEntity, d)
}

func toErrViews(errs []FieldError) []errView {
	out := make([]errView, len(errs))
	for i, e := range errs {
		out[i] = errView{Item: e.Item + 1, Field: e.Field, Code: e.Code}
	}
	return out
}

func (s *server) actor(r *http.Request) string {
	if u, ok := s.auth.User(r); ok {
		return u.Key()
	}
	return "?"
}

func (s *server) handleCreateDraft(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	rd, rows, at := readForm(r)
	if errs := validate(&rd); len(errs) > 0 {
		s.rejectForm(w, r, draftData{New: true, Round: rd}, rows, at, errs)
		return
	}
	rd.Status, rd.CreatedAt, rd.CreatedBy = statusDraft, s.now(), s.actor(r)
	if err := s.st.create(r.Context(), &rd); err != nil {
		s.fail(w, r, err)
		return
	}
	log.Printf("draft %s created by %s", rd.ID, rd.CreatedBy)
	http.Redirect(w, r, "/drafts/"+rd.ID+"?m=created", http.StatusSeeOther)
}

func (s *server) handleSaveDraft(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	r, unlock, ok := s.lockDraft(w, r)
	if !ok {
		return
	}
	defer unlock()
	cur, ok := s.loadDraft(w, r)
	if !ok {
		return
	}
	in, rows, at := readForm(r)
	in.ID, in.Status, in.CreatedAt, in.CreatedBy = cur.ID, cur.Status, cur.CreatedAt, cur.CreatedBy
	if cur.Status != statusDraft {
		s.draftPage(w, r, http.StatusConflict, draftData{Round: cur, Message: "not_draft"})
		return
	}
	if errs := validate(&in); len(errs) > 0 {
		s.rejectForm(w, r, draftData{Round: in}, rows, at, errs)
		return
	}
	switch err := s.st.update(r.Context(), cur.ID, in); {
	case errors.Is(err, errState):
		s.draftPage(w, r, http.StatusConflict, draftData{Round: cur, Message: "not_draft"})
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	log.Printf("draft %s saved by %s", cur.ID, s.actor(r))
	http.Redirect(w, r, "/drafts/"+cur.ID+"?m=saved", http.StatusSeeOther)
}

// handlePublish publishes a draft to the site, and to Mastodon when asked and configured.
// The form carries the hash of the post it showed: if the round changed since, nothing goes
// out and the page shows the new text. The round is marked "publishing" before the call, so
// a second click cannot post twice; Mastodon's idempotency key covers a retry.
func (s *server) handlePublish(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	// One publish, save or discard at a time per round: two clicks (or two editors) never
	// post twice, and no save lands between the check and the publication.
	r, unlock, ok := s.lockDraft(w, r)
	if !ok {
		return
	}
	defer unlock()
	rd, ok := s.loadDraft(w, r)
	if !ok {
		return
	}
	if rd.Status != statusDraft && rd.Status != statusPublishing {
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "not_draft"})
		return
	}
	if errs := validate(&rd); len(errs) > 0 {
		s.draftPage(w, r, http.StatusUnprocessableEntity, draftData{Round: rd, Errors: toErrViews(errs)})
		return
	}
	text := s.posting().text(rd, s.link(rd.ID))
	if r.PostFormValue("hash") != roundHash(rd, text, s.posting().visibility) {
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "changed"})
		return
	}
	by := s.actor(r)
	if r.PostFormValue("mode") != "mastodon" {
		switch err := s.st.publishSiteOnly(r.Context(), rd.ID, by, s.now()); {
		case errors.Is(err, errState):
			s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "not_draft"})
		case err != nil:
			s.fail(w, r, err)
		default:
			log.Printf("round %s published to the site by %s", rd.ID, by)
			http.Redirect(w, r, "/r/"+rd.ID, http.StatusSeeOther)
		}
		return
	}
	if !s.masto.enabled() {
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "posting_off"})
		return
	}
	if utf8.RuneCountInString(text) > s.posting().maxChars {
		s.draftPage(w, r, http.StatusUnprocessableEntity, draftData{Round: rd, Message: "too_long"})
		return
	}
	switch err := s.st.startPosting(r.Context(), rd.ID); {
	case errors.Is(err, errState):
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "not_draft"})
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	// The post gets its own budget, well inside the server's WriteTimeout, and does not
	// stop if the visitor closes the tab.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	// Locked now (no edit passes a "publishing" round): read it again, so what goes out is
	// exactly what the person saw, even if someone saved between the check and the lock.
	locked, err := s.st.get(ctx, rd.ID)
	live := s.posting() // one read: the hash checks the same settings the post uses
	if err == nil && roundHash(locked, live.text(locked, s.link(rd.ID)), live.visibility) != r.PostFormValue("hash") {
		err = errState
	}
	if err != nil {
		if e := s.st.postFailed(ctx, rd.ID, "changed before posting"); e != nil {
			log.Printf("round %s: %v", rd.ID, e)
		}
		if errors.Is(err, errState) {
			s.draftPage(w, r, http.StatusConflict, draftData{Round: locked, Message: "changed"})
			return
		}
		s.fail(w, r, err)
		return
	}
	// A retry of an interrupted post first looks for it on the account: the first attempt
	// may have gone out, and Mastodon keeps the idempotency key for an hour only.
	var st status
	found := false
	if locked.Status == statusPublishing {
		if st, found, err = s.masto.findPosted(ctx, s.link(rd.ID)); err != nil {
			log.Printf("round %s: looking for an earlier post: %v", rd.ID, err)
			s.st.postUncertain(ctx, rd.ID, "could not check the account for an earlier post")
			http.Redirect(w, r, "/drafts/"+rd.ID+"?m=post_failed", http.StatusSeeOther)
			return
		}
	}
	if !found {
		st, err = s.masto.post(ctx, live.text(locked, s.link(rd.ID)), live.contentType(), rd.ID, live.visibility)
	}
	if err != nil {
		log.Printf("round %s: post failed: %v", rd.ID, err)
		var refused errRefused
		if errors.As(err, &refused) {
			err = s.st.postFailed(ctx, rd.ID, err.Error()) // nothing went out: editable again
		} else {
			err = s.st.postUncertain(ctx, rd.ID, err.Error()) // it may have gone out: stays locked
		}
		if err != nil {
			log.Printf("round %s: %v", rd.ID, err)
		}
		http.Redirect(w, r, "/drafts/"+rd.ID+"?m=post_failed", http.StatusSeeOther)
		return
	}
	if err := s.st.posted(ctx, rd.ID, by, st.ID, st.URL, s.now()); err != nil {
		// Posted, but not recorded: the round stays "publishing" and a retry returns the
		// same post (idempotency key), so the editors can finish it.
		s.fail(w, r, err)
		return
	}
	log.Printf("round %s posted to %s by %s", rd.ID, st.URL, by)
	http.Redirect(w, r, "/r/"+rd.ID, http.StatusSeeOther)
}

func (s *server) handleDiscard(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	r, unlock, ok := s.lockDraft(w, r)
	if !ok {
		return
	}
	defer unlock()
	rd, ok := s.loadDraft(w, r)
	if !ok {
		return
	}
	switch err := s.st.discard(r.Context(), rd.ID); {
	case errors.Is(err, errState):
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "not_draft"})
	case err != nil:
		s.fail(w, r, err)
	default:
		log.Printf("draft %s discarded by %s", rd.ID, s.actor(r))
		http.Redirect(w, r, "/drafts", http.StatusSeeOther)
	}
}

const (
	maxRows          = maxItems + 5 // rows the form may carry (removed ones included)
	minRetractReason = 3
	maxRetractReason = 200
)

// handleRetract takes a published round back (decision 0004): the post on the official
// account is deleted first, and only then the round leaves the public pages. If the delete
// fails, nothing changes and the editor can try again. A 404 counts as deleted (a repeated
// delete, or a post already removed by hand). An imported round's post belongs to the old
// account and is left alone; the page says so.
func (s *server) handleRetract(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	r, unlock, ok := s.lockDraft(w, r)
	if !ok {
		return
	}
	defer unlock()
	rd, ok := s.loadDraft(w, r)
	if !ok {
		return
	}
	if rd.Status != statusPublished {
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "not_published"})
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	// The form asks for both (required fields); the server holds the same rule for any client.
	if n := utf8.RuneCountInString(reason); r.PostFormValue("confirm") != "on" || !singleLine(reason) || n < minRetractReason || n > maxRetractReason {
		s.draftPage(w, r, http.StatusUnprocessableEntity, draftData{Round: rd, Message: "retract_confirm"})
		return
	}
	by := s.actor(r)
	msg := "retracted"
	// Its own budget, well inside WriteTimeout, and it does not stop with the tab: once the
	// post is deleted, the round must be recorded as retracted too.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	if rd.MastodonID != "" && !rd.Imported {
		if !s.masto.enabled() {
			s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "retract_posting_off"})
			return
		}
		gone, err := s.masto.deletePost(ctx, rd.MastodonID)
		if err != nil {
			log.Printf("round %s: deleting post %s: %v", rd.ID, rd.MastodonID, err)
			s.draftPage(w, r, http.StatusBadGateway, draftData{Round: rd, Message: "retract_failed"})
			return
		}
		if gone {
			log.Printf("round %s: post %s was already gone", rd.ID, rd.MastodonID)
		}
	} else {
		msg = "retracted_site" // nothing of ours to delete on Mastodon
	}
	switch err := s.st.retract(ctx, rd.ID, by, reason, s.now()); {
	case errors.Is(err, errState):
		s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "not_published"})
	case err != nil:
		s.fail(w, r, err)
	default:
		log.Printf("round %s retracted by %s", rd.ID, by)
		http.Redirect(w, r, "/drafts/"+rd.ID+"?m="+msg, http.StatusSeeOther)
	}
}

// One change to a round at a time, whichever replica it reaches (decision 0012): a lease in the
// database, given back when the request ends.
const (
	roundLease = 90 * time.Second // longer than a request can hold it: roundWork, then 20 s for Mastodon
	roundWork  = 45 * time.Second // the request's own database work
	roundWait  = 5 * time.Second  // how long the next one waits before "busy"
)

var errBusy = errors.New("another change to this round is running")

// lockRound takes the round {id} for this request, waiting a little when someone has it
// (errBusy after that). The request it returns ends well before the lease does, so a slow one
// never works on a round another has taken. An id no round can have needs no lock.
func (s *server) lockRound(r *http.Request) (*http.Request, func(), error) {
	id := r.PathValue("id")
	if !reRoundID.MatchString(id) {
		return r, func() {}, nil
	}
	name, holder := "round:"+id, rand.Text()
	st := &lease.Store{DB: s.st.db.DB}
	for limit := time.Now().Add(roundWait); ; {
		ctx, cancel := context.WithTimeout(r.Context(), roundWork)
		ok, err := st.Take(ctx, name, holder, roundLease)
		if ok && err == nil {
			return r.WithContext(ctx), func() {
				cancel()
				c, done := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
				defer done()
				if err := st.Release(c, name, holder); err != nil {
					log.Printf("round %s: lock not released, it ends by itself: %v", id, err)
				}
			}, nil
		}
		cancel()
		if err != nil {
			return r, nil, err
		}
		if time.Now().After(limit) {
			return r, nil, errBusy
		}
		select {
		case <-r.Context().Done():
			return r, nil, r.Context().Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// lockDraft is lockRound for the pages: on failure it has answered.
func (s *server) lockDraft(w http.ResponseWriter, r *http.Request) (*http.Request, func(), bool) {
	lr, unlock, err := s.lockRound(r)
	switch {
	case errors.Is(err, errBusy):
		if rd, ok := s.loadDraft(w, r); ok {
			s.draftPage(w, r, http.StatusConflict, draftData{Round: rd, Message: "busy"})
		}
	case err != nil:
		s.fail(w, r, err)
	}
	return lr, unlock, err == nil
}
