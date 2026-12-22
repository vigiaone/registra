package main

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"net/http"
	"unicode/utf8"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/metrics"
)

// The API is goweb's api style (its decision 0009), shared with cve-watch and atualiza, with
// openapi.yaml as the contract (decision 0005 here).
//
//   - Reads are public, like the site and the feeds: only published rounds, never a draft,
//     never who published.
//   - POST /api/v1/drafts is how an agent hands in a round at the end of an upgrade
//     (decision 0003). It takes only a Bearer token with the drafts:write scope (a browser
//     session never reaches it, so it needs no CSRF). The tokens live in their own file.
//   - GET/PUT/DELETE /api/v1/drafts[/{id}]: the same token sees, changes and discards its own
//     drafts, and nothing else (decision 0008, api_drafts.go). Publishing stays behind sign-in.
//   - GET /api/v1/config: the settings in force and registra.yaml's state (decision 0007).

//go:embed openapi.yaml
var openapiDoc []byte

// maxOpenDrafts: drafts one token may have waiting at once.
const maxOpenDrafts = 20

// scopeDrafts is the one thing a draft token can do.
const scopeDrafts = "drafts:write"

type draftIn struct {
	Note   string `json:"note"`
	NoteEN string `json:"note_en"`
	Items  []Item `json:"items"`
}

// apiRoutes registers the API and returns its router (the tests hold it against openapi.yaml).
func (s *server) apiRoutes(mux *http.ServeMux) *api.Router {
	public := func(h http.Handler) http.Handler { return h }
	r := api.NewRouter(mux, public)
	r.Handle("GET /rounds", http.HandlerFunc(s.apiRounds))
	r.Handle("GET /rounds/{id}", http.HandlerFunc(s.apiRound))
	r.Handle("GET /apps", http.HandlerFunc(s.apiApps))
	r.Handle("GET /apps/{app}", http.HandlerFunc(s.apiApp))
	r.Handle("GET /health", http.HandlerFunc(s.apiHealth))
	r.Handle("GET /config", http.HandlerFunc(s.apiConfig))
	r.Handle("GET /search", http.HandlerFunc(s.apiSearch))
	r.Handle("POST /drafts", s.draftDoor())
	r.Handle("GET /drafts", s.draftScope(s.apiDrafts))
	r.Handle("GET /drafts/{id}", s.draftScope(s.apiDraft))
	r.Handle("PUT /drafts/{id}", s.draftScope(s.apiPutDraft))
	r.Handle("DELETE /drafts/{id}", s.draftScope(s.apiDeleteDraft))
	if err := r.ServeSpec(openapiDoc); err != nil {
		panic(err) // the embedded document is checked by the tests
	}
	// The path skills used before 0.4.0. Same door; goes away in 0.5.0.
	mux.Handle("POST /api/drafts", s.draftDoor())
	return r
}

func (s *server) draftDoor() http.Handler { return s.draftScope(s.handleAPIDraft) }

// draftScope: a Bearer token with drafts:write, never a session (decisions 0003 and 0008).
func (s *server) draftScope(h http.HandlerFunc) http.Handler {
	return s.auth.RequireScope(s.tokens, scopeDrafts, h)
}

// ---------------------------------------------------------------- reads

type apiRound struct {
	ID          string  `json:"id"`
	URL         string  `json:"url"`
	PublishedAt *string `json:"published_at"`
	Note        string  `json:"note,omitempty"`
	NoteEN      string  `json:"note_en,omitempty"`
	MastodonURL string  `json:"mastodon_url,omitempty"`
	Items       []Item  `json:"items"`
}

func (s *server) roundOf(rd Round) apiRound {
	items := []Item{}
	for _, it := range rd.Items {
		if !it.Raw {
			items = append(items, it)
		}
	}
	return apiRound{ID: rd.ID, URL: s.link(rd.ID), PublishedAt: api.Time(rd.PublishedAt), Note: rd.Note,
		NoteEN: rd.NoteEN, MastodonURL: rd.MastodonURL, Items: items}
}

// GET /api/v1/rounds?filter=bolha|gcn|sec&limit=&offset=
func (s *server) apiRounds(w http.ResponseWriter, r *http.Request) {
	f := r.URL.Query().Get("filter")
	page, err := api.ParsePage(r)
	if err != nil || (f != "" && f != "bolha" && f != "gcn" && f != "sec") {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, "filter bolha, gcn or sec; limit 1-200; offset 0-1000000")
		return
	}
	total, err := s.st.countPublished(r.Context(), f)
	if err != nil {
		s.apiFail(w, "rounds", err)
		return
	}
	rs, err := s.st.published(r.Context(), f, page.Limit, page.Offset)
	if err != nil {
		s.apiFail(w, "rounds", err)
		return
	}
	out := []apiRound{}
	for _, rd := range rs {
		out = append(out, s.roundOf(rd))
	}
	api.JSON(w, http.StatusOK, struct {
		Version string `json:"version"`
		api.List
		Rounds []apiRound `json:"rounds"`
	}{version, api.List{Total: total, Limit: page.Limit, Offset: page.Offset}, out})
}

func (s *server) apiRound(w http.ResponseWriter, r *http.Request) {
	rd, err := s.st.get(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNotFound) || (err == nil && rd.Status != statusPublished) {
		api.Error(w, http.StatusNotFound, api.CodeNotFound, "no published round with this id")
		return
	}
	if err != nil {
		s.apiFail(w, "round", err)
		return
	}
	api.JSON(w, http.StatusOK, struct {
		Version string `json:"version"`
		apiRound
	}{version, s.roundOf(rd)})
}

type apiAppSummary struct {
	App     string  `json:"app"`
	Name    string  `json:"name"`
	Family  string  `json:"family"`
	Version string  `json:"version"`
	Updated *string `json:"updated_at"`
	Updates int     `json:"updates"`
	URL     string  `json:"url"`
}

// GET /api/v1/apps: every app with its latest published version (not paged: a few hundred).
func (s *server) apiApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.st.apps(r.Context())
	if err != nil {
		s.apiFail(w, "apps", err)
		return
	}
	out := []apiAppSummary{}
	for _, a := range apps {
		out = append(out, apiAppSummary{App: a.App, Name: a.Name, Family: a.Family, Version: a.To,
			Updated: api.Time(a.When), Updates: a.Count, URL: s.cfg.baseURL + "/apps/" + a.App})
	}
	api.JSON(w, http.StatusOK, struct {
		Version string          `json:"version"`
		Apps    []apiAppSummary `json:"apps"`
	}{version, out})
}

type apiAppVersion struct {
	Round       string  `json:"round"`
	PublishedAt *string `json:"published_at"`
	Item
}

// GET /api/v1/apps/{app}: every published version of one app, newest first.
func (s *server) apiApp(w http.ResponseWriter, r *http.Request) {
	app := r.PathValue("app")
	if !reApp.MatchString(app) {
		api.Error(w, http.StatusBadRequest, api.CodeBadParameter, "an app slug: lower case letters, digits, dots and dashes")
		return
	}
	h, err := s.st.appHistory(r.Context(), app)
	if err != nil {
		s.apiFail(w, "app", err)
		return
	}
	if len(h) == 0 {
		api.Error(w, http.StatusNotFound, api.CodeNotFound, "no published version of this app")
		return
	}
	out := []apiAppVersion{}
	for _, v := range h {
		out = append(out, apiAppVersion{Round: v.Round.ID, PublishedAt: api.Time(v.Round.PublishedAt), Item: v.Item})
	}
	api.JSON(w, http.StatusOK, struct {
		Version  string          `json:"version"`
		App      string          `json:"app"`
		Name     string          `json:"name"`
		Versions []apiAppVersion `json:"versions"`
	}{version, app, h[0].Item.Name, out})
}

// GET /api/v1/health: the database answers, and how long since the last published round
// (informational: weeks without one are normal, so it never degrades on age alone).
func (s *server) apiHealth(w http.ResponseWriter, r *http.Request) {
	api.WriteHealth(w, s.health(r.Context()))
}

// newMetrics is what /metrics shows (goweb metrics): the requests and the health's checks.
func (s *server) newMetrics() *metrics.Registry {
	m := metrics.New("registra", version)
	m.Health(s.health)
	return m
}

// health is the answer of /api/v1/health, read by /metrics too.
func (s *server) health(ctx context.Context) api.Health {
	h := api.Health{App: "registra", Version: version, Checks: map[string]api.Check{}}
	if st, err := s.st.stats(ctx, s.now()); err != nil {
		log.Printf("api health: %v", err)
		h.Checks["database"] = api.Check{Status: api.StatusDown, Detail: "the database does not answer"}
	} else {
		h.Checks["database"] = api.Check{Status: api.StatusOK}
		c := api.Check{Status: api.StatusOK, Detail: "no published round yet"}
		if st.Rounds > 0 {
			if rs, err := s.st.published(ctx, "", 1, 0); err == nil && len(rs) == 1 {
				c = api.Check{Status: api.StatusOK, At: api.Time(rs[0].PublishedAt)}
			}
		}
		h.Checks["last_round"] = c
	}
	return h
}

func (s *server) apiFail(w http.ResponseWriter, what string, err error) {
	log.Printf("api %s: %v", what, err)
	api.Error(w, http.StatusInternalServerError, api.CodeInternal, "")
}

// ---------------------------------------------------------------- drafts

func (s *server) handleAPIDraft(w http.ResponseWriter, r *http.Request) {
	tok, ok := auth.TokenFrom(r)
	if !ok { // only a token reaches here (RequireScope); refuse anything else all the same
		api.Error(w, http.StatusUnauthorized, api.CodeUnauthorized, "")
		return
	}
	rd, ok := s.readDraft(w, r, "")
	if !ok {
		return
	}
	rd.Status, rd.CreatedAt, rd.CreatedBy = statusDraft, s.now(), "token:"+tok.Name
	// A leaked token can fill the drafts list, never more: past the cap, discard some first.
	// Count and create under one lock, so requests in flight cannot pass the cap together.
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	if n, err := s.st.openDrafts(r.Context(), rd.CreatedBy); err != nil {
		s.apiFail(w, "draft", err)
		return
	} else if n >= maxOpenDrafts {
		api.Fail(w, http.StatusTooManyRequests, struct {
			api.Problem
			Max int `json:"max"`
		}{api.Problem{Error: "too_many_drafts", Message: "discard some drafts first"}, maxOpenDrafts})
		return
	}
	if err := s.st.create(r.Context(), &rd); err != nil {
		if errors.Is(err, errTooManyRounds) {
			api.Error(w, http.StatusTooManyRequests, "too_many_rounds", "the day's round ids are used up; try tomorrow")
			return
		}
		s.apiFail(w, "draft", err)
		return
	}
	log.Printf("draft %s created by %s", rd.ID, rd.CreatedBy)
	preview := toot(rd, s.link(rd.ID), s.posting().tags)
	api.JSON(w, http.StatusCreated, map[string]any{
		"version": version, "id": rd.ID, "status": rd.Status, "url": s.cfg.baseURL + "/drafts/" + rd.ID,
		"preview": preview, "chars": utf8.RuneCountInString(preview), "max": s.posting().maxChars,
	})
}

// fieldErrors are the validator's errors in the api body. Item counts from 0; a field of the
// round itself (its note) has no item.
func fieldErrors(errs []FieldError) []api.FieldError {
	out := make([]api.FieldError, 0, len(errs))
	for _, e := range errs {
		fe := api.FieldError{Field: e.Field, Code: e.Code}
		if e.Item >= 0 {
			i := e.Item
			fe.Item = &i
		}
		out = append(out, fe)
	}
	return out
}
