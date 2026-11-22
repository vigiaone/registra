package main

import (
	"encoding/json"
	"log"
	"net/http"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/gcn/goweb/auth"
)

// POST /api/drafts is how an agent hands in a round at the end of an upgrade (decision 0003).
//
//   - Only a draft token passes: the header is required, so a browser session (which
//     RequireToken would accept without CSRF) never reaches this handler.
//   - The tokens live in their own file, apart from any read token, and can do one thing:
//     create a draft. Editing, publishing and discarding stay behind sign-in and CSRF.
//   - The round is checked like the web form, plus the post's length.

// maxOpenDrafts: drafts one token may have waiting at once.
const maxOpenDrafts = 20

type draftIn struct {
	Note   string `json:"note"`
	NoteEN string `json:"note_en"`
	Items  []Item `json:"items"`
}

func jsonOut(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func (s *server) apiDrafts() http.Handler {
	inner := s.auth.RequireToken(s.tokens, auth.Viewer, http.HandlerFunc(s.handleAPIDraft))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="updates"`)
			jsonOut(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		inner.ServeHTTP(w, r)
	})
}

func (s *server) handleAPIDraft(w http.ResponseWriter, r *http.Request) {
	tok, ok := auth.TokenFrom(r)
	if !ok { // only a token reaches here (apiDrafts); refuse anything else all the same
		jsonOut(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var in draftIn
	if err := dec.Decode(&in); err != nil {
		jsonOut(w, http.StatusBadRequest, map[string]string{"error": "bad_json"})
		return
	}
	rd := Round{Note: in.Note, NoteEN: in.NoteEN, Items: in.Items}
	if errs := validate(&rd); len(errs) > 0 {
		jsonOut(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid", "fields": errs})
		return
	}
	rd.Status, rd.CreatedAt, rd.CreatedBy = statusDraft, s.now(), "token:"+tok.Name
	// A leaked token can fill the drafts list, never more: past the cap, discard some first.
	// Count and create under one lock, so requests in flight cannot pass the cap together.
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	if n, err := s.st.openDrafts(r.Context(), rd.CreatedBy); err != nil {
		log.Printf("api draft: %v", err)
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
		return
	} else if n >= maxOpenDrafts {
		jsonOut(w, http.StatusTooManyRequests, map[string]any{"error": "too_many_drafts", "max": maxOpenDrafts})
		return
	}
	// The id is not known yet, so measure with a link of the same length.
	preview := toot(rd, s.link(rd.CreatedAt.In(saoPaulo).Format("2006-01-02")+"-00"))
	if n := utf8.RuneCountInString(preview); n > s.cfg.maxChars {
		jsonOut(w, http.StatusUnprocessableEntity, map[string]any{"error": "too_long", "chars": n, "max": s.cfg.maxChars})
		return
	}
	if err := s.st.create(r.Context(), &rd); err != nil {
		log.Printf("api draft: %v", err)
		jsonOut(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
		return
	}
	log.Printf("draft %s created by %s", rd.ID, rd.CreatedBy)
	preview = toot(rd, s.link(rd.ID))
	jsonOut(w, http.StatusCreated, map[string]any{
		"id": rd.ID, "status": rd.Status, "url": s.cfg.baseURL + "/drafts/" + rd.ID,
		"preview": preview, "chars": utf8.RuneCountInString(preview), "max": s.cfg.maxChars,
	})
}
