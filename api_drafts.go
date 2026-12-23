package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// A draft token's own drafts (decision 0008): it sees, changes and discards the rounds it
// handed in, and nothing else. A round another token or a person created is "not found" to it
// (never "forbidden": the id says nothing). It changes or discards only a round still a draft;
// publishing, and anything after it, stays with a person behind sign-in (decision 0003).

type apiDraft struct {
	ID        string  `json:"id"`
	Status    string  `json:"status"`
	URL       string  `json:"url"`
	CreatedAt *string `json:"created_at"`
	Note      string  `json:"note"`
	NoteEN    string  `json:"note_en"`
	Items     []Item  `json:"items"`
	// for a published round: where it is
	PublicURL   string `json:"public_url,omitempty"`
	MastodonURL string `json:"mastodon_url,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	Preview     string `json:"preview"`
	Chars       int    `json:"chars"`
	Max         int    `json:"max"`
}

func (s *server) draftOf(rd Round) apiDraft {
	items := rd.Items
	if items == nil {
		items = []Item{}
	}
	p := s.posting()
	preview := toot(rd, s.link(rd.ID), p.tags)
	d := apiDraft{ID: rd.ID, Status: rd.Status, URL: s.cfg.baseURL + "/drafts/" + rd.ID, CreatedAt: api.Time(rd.CreatedAt),
		Note: rd.Note, NoteEN: rd.NoteEN, Items: items, LastError: rd.LastError,
		Preview: preview, Chars: utf8.RuneCountInString(preview), Max: p.maxChars}
	if rd.Status == statusPublished {
		d.PublicURL, d.MastodonURL = s.link(rd.ID), rd.MastodonURL
	}
	return d
}

// tokenActor is how a token appears as a round's author.
func tokenActor(r *http.Request) (string, bool) {
	tok, ok := auth.TokenFrom(r)
	if !ok {
		return "", false
	}
	return "token:" + tok.Name, true
}

// ownRound loads the round {id} if this token created it; otherwise it answers 404.
func (s *server) ownRound(w http.ResponseWriter, r *http.Request) (Round, string, bool) {
	by, ok := tokenActor(r)
	if !ok {
		api.Error(w, http.StatusUnauthorized, api.CodeUnauthorized, "")
		return Round{}, "", false
	}
	rd, err := s.st.get(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNotFound) || (err == nil && rd.CreatedBy != by) {
		api.Error(w, http.StatusNotFound, api.CodeNotFound, "no round of this token with this id")
		return Round{}, "", false
	}
	if err != nil {
		s.apiFail(w, "draft", err)
		return Round{}, "", false
	}
	return rd, by, true
}

// GET /api/v1/drafts: this token's rounds still waiting (draft, or a post that was interrupted).
func (s *server) apiDrafts(w http.ResponseWriter, r *http.Request) {
	by, ok := tokenActor(r)
	if !ok {
		api.Error(w, http.StatusUnauthorized, api.CodeUnauthorized, "")
		return
	}
	rs, err := s.st.drafts(r.Context())
	if err != nil {
		s.apiFail(w, "drafts", err)
		return
	}
	out := []apiDraft{}
	for _, rd := range rs {
		if rd.CreatedBy == by {
			out = append(out, s.draftOf(rd))
		}
	}
	api.JSON(w, http.StatusOK, struct {
		Version string     `json:"version"`
		Max     int        `json:"max_open"`
		Drafts  []apiDraft `json:"drafts"`
	}{version, maxOpenDrafts, out})
}

// GET /api/v1/drafts/{id}: one of this token's rounds, whatever became of it (the agent learns
// whether it was published, and where).
func (s *server) apiDraft(w http.ResponseWriter, r *http.Request) {
	rd, _, ok := s.ownRound(w, r)
	if !ok {
		return
	}
	api.JSON(w, http.StatusOK, struct {
		Version string `json:"version"`
		apiDraft
	}{version, s.draftOf(rd)})
}

// readDraft decodes and checks a round sent by a token (POST and PUT): a JSON object with note,
// note_en and items, valid, and short enough to post. It answers the error itself.
func (s *server) readDraft(w http.ResponseWriter, r *http.Request, id string) (Round, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var in draftIn
	if err := dec.Decode(&in); err != nil || dec.More() {
		api.Error(w, http.StatusBadRequest, api.CodeBadJSON, "a JSON object with note, note_en and items")
		return Round{}, false
	}
	rd := Round{ID: id, Note: in.Note, NoteEN: in.NoteEN, Items: in.Items}
	if errs := validate(&rd); len(errs) > 0 {
		api.Fail(w, http.StatusUnprocessableEntity, api.Problem{Error: api.CodeInvalid, Message: "the round has invalid fields", Fields: fieldErrors(errs)})
		return Round{}, false
	}
	link := id
	if link == "" { // the id is not known yet: measure with a link of the same length
		link = s.now().In(saoPaulo).Format("2006-01-02") + "-00"
	}
	p := s.posting()
	if n := utf8.RuneCountInString(toot(rd, s.link(link), p.tags)); n > p.maxChars {
		api.Fail(w, http.StatusUnprocessableEntity, struct {
			api.Problem
			Chars int `json:"chars"`
			Max   int `json:"max"`
		}{api.Problem{Error: "too_long", Message: "the post would be too long: split the round"}, n, p.maxChars})
		return Round{}, false
	}
	return rd, true
}

// reRoundID is the shape of a round id (YYYY-MM-DD-NN, up to maxRoundsPerDay a day).
var reRoundID = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d{2,4}$`)

// notDraft answers a change to a round that is no longer a draft.
func notDraft(w http.ResponseWriter, status string) {
	api.Fail(w, http.StatusConflict, struct {
		api.Problem
		Status string `json:"status"`
	}{api.Problem{Error: "not_a_draft", Message: "only a draft changes: this round is " + status}, status})
}

// PUT /api/v1/drafts/{id}: replace the note and the items of this token's draft.
func (s *server) apiPutDraft(w http.ResponseWriter, r *http.Request) {
	if !reRoundID.MatchString(r.PathValue("id")) {
		api.Fail(w, http.StatusNotFound, api.Problem{Error: "not_found", Message: "no such draft"})
		return
	}
	// the token's own round and the whole body first: the lock is never held for someone else's
	// round, nor while a slow client sends
	cur, by, ok := s.ownRound(w, r)
	if !ok {
		return
	}
	if cur.Status != statusDraft {
		notDraft(w, cur.Status)
		return
	}
	in, ok := s.readDraft(w, r, cur.ID)
	if !ok {
		return
	}
	r, unlock, ok := s.apiLock(w, r)
	if !ok {
		return
	}
	defer unlock()
	if cur, _, ok = s.ownRound(w, r); !ok { // again: it may have changed while waiting
		return
	}
	if cur.Status != statusDraft {
		notDraft(w, cur.Status)
		return
	}
	switch err := s.st.update(r.Context(), cur.ID, in); {
	case errors.Is(err, errState):
		notDraft(w, statusPublishing)
		return
	case err != nil:
		s.apiFail(w, "draft", err)
		return
	}
	log.Printf("draft %s changed by %s", cur.ID, by)
	rd, err := s.st.get(r.Context(), cur.ID)
	if err != nil {
		s.apiFail(w, "draft", err)
		return
	}
	api.JSON(w, http.StatusOK, struct {
		Version string `json:"version"`
		apiDraft
	}{version, s.draftOf(rd)})
}

// DELETE /api/v1/drafts/{id}: discard this token's draft (it stays in the database as
// discarded, like a discard on the page, and frees a place under the cap).
func (s *server) apiDeleteDraft(w http.ResponseWriter, r *http.Request) {
	if !reRoundID.MatchString(r.PathValue("id")) {
		api.Fail(w, http.StatusNotFound, api.Problem{Error: "not_found", Message: "no such draft"})
		return
	}
	cur, by, ok := s.ownRound(w, r)
	if !ok {
		return
	}
	if cur.Status != statusDraft {
		notDraft(w, cur.Status)
		return
	}
	r, unlock, ok := s.apiLock(w, r)
	if !ok {
		return
	}
	defer unlock()
	if cur, _, ok = s.ownRound(w, r); !ok { // again: it may have changed while waiting
		return
	}
	if cur.Status != statusDraft {
		notDraft(w, cur.Status)
		return
	}
	switch err := s.st.discard(r.Context(), cur.ID); {
	case errors.Is(err, errState):
		notDraft(w, statusPublishing)
	case err != nil:
		s.apiFail(w, "draft", err)
	default:
		log.Printf("draft %s discarded by %s", cur.ID, by)
		w.WriteHeader(http.StatusNoContent)
	}
}

// apiLock is lockRound for the API: on failure it has answered. No change lands between a
// person's publish check and the post.
func (s *server) apiLock(w http.ResponseWriter, r *http.Request) (*http.Request, func(), bool) {
	lr, unlock, err := s.lockRound(r)
	switch {
	case errors.Is(err, errBusy):
		api.Fail(w, http.StatusConflict, api.Problem{Error: "busy", Message: "another change to this round is running; try again"})
	case err != nil:
		s.apiFail(w, "draft", err)
	}
	return lr, unlock, err == nil
}
