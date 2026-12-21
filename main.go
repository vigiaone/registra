// registra is the bolha's release log: each batch of upgrades becomes a round, sent as a
// draft by the agent that did the work, and published by a person to updates.bolha.io and,
// as one post, to the @atualizacoes account on bolha.us. See README.md.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"gitlab.gutocarvalho.net/open/base/goweb/apidocs"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the rounds are dated in America/Sao_Paulo; distroless has no zoneinfo

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed assets
var assetFS embed.FS

// config holds every setting. All of them come from UPDATES_* environment variables
// (see .env.example); nothing is read from disk.
type config struct {
	listen     string         // address to listen on, host:port; ":8080" listens on every address
	lang       string         // language when the browser asks for neither pt nor en; also the feeds'
	family     string         // bolha (yellow) or gcn (red): the look, see VISUAL.md
	dataDir    string         // the draft tokens (and the SQLite file when db is not set)
	db         string         // a postgres:// DSN, or a SQLite file path (default <dataDir>/updates.db)
	proxies    []netip.Prefix // whose X-Forwarded-For the draft API's failure limit believes
	baseURL    string         // public URL, no trailing slash (links in posts and feeds)
	maxChars   int            // the instance's post limit
	instance   string         // the Mastodon instance of the official account
	token      string         // the official account's token; empty = posting off
	visibility string
	feedIDBase string   // base of the feed entry ids; kept on the first domain so readers see no repeats
	tags       string   // hashtags that close every post, space separated; empty = none
	links      []string // UPDATES_LINK_DOMAINS: the domains an item's address may be on; empty = any
	roles      string   // UPDATES_ROLES as given (shown by /api/v1/config)
	signIn     string   // UPDATES_INSTANCE (shown by /api/v1/config)
	auth       auth.Config
	// central: reporting to a central platform (vigia_central in registra.yaml, or
	// UPDATES_VIGIA_CENTRAL_URL and UPDATES_VIGIA_CENTRAL_TOKEN_ENV); off when the URL is empty
	central      report.Settings
	instanceName string // UPDATES_INSTANCE_NAME: which installation, for the platform; default the host name
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// dbTarget is where the database is: UPDATES_DB, or updates.db in UPDATES_DATA_DIR. Only the
// environment sets it (the database holds registra.yaml's last good copy).
func dbTarget(get func(string) string) string {
	if v := get("UPDATES_DB"); v != "" {
		return v
	}
	dir := get("UPDATES_DATA_DIR")
	if dir == "" {
		dir = "data"
	}
	return filepath.Join(dir, "updates.db")
}

// loadConfig reads the settings from the environment alone.
func loadConfig(withAuth bool) (config, error) { return loadConfigFrom(os.Getenv, withAuth) }

// loadConfigFrom reads the settings through get: the environment, or registra.yaml over it
// (fileSettings.over, decision 0007). withAuth: the web server needs sign-in; the commands don't.
func loadConfigFrom(get func(string) string, withAuth bool) (config, error) {
	env := func(key, fallback string) string {
		if v := get(key); v != "" {
			return v
		}
		return fallback
	}
	c := config{
		listen:     env("UPDATES_LISTEN", ":8080"),
		lang:       env("UPDATES_LANG", "pt"),
		family:     env("UPDATES_FAMILY", "bolha"),
		dataDir:    env("UPDATES_DATA_DIR", "data"),
		baseURL:    strings.TrimRight(env("UPDATES_BASE_URL", ""), "/"),
		instance:   strings.TrimRight(get("UPDATES_MASTODON_INSTANCE"), "/"),
		token:      strings.TrimSpace(get("UPDATES_MASTODON_TOKEN")),
		visibility: env("UPDATES_POST_VISIBILITY", "public"),
	}
	c.db = dbTarget(get)
	c.feedIDBase = strings.TrimRight(get("UPDATES_FEED_ID_BASE"), "/")
	c.roles, c.signIn = get("UPDATES_ROLES"), strings.TrimRight(get("UPDATES_INSTANCE"), "/")
	tags, err := parseTags(get("UPDATES_POST_TAGS"))
	if err != nil {
		return c, err
	}
	c.tags = tags
	if c.family != "bolha" && c.family != "gcn" {
		return c, fmt.Errorf("UPDATES_FAMILY must be bolha or gcn, got %q", c.family)
	}
	if _, _, err := net.SplitHostPort(c.listen); err != nil {
		return c, fmt.Errorf("UPDATES_LISTEN must be host:port or :port, got %q", c.listen)
	}
	if _, ok := translations[c.lang]; !ok {
		return c, fmt.Errorf("UPDATES_LANG must be pt or en, got %q", c.lang)
	}
	if c.instance != "" && !strings.HasPrefix(c.instance, "https://") {
		return c, fmt.Errorf("UPDATES_MASTODON_INSTANCE must be an https URL, got %q", c.instance)
	}
	if c.token != "" && c.instance == "" {
		return c, fmt.Errorf("UPDATES_MASTODON_INSTANCE is required with UPDATES_MASTODON_TOKEN: the https URL of the posting account's instance")
	}
	if c.links, err = parseLinkDomains(get("UPDATES_LINK_DOMAINS")); err != nil {
		return c, err
	}
	switch c.visibility {
	case "public", "unlisted", "private", "direct":
	default:
		return c, fmt.Errorf("UPDATES_POST_VISIBILITY must be public, unlisted, private or direct, got %q", c.visibility)
	}
	n, err := strconv.Atoi(env("UPDATES_MAX_CHARS", "2400"))
	if err != nil || n < 200 || n > 100000 {
		return c, fmt.Errorf("UPDATES_MAX_CHARS must be a number from 200 to 100000 (the instance's post limit)")
	}
	c.maxChars = n
	c.central = report.Settings{URL: strings.TrimSpace(get("UPDATES_VIGIA_CENTRAL_URL")), TokenEnv: strings.TrimSpace(get("UPDATES_VIGIA_CENTRAL_TOKEN_ENV"))}
	if err := c.central.Check("UPDATES_VIGIA_CENTRAL"); err != nil {
		return c, err
	}
	c.instanceName = get("UPDATES_INSTANCE_NAME")
	if c.instanceName == "" {
		c.instanceName, _ = os.Hostname()
	}
	if c.proxies, err = auth.ParseProxies(get("UPDATES_TRUSTED_PROXIES")); err != nil {
		return c, fmt.Errorf("UPDATES_TRUSTED_PROXIES: %w", err)
	}
	if withAuth {
		if c.auth, err = auth.FromEnv("UPDATES", get, c.dataDir); err != nil {
			return c, err
		}
		if err := noLocalAccounts(c.auth); err != nil {
			return c, err
		}
		c.baseURL = c.auth.BaseURL
	}
	return c, nil
}

// noLocalAccounts refuses goweb's local accounts (UPDATES_AUTH=local, or a local provider in
// UPDATES_AUTH_CONFIG). registra signs people in through Mastodon or OIDC only: it has no
// command to create local users, and nothing would end an account's tokens with it.
func noLocalAccounts(c auth.Config) error {
	for _, p := range append([]auth.Provider{c.Provider}, c.Providers...) {
		if _, ok := p.(*auth.Local); ok {
			return fmt.Errorf("UPDATES_AUTH, UPDATES_AUTH_CONFIG: local accounts are not supported here; sign in with mastodon or oidc")
		}
	}
	return nil
}

// hashtag is one Mastodon hashtag: # and then letters, digits or _.
var hashtag = regexp.MustCompile(`^#[\p{L}\p{N}_]+$`)

// parseTags checks UPDATES_POST_TAGS (hashtags separated by spaces or commas) and gives them
// back separated by one space.
func parseTags(v string) (string, error) {
	tags := strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == ',' })
	for _, t := range tags {
		if !hashtag.MatchString(t) {
			return "", fmt.Errorf("UPDATES_POST_TAGS must be hashtags like #bolhaverso, got %q", t)
		}
	}
	return strings.Join(tags, " "), nil
}

// healthURL is where the container healthcheck finds the server. It follows
// UPDATES_LISTEN: a wildcard or empty host means "this machine".
func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

func healthcheck() int {
	u, err := healthURL(env("UPDATES_LISTEN", ":8080"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(u) // #nosec G107 -- local health probe, URL built from our own listen address
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// parseTemplates loads the pages with the helpers they use.
func parseTemplates() (*template.Template, error) {
	t, err := template.New("").Funcs(funcs).Funcs(apidocs.Funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return t.Parse(apidocs.Template) // the API page (goweb apidocs)
}

func draftTokens(dataDir string) *auth.Tokens {
	// A file of single-purpose tokens: the ones made before 0.4.0 have no scopes and take
	// drafts:write; new ones store it (goweb 0.9.0).
	return &auth.Tokens{Path: filepath.Join(dataDir, "draft-tokens.json"), Prefix: "updates", DefaultScopes: []string{scopeDrafts}}
}

func newServer(cfg config, st *store, tmpl *template.Template) (*server, error) {
	tk := draftTokens(cfg.dataDir)
	// per client behind the proxy: otherwise every caller shares the gateway's address and
	// five bad tokens lock every agent out
	tk.TrustedProxies = cfg.proxies
	s := &server{cfg: cfg, tmpl: tmpl, st: st, tokens: tk, now: time.Now,
		masto: &mastodon{instance: cfg.instance, token: cfg.token, client: &http.Client{Timeout: 15 * time.Second}}}
	s.setPosting(cfg)
	s.searches = make(chan struct{}, searchSlots)
	ac := cfg.auth
	ac.Title, ac.Family, ac.Version = "registra", cfg.family, version
	ac.Lang = s.language
	ac.OnError = func(w http.ResponseWriter, r *http.Request, status int, key string) {
		p := s.newPage(w, r)
		p.Status, p.ErrKey, p.Public = status, key, false
		s.render(w, status, "error.html", p)
	}
	ac.OnEvent = func(_ *http.Request, e auth.Event) {
		log.Printf("auth %s %s:%s level=%v %s", e.Kind, e.Source, e.Account, e.Level, e.Detail)
	}
	var err error
	if s.auth, err = auth.New(ac); err != nil {
		return nil, err
	}
	return s, nil
}

const usage = `registra: the bolha's release log.

  registra                      serve (settings: UPDATES_* variables, see .env.example)
  registra -healthcheck         probe the local server (container healthcheck)
  registra token add <name> [--days N] | token list | token revoke <id>
                                draft tokens for agents (printed once)
  registra import-mastodon [-dry-run] [-accounts updates,atualizacoes]
                                import the "Updates" posts already on Mastodon
  registra security <round-id> <app> on|off
                                correct the security mark of a published item (site only)
  registra import-sqlite <updates.db>
                                copy a SQLite database into an empty PostgreSQL one (UPDATES_DB)
  registra report-all           queue every published round for the central platform
                                (vigia_central; the first time, or after the platform lost them)
`

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if err := runCommand(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	health := flag.Bool("healthcheck", false, "probe the local server and exit (for the container healthcheck)")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if *health {
		os.Exit(healthcheck())
	}
	// the database first (only the environment says where): registra.yaml's last good copy lives there
	st, err := openStore(dbTarget(os.Getenv))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	cf, err := openConfigFile(st)
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := loadConfigFrom(cf.settings().over(os.Getenv), true)
	if err != nil {
		log.Fatal(err)
	}
	linkDomains = cfg.links // read by validate; set once, before serving (a change waits for a restart)
	tmpl, err := parseTemplates()
	if err != nil {
		log.Fatal(err)
	}
	s, err := newServer(cfg, st, tmpl)
	if err != nil {
		log.Fatal(err)
	}
	s.file = cf
	if cf.rl != nil {
		_, status := cf.rl.Current()
		if status.FromLastGood {
			log.Printf("config: %s refused (%v): running on the last good copy", status.Path, status.Err)
		} else {
			log.Printf("config: %s (%s), sets %s", status.Path, status.Digest, strings.Join(cf.settings().keys(), ", "))
		}
	}
	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second, // the Mastodon post has 20 s of it
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if rep, err := newReporter(cfg, st, os.Getenv); err != nil {
		log.Fatal(err)
	} else if rep != nil {
		go rep.Run(ctx)
		log.Printf("report: sending the published rounds to %s", cfg.central.URL)
	}
	if cf.rl != nil {
		go cf.rl.Run(ctx, configEvery, s.applyConfig, func(err error) { log.Printf("config: refused, the last good one stays: %v", err) })
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	log.Printf("registra %s listening on %s (posting %s)", version, cfg.listen, map[bool]string{true: "on", false: "off"}[s.masto.enabled()])
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func runCommand(args []string, out io.Writer) error {
	// the commands read registra.yaml as it is now (no last good copy: they fail on a bad file)
	get := os.Getenv
	if path := os.Getenv("UPDATES_CONFIG"); path != "" {
		data, err := confkit.Read(path)
		if err != nil {
			return fmt.Errorf("UPDATES_CONFIG: %v", err)
		}
		f, err := parseConfigFile(data)
		if err != nil {
			return fmt.Errorf("UPDATES_CONFIG %s: %v", path, err)
		}
		get = f.over(os.Getenv)
	}
	cfg, err := loadConfigFrom(get, false)
	if err != nil {
		return err
	}
	switch args[0] {
	case "token":
		if err := os.MkdirAll(cfg.dataDir, 0o700); err != nil {
			return err
		}
		return auth.RunTokenCLI(draftTokens(cfg.dataDir), args[1:], out)
	case "import-mastodon":
		fs := flag.NewFlagSet("import-mastodon", flag.ContinueOnError)
		dry := fs.Bool("dry-run", false, "only report what would be imported")
		accts := fs.String("accounts", "updates,atualizacoes", "accounts to read, comma-separated")
		dbPath := fs.String("db", cfg.db, "the database: a postgres:// DSN or a SQLite file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if cfg.instance == "" {
			return fmt.Errorf("import-mastodon: set UPDATES_MASTODON_INSTANCE, the instance the accounts are on")
		}
		st, err := openStore(*dbPath)
		if err != nil {
			return err
		}
		defer st.Close()
		st.reporting = cfg.central.Enabled()                                                    // queued here, sent by the server's reporter
		m := &mastodon{instance: cfg.instance, client: &http.Client{Timeout: 30 * time.Second}} // no token: reading only
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		return importMastodon(ctx, st, m, strings.Split(*accts, ","), *dry, out)
	case "security":
		if len(args) != 4 || (args[3] != "on" && args[3] != "off") {
			return fmt.Errorf("usage: registra security <round-id> <app> on|off")
		}
		st, err := openStore(cfg.db)
		if err != nil {
			return err
		}
		defer st.Close()
		st.reporting = cfg.central.Enabled()
		n, err := st.setSecurity(context.Background(), args[1], args[2], args[3] == "on")
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("no item %s in round %s", args[2], args[1])
		}
		fmt.Fprintf(out, "%d item(s) of %s in %s: security %s\n", n, args[2], args[1], args[3])
		return nil
	case "report-all":
		if !cfg.central.Enabled() {
			return fmt.Errorf("report-all: no central platform set (vigia_central in registra.yaml)")
		}
		st, err := openStore(cfg.db)
		if err != nil {
			return err
		}
		defer st.Close()
		st.reporting = true
		n, err := st.reportAll(context.Background())
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%d round(s) queued for %s; the server sends them\n", n, cfg.central.URL)
		return nil
	case "import-sqlite":
		if len(args) != 2 {
			return fmt.Errorf("usage: registra import-sqlite <updates.db>")
		}
		st, err := openStore(cfg.db)
		if err != nil {
			return err
		}
		defer st.Close()
		return st.importSQLite(args[1], out)
	}
	return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
}
