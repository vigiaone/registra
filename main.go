// registra is a release log for your services: each batch of upgrades becomes a round, sent as a
// draft by the agent that did the work, and published by a person to the site and, as one post,
// to a Mastodon account. See README.md.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"gitlab.gutocarvalho.net/open/base/goweb/apidocs"
	"gitlab.gutocarvalho.net/open/base/goweb/feedback"
	"gitlab.gutocarvalho.net/open/base/goweb/logkit"
	"gitlab.gutocarvalho.net/open/base/goweb/metrics"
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
	"gitlab.gutocarvalho.net/open/base/goweb/auth/authdb"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
	"gitlab.gutocarvalho.net/open/base/goweb/probe"
	"gitlab.gutocarvalho.net/open/base/goweb/release"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed assets
var assetFS embed.FS

// config holds every setting: registra.yaml's (config_file.go, decision 0010) and the few the
// environment holds (where it listens, its data, the secrets).
type config struct {
	listen     string                       // address to listen on, host:port; ":8080" listens on every address
	lang       string                       // language when the browser asks for neither pt nor en; also the feeds'
	family     string                       // bolha (yellow) or gcn (red): the look, see VISUAL.md
	texts      map[string]map[string]string // the texts of the pages and feeds, with the installation's own (texts.go)
	dataDir    string                       // the draft tokens (and the SQLite file when db is not set)
	authDB     string                       // REGISTRA_AUTH_DB: the draft tokens and ended sessions in a database (several replicas)
	db         string                       // a postgres:// DSN, or a SQLite file path (default <dataDir>/updates.db)
	proxies    []netip.Prefix               // whose X-Forwarded-For the draft API's failure limit believes
	baseURL    string                       // public URL, no trailing slash (links in posts and feeds)
	maxChars   int                          // the instance's post limit
	plain      bool                         // the post goes out as plain text, for an instance that does not render Markdown
	instance   string                       // the Mastodon instance of the official account
	account    string                       // the posting account's name, for the footer; empty = not shown
	token      string                       // the official account's token; empty = posting off
	visibility string
	feedIDBase string   // base of the feed entry ids; kept on the first domain so readers see no repeats
	tags       string   // hashtags that close every post, space separated; empty = none
	links      []string // link_domains: the domains an item's address may be on; empty = any
	roles      string   // sign_in.roles as given (shown by /api/v1/config)
	signIn     string   // sign_in.instance (shown by /api/v1/config)
	auth       auth.Config
	updates    bool            // updates.check: look up new versions once a day
	metrics    metrics.Config  // metrics.listen: the /metrics listener; off when empty
	feedback   feedback.Config // the links to report a problem

	// report.go: vigia_central and instance_name
	reportConfig // remove this line with report.go
}

// Optional parts plug in from their own file's init (report.go does), so removing a part is
// deleting its file and the lines marked "remove this line with report.go"; nothing else
// calls it.
var (
	// more settings, read in loadConfigFrom
	configLoads []func(c *config, get func(string) string) error
	// when the server starts
	serveStarts []func(ctx context.Context, cfg config, st *store) error
	// a command that changes rounds opened st (import-mastodon, security)
	commandStores []func(cfg config, st *store)
	// more one-off commands, by name
	commands = map[string]func(cfg config, args []string, out io.Writer) error{}
)

// envPrefix starts every variable registra reads (REGISTRA_ since 1.0.0, decision 0011; it was
// UPDATES_, which refuses start: checkOldNames). It names variables only: the identities
// production depends on (cookies, token prefix, files, database) never follow it
// (TestProductionIdentity).
const envPrefix = "REGISTRA_"

// authApp is goweb's App, which names the sign-in cookies (__Host-updates...) and is mixed into
// their signature. auth.FromEnv derives it from the prefix; it stays the name the cookies had
// before the rename, so the sessions open survive it (decision 0011).
const authApp = "updates"

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// dbTarget is where the database is: REGISTRA_DB, or updates.db in REGISTRA_DATA_DIR. Only the
// environment sets it (the database holds registra.yaml's last good copy).
func dbTarget(get func(string) string) string {
	if v := get("REGISTRA_DB"); v != "" {
		return v
	}
	dir := get("REGISTRA_DATA_DIR")
	if dir == "" {
		dir = "data"
	}
	return filepath.Join(dir, "updates.db")
}

// loadConfigFrom reads the settings through get, by their variable names: fileSettings.over
// gives the file's values for the settings and the environment for the rest (decision 0010).
// withAuth: the web server needs sign-in; the commands don't. Its errors name variables;
// fileError says them as the file's keys.
func loadConfigFrom(get func(string) string, withAuth bool) (config, error) {
	env := func(key, fallback string) string {
		if v := get(key); v != "" {
			return v
		}
		return fallback
	}
	c := config{
		listen:     env("REGISTRA_LISTEN", ":8080"),
		lang:       env("REGISTRA_LANG", "pt"),
		family:     env("REGISTRA_FAMILY", "gcn"),
		dataDir:    env("REGISTRA_DATA_DIR", "data"),
		baseURL:    strings.TrimRight(env("REGISTRA_BASE_URL", ""), "/"),
		instance:   strings.TrimRight(get("REGISTRA_MASTODON_INSTANCE"), "/"),
		account:    strings.TrimPrefix(get("REGISTRA_POST_ACCOUNT"), "@"),
		token:      strings.TrimSpace(get("REGISTRA_MASTODON_TOKEN")),
		visibility: env("REGISTRA_POST_VISIBILITY", "public"),
		metrics:    metrics.Config{Listen: get("REGISTRA_METRICS_LISTEN")},
		feedback:   feedbackConfig(get("REGISTRA_FEEDBACK_SHOW"), get("REGISTRA_FEEDBACK_URL"), get("REGISTRA_FEEDBACK_HELP")),
		updates:    get("REGISTRA_UPDATES_CHECK") != "false",
	}
	c.db = dbTarget(get)
	c.authDB = strings.TrimSpace(get(authDBEnv))
	c.feedIDBase = strings.TrimRight(get("REGISTRA_FEED_ID_BASE"), "/")
	c.roles, c.signIn = get("REGISTRA_ROLES"), strings.TrimRight(get("REGISTRA_INSTANCE"), "/")
	var err error
	if c.texts, err = siteTexts(get("REGISTRA_TEXTS")); err != nil {
		return c, err
	}
	tags, err := parseTags(get("REGISTRA_POST_TAGS"))
	if err != nil {
		return c, err
	}
	c.tags = tags
	if c.family != "bolha" && c.family != "gcn" {
		return c, fmt.Errorf("REGISTRA_FAMILY must be bolha or gcn, got %q", c.family)
	}
	for _, t := range c.texts { // the post has one language, the installation's, whoever looks at it
		for _, f := range sectionOrder {
			if v, ok := c.texts[c.lang]["post_"+f]; ok {
				t["post_"+f] = v
			}
		}
	}
	if _, _, err := net.SplitHostPort(c.listen); err != nil {
		return c, fmt.Errorf("REGISTRA_LISTEN must be host:port or :port, got %q", c.listen)
	}
	if _, ok := translations[c.lang]; !ok {
		return c, fmt.Errorf("REGISTRA_LANG must be pt or en, got %q", c.lang)
	}
	if c.instance != "" && !strings.HasPrefix(c.instance, "https://") {
		return c, fmt.Errorf("REGISTRA_MASTODON_INSTANCE must be an https URL, got %q", c.instance)
	}
	if c.token != "" && c.instance == "" {
		return c, fmt.Errorf("REGISTRA_MASTODON_INSTANCE is required with REGISTRA_MASTODON_TOKEN: the https URL of the posting account's instance")
	}
	if c.account != "" && !accountRE.MatchString(c.account) {
		return c, fmt.Errorf("REGISTRA_POST_ACCOUNT must be the account's name alone, without the instance, like releases")
	}
	if c.links, err = parseLinkDomains(get("REGISTRA_LINK_DOMAINS")); err != nil {
		return c, err
	}
	switch c.visibility {
	case "public", "unlisted", "private", "direct":
	default:
		return c, fmt.Errorf("REGISTRA_POST_VISIBILITY must be public, unlisted, private or direct, got %q", c.visibility)
	}
	n, err := strconv.Atoi(env("REGISTRA_MAX_CHARS", "2400"))
	if err != nil || n < 200 || n > 100000 {
		return c, fmt.Errorf("REGISTRA_MAX_CHARS must be a number from 200 to 100000 (the instance's post limit)")
	}
	c.maxChars = n
	c.plain = env("REGISTRA_POST_MARKDOWN", "true") == "false"
	for _, load := range configLoads {
		if err := load(&c, get); err != nil {
			return c, err
		}
	}
	if c.proxies, err = auth.ParseProxies(get("REGISTRA_TRUSTED_PROXIES")); err != nil {
		return c, fmt.Errorf("REGISTRA_TRUSTED_PROXIES: %w", err)
	}
	if withAuth {
		if c.auth, err = auth.FromEnv(strings.TrimSuffix(envPrefix, "_"), get, c.dataDir); err != nil {
			return c, err
		}
		c.auth.App = authApp
		if err := noLocalAccounts(c.auth); err != nil {
			return c, err
		}
		c.baseURL = c.auth.BaseURL
	}
	return c, nil
}

// noLocalAccounts refuses goweb's local accounts (a local provider in the providers file). registra signs people in through Mastodon or OIDC only: it has no
// command to create local users, and nothing would end an account's tokens with it.
func noLocalAccounts(c auth.Config) error {
	for _, p := range append([]auth.Provider{c.Provider}, c.Providers...) {
		if _, ok := p.(*auth.Local); ok {
			return fmt.Errorf("REGISTRA_AUTH_CONFIG: local accounts are not supported here; sign in with mastodon or oidc")
		}
	}
	return nil
}

// hashtag is one Mastodon hashtag: # and then letters, digits or _.
var hashtag = regexp.MustCompile(`^#[\p{L}\p{N}_]+$`)

// parseTags checks REGISTRA_POST_TAGS (hashtags separated by spaces or commas) and gives them
// back separated by one space.
func parseTags(v string) (string, error) {
	tags := strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == ',' })
	for _, t := range tags {
		if !hashtag.MatchString(t) {
			return "", fmt.Errorf("REGISTRA_POST_TAGS must be hashtags like #bolhaverso, got %q", t)
		}
	}
	return strings.Join(tags, " "), nil
}

// healthURL is where the container healthcheck finds the server. It follows
// REGISTRA_LISTEN: a wildcard or empty host means "this machine".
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
	u, err := healthURL(env("REGISTRA_LISTEN", ":8080"))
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

// authDBEnv names the sign-in database; it holds a password, so a variable.
const authDBEnv = "REGISTRA_AUTH_DB"

// signInDB puts the draft tokens, ended sessions and failed sign-ins in target
// (REGISTRA_AUTH_DB) when it is set, so several replicas answer as one (decision 0012); without
// it they stay in the data directory. What the files hold comes in the first time. The server
// and the token command both go through here. Call close when done.
func signInDB(target string, ac *auth.Config, t *auth.Tokens) (close func(), err error) {
	if target == "" {
		return func() {}, nil
	}
	d, err := authdb.Setup(target, ac, t)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", authDBEnv, err)
	}
	return func() { d.SQL.Close() }, nil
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
	s.probes = probe.New()
	s.probes.Check("database", st.db.PingContext)
	s.setPosting(cfg)
	s.searches = make(chan struct{}, searchSlots)
	ac := cfg.auth
	var err error
	if s.close, err = signInDB(cfg.authDB, &ac, tk); err != nil {
		return nil, err
	}
	if ac.DB != nil { // without it nobody is signed in
		s.probes.Check("sign-in database", ac.DB.SQL.PingContext)
	}
	ac.Title, ac.Family, ac.Version = "registra", cfg.family, version
	ac.Lang = s.language
	ac.Feedback = func(lang string) feedback.View { return s.cfg.feedback.View("registra", version, lang) }
	ac.OnError = func(w http.ResponseWriter, r *http.Request, status int, key string) {
		p := s.newPage(w, r)
		p.Status, p.ErrKey, p.Public = status, key, false
		s.render(w, status, "error.html", p)
	}
	ac.OnEvent = func(_ *http.Request, e auth.Event) {
		log.Printf("auth %s %s:%s level=%v %s", e.Kind, e.Source, e.Account, e.Level, e.Detail)
	}
	if s.auth, err = auth.New(ac); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// usage grows with the optional parts' commands (report.go adds report-all).
var usage = `registra: a release log for your services.

  registra                      serve (settings: registra.yaml named by REGISTRA_CONFIG; secrets
                                in the environment: config.example.yaml, panel.env.example)
  registra -healthcheck         probe the local server (container healthcheck)
  registra token add <name> [--days N] | token list | token revoke <id>
                                draft tokens for agents (printed once)
  registra import-mastodon [-dry-run] [-accounts updates,atualizacoes]
                                import the "Updates" posts already on Mastodon
  registra security <round-id> <app> on|off
                                correct the security mark of a published item (site only)
  registra import-sqlite <updates.db>
                                copy a SQLite database into an empty PostgreSQL one (REGISTRA_DB)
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
	logkit.Init("registra", version) // one JSON object per line from here on (goweb 0018)
	// an UPDATES_* name first: UPDATES_DB left behind would otherwise open a SQLite file
	if err := checkOldNames(os.Environ()); err != nil {
		logkit.Fatal(err)
	}
	// the database first (only the environment says where): registra.yaml's last good copy lives there
	st, err := openStore(dbTarget(os.Getenv))
	if err != nil {
		logkit.Fatal(err)
	}
	defer st.Close()
	if os.Getenv("REGISTRA_CONFIG") == "" {
		logkit.Fatal(errors.New("REGISTRA_CONFIG is required: the path of registra.yaml, which holds every setting that is not a secret (config.example.yaml)"))
	}
	cf, err := openConfigFile(st)
	if err != nil {
		logkit.Fatal(err)
	}
	if err := checkEnv(cf.settings(), os.LookupEnv); err != nil {
		logkit.Fatal(err)
	}
	cfg, err := loadConfigFrom(cf.settings().over(os.Getenv), true)
	if err != nil {
		logkit.Fatal(fileError(err))
	}
	linkDomains = cfg.links // read by validate; set once, before serving (a change waits for a restart)
	tmpl, err := parseTemplates()
	if err != nil {
		logkit.Fatal(err)
	}
	s, err := newServer(cfg, st, tmpl)
	if err != nil {
		logkit.Fatal(err)
	}
	defer s.close()
	s.file = cf
	if cf.rl != nil {
		_, status := cf.rl.Current()
		if status.FromLastGood {
			log.Printf("config: %s refused (%v): running on the last good copy", status.Path, status.Err)
		} else {
			log.Printf("config: %s (%s), sets %s", status.Path, status.Digest, strings.Join(cf.settings().keys(), ", "))
		}
	}
	m := s.newMetrics()
	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           m.HTTP(s.routes()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second, // the Mastodon post has 20 s of it
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for _, start := range serveStarts { // optional parts (report.go)
		if err := start(ctx, cfg, st); err != nil {
			logkit.Fatal(err)
		}
	}
	if cf.rl != nil {
		go cf.rl.Run(ctx, configEvery, s.applyConfig, func(err error) { log.Printf("config: refused, the last good one stays: %v", err) })
	}
	if cfg.updates {
		s.latest = release.New("open/vigia", "registra")
		go s.latest.Run(ctx)
	}
	if err := m.Start(ctx, cfg.metrics.Listen); err != nil {
		logkit.Fatal(err)
	}
	log.Printf("registra %s listening on %s (posting %s)", version, cfg.listen, map[bool]string{true: "on", false: "off"}[s.masto.enabled()])
	if err := s.probes.Serve(ctx, srv); err != nil {
		logkit.Fatal(err)
	}
}

func runCommand(args []string, out io.Writer) error {
	// the commands read registra.yaml as it is now (no last good copy: they fail on a bad file);
	// without REGISTRA_CONFIG they run on the defaults
	if err := checkOldNames(os.Environ()); err != nil {
		return err
	}
	f := fileSettings{}
	if path := os.Getenv("REGISTRA_CONFIG"); path != "" {
		data, err := confkit.Read(path)
		if err != nil {
			return fmt.Errorf("REGISTRA_CONFIG: %v", err)
		}
		if f, err = parseConfigFile(data); err != nil {
			return fmt.Errorf("REGISTRA_CONFIG %s: %v", path, err)
		}
	}
	if err := checkEnv(f, os.LookupEnv); err != nil {
		return err
	}
	cfg, err := loadConfigFrom(f.over(os.Getenv), false)
	if err != nil {
		return fileError(err)
	}
	switch args[0] {
	case "token":
		if cfg.authDB == "" {
			if err := os.MkdirAll(cfg.dataDir, 0o700); err != nil {
				return err
			}
		}
		tk := draftTokens(cfg.dataDir)
		closeAuth, err := signInDB(cfg.authDB, &auth.Config{}, tk)
		if err != nil {
			return err
		}
		defer closeAuth()
		return auth.RunTokenCLI(tk, args[1:], out)
	case "import-mastodon":
		fs := flag.NewFlagSet("import-mastodon", flag.ContinueOnError)
		dry := fs.Bool("dry-run", false, "only report what would be imported")
		accts := fs.String("accounts", "updates,atualizacoes", "accounts to read, comma-separated")
		dbPath := fs.String("db", cfg.db, "the database: a postgres:// DSN or a SQLite file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if cfg.instance == "" {
			return fmt.Errorf("import-mastodon: set posting.instance in registra.yaml, the instance the accounts are on")
		}
		st, err := openStore(*dbPath)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, f := range commandStores { // queued here, sent by the server's reporter
			f(cfg, st)
		}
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
		for _, f := range commandStores {
			f(cfg, st)
		}
		n, err := st.setSecurity(context.Background(), args[1], args[2], args[3] == "on")
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("no item %s in round %s", args[2], args[1])
		}
		fmt.Fprintf(out, "%d item(s) of %s in %s: security %s\n", n, args[2], args[1], args[3])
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
	if cmd, ok := commands[args[0]]; ok { // optional parts (report.go: report-all)
		return cmd(cfg, args, out)
	}
	return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
}

// feedbackConfig is the file's feedback section: the links to report a problem (goweb feedback).
func feedbackConfig(show, url, help string) feedback.Config {
	on := show != "false"
	return feedback.Config{Show: &on, URL: url, Help: help}
}
