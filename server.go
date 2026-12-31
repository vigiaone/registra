package main

import (
	"bytes"
	"fmt"
	"gitlab.gutocarvalho.net/open/base/goweb/apidocs"
	"gitlab.gutocarvalho.net/open/base/goweb/feedback"
	"html/template"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync/atomic"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/probe"
	"gitlab.gutocarvalho.net/open/base/goweb/release"
	"gitlab.gutocarvalho.net/open/vigia/registra/internal/relnotes"
)

type server struct {
	latest   *release.Checker // the latest version of the app; nil with updates.check off (goweb 0022)
	probes   *probe.Probes    // /livez, /readyz and the stop
	searches chan struct{}    // the searches that may run at once (searchSlots)
	cfg      config
	tmpl     *template.Template
	st       *store
	auth     *auth.Auth
	tokens   *auth.Tokens // draft tokens only (decision 0003)
	masto    *mastodon
	now      func() time.Time

	file *configFile                  // registra.yaml, when REGISTRA_CONFIG is set
	live atomic.Pointer[postSettings] // what registra.yaml may change while running

	close func() // closes the sign-in database, if there is one (signInDB)
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	s.probes.Register(mux)                       // /livez and /readyz
	mux.Handle("GET /healthz", s.probes.Ready()) // docker's healthcheck and Uptime Kuma, which must notice the database
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "User-agent: *\nDisallow: /drafts\nDisallow: /login\nDisallow: /api/\n")
	})
	assets, err := fs.Sub(assetFS, "assets")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /assets/", publicCache(http.StripPrefix("/assets/", http.FileServerFS(assets))))

	// Public pages: published rounds only.
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /r/{id}", s.handleRound)
	mux.HandleFunc("GET /apps", s.handleApps)
	mux.HandleFunc("GET /apps/{app}", s.handleApp)
	mux.HandleFunc("GET /search", s.handleSearch)
	mux.HandleFunc("GET /feed.xml", s.handleAtom)
	mux.HandleFunc("GET /feed.json", s.handleJSONFeed)
	mux.HandleFunc("GET /release-notes", s.handleNotes)
	mux.HandleFunc("GET /api-docs", s.handleAPIDocs)
	apidocs.Register(mux)
	mux.Handle("GET /release-notes.json", relnotes.JSONHandler("registra", version, releases))

	// Signed in: viewers see the drafts, editors change and publish them.
	s.auth.Register(mux)
	// limitBody sits outside CSRF, which reads the form first; each handler may cap it lower.
	ed := func(h http.HandlerFunc) http.Handler { return s.auth.Require(auth.Editor, limitBody(s.auth.CSRF(h))) }
	mux.Handle("GET /drafts", s.auth.Require(auth.Viewer, http.HandlerFunc(s.handleDrafts)))
	mux.Handle("GET /drafts/new", s.auth.Require(auth.Editor, http.HandlerFunc(s.handleNewDraft)))
	mux.Handle("POST /drafts", ed(s.handleCreateDraft))
	mux.Handle("GET /drafts/{id}", s.auth.Require(auth.Viewer, http.HandlerFunc(s.handleDraft)))
	mux.Handle("POST /drafts/{id}", ed(s.handleSaveDraft))
	mux.Handle("POST /drafts/{id}/publish", ed(s.handlePublish))
	mux.Handle("POST /drafts/{id}/discard", ed(s.handleDiscard))
	mux.Handle("POST /drafts/{id}/retract", ed(s.handleRetract))

	// The API (api.go): public reads, and the agents' door for drafts.
	s.apiRoutes(mux)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.renderError(w, r, http.StatusNotFound)
	})
	return recoverPanics(securityHeaders(mux))
}

// maxForm caps a draft form's body: the largest is the editor (create and save, maxRows rows).
const maxForm = 256 << 10

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxForm)
		next.ServeHTTP(w, r)
	})
}

// securityHeaders go on every response. The CSP allows only the app's own files: no
// inline script or style, no third party. connect-src 'self' lets the bolha bar (served by
// the edge from this host under /__bolha/) read its menu.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; script-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// publicCache: the public pages and feeds may sit a minute in the edge's cache, so the site
// stays up through a restart and a crowd costs one request a minute. The signed-in pages
// override it with no-store.
func publicCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		next.ServeHTTP(w, r)
	})
}

// recoverPanics turns a panic in one request into a 500 for that request only, and
// logs the stack. The visitor never sees the panic text.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// page is what every template gets.
type page struct {
	Lang     string
	Family   string // bolha | gcn: picks the accent and the "part of" link (VISUAL.md)
	T        map[string]string
	Version  string
	Feedback feedback.View // where to report a problem
	Release  release.View  // the version, the notice of a new one, where it runs
	Path     string
	Notes    bool
	APIDocsP bool          // the menu marks API as the current page
	APIPage  *apidocs.Page // /api-docs (goweb apidocs)
	Releases template.HTML
	Status   int
	ErrKey   string

	Public  bool       // cacheable, indexable; false for anything behind sign-in
	User    *auth.User // signed in, if anyone
	Editor  bool
	Posting bool // posting to Mastodon is on: only then the pages point to the account
	// Account and AccountURL are the posting account in the footer (posting.account), "" = not shown
	Account, AccountURL string
	CSRF                template.HTML

	Data any // the page's own data
}

// text is the language's texts: the installation's own over the translations.
func (s *server) text(lang string) map[string]string {
	if t := s.cfg.texts[lang]; t != nil {
		return t
	}
	return translations[lang]
}

func (s *server) newPage(w http.ResponseWriter, r *http.Request) page {
	lang := s.language(w, r)
	p := page{Lang: lang, Family: s.cfg.family, T: s.text(lang), Version: version, Release: s.latest.View("registra", version, lang, false), Feedback: s.cfg.feedback.View("registra", version, lang), Path: r.URL.Path, Public: true, Posting: s.masto.enabled()}
	p.Account, p.AccountURL = accountLink(s.cfg.instance, s.cfg.account)
	if u, ok := s.auth.User(r); ok {
		p.Release = s.latest.View("registra", version, lang, u.Level >= auth.Admin)
		p.User = &u
		p.Editor = u.Level >= auth.Editor
	}
	return p
}

// private marks a page that only signed-in people see.
func (s *server) private(w http.ResponseWriter, r *http.Request, p *page) {
	p.Public = false
	p.CSRF = s.auth.CSRFInput(w, r)
}

// handleAPIDocs is the API page (goweb apidocs, its decision 0014), documentation only: the
// reads are public, and draft tokens (drafts:write) are made on the command line.
func (s *server) handleAPIDocs(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(w, r)
	T, base := p.T, s.cfg.baseURL
	o := apidocs.Options{App: "registra", Kicker: "vigia · registra", BaseURL: base, Lang: p.Lang, Lede: T["api_lede"], Rule: T["api_rule"],
		Scopes: []apidocs.Def{{Name: scopeDrafts, What: T["api_scope_drafts"]}},
		Examples: []apidocs.Example{
			{Title: T["api_ex_search"], Code: "API=" + base + "/api/v1\ncurl -s \"$API/search?q=mastodon\""},
			{Title: T["api_ex_draft"], Code: "TOKEN=updates_…   # " + T["api_from_vault"] + "\ncurl -s -X POST -H \"Authorization: Bearer $TOKEN\" -H \"Content-Type: application/json\" \\\n  -d @rascunho.json $API/drafts"}}}
	ap, err := apidocs.Build(openapiDoc, o)
	if err != nil {
		log.Printf("api docs: %v", err)
		s.renderError(w, r, http.StatusInternalServerError)
		return
	}
	p.APIPage, p.APIDocsP = &ap, true
	s.render(w, http.StatusOK, "apidocs.html", p)
}

func (s *server) handleNotes(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(w, r)
	p.Notes, p.Releases = true, relnotes.HTML(releases)
	s.render(w, http.StatusOK, "notes.html", p)
}

// renderError shows a translated error page. Never put an internal error's text
// (database, upstream API, file paths) on a page: log it and show the status.
func (s *server) renderError(w http.ResponseWriter, r *http.Request, status int) {
	p := s.newPage(w, r)
	p.Status, p.Public = status, false
	s.render(w, status, "error.html", p)
}

// fail logs an internal error and shows a 500.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	s.renderError(w, r, http.StatusInternalServerError)
}

// render executes into a buffer first, so a template error becomes a clean 500
// instead of half a page.
func (s *server) render(w http.ResponseWriter, status int, name string, data page) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Accept-Language, Cookie") // the language and the sign-in change the page
	// A page with someone signed in is never cached: its header shows who it is.
	if data.Public && data.User == nil && status == http.StatusOK {
		w.Header().Set("Cache-Control", "public, max-age=60")
	} else {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	w.WriteHeader(status)
	w.Write(buf.Bytes()) // #nosec G104 -- the client went away; nothing to do
}

// postSettings are the settings registra.yaml may change while the app runs (decision 0007).
type postSettings struct {
	tags, visibility string
	maxChars         int
	plain            bool              // posting.markdown: false
	titles           map[string]string // the post's section titles (texts)
}

func (s *server) setPosting(c config) {
	s.live.Store(&postSettings{tags: c.tags, visibility: c.visibility, maxChars: c.maxChars, plain: c.plain, titles: sectionTitles(s.text(s.cfg.lang))})
}

// posting is the posting settings in force.
func (s *server) posting() postSettings { return *s.live.Load() }
