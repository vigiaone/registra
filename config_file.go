package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
	"gitlab.gutocarvalho.net/open/base/goweb/feedback"
	"gitlab.gutocarvalho.net/open/base/goweb/metrics"
	"gitlab.gutocarvalho.net/open/base/goweb/release"
	"go.yaml.in/yaml/v4"
)

// registra.yaml (decisions 0007 and 0010): every setting that is not a secret, in one file the
// pipeline writes, named by REGISTRA_CONFIG. Each key stands for one REGISTRA_* variable and goes
// through the same checks (loadConfigFrom, and goweb's auth.FromEnv for the sign-in); since
// 0.12.0 the file is the only place a setting comes from: a former setting variable in the
// environment refuses the start, naming the variable and its key (checkEnv). Secrets are never
// in the file: an unknown key, a secret included, is refused.
//
// Only in the environment: where the app listens (REGISTRA_LISTEN), its data (REGISTRA_DATA_DIR,
// REGISTRA_DB, where the file's last good copy lives, REGISTRA_AUTH_DB), REGISTRA_CONFIG, the secrets
// (REGISTRA_SECRET, REGISTRA_CLIENT_SECRET, REGISTRA_MASTODON_TOKEN) and the variables a *_env key
// names (vigia_central.token_env; client_id_env and client_secret_env in the providers file).
//
//	base_url: https://registra.bolha.io
//	lang: pt
//	family: bolha
//	texts:                              # optional: whose release log this is, in its own words
//	  pt: {hero_a: O que mudou, hero_b: na bolha}
//	feed_id_base: https://updates.bolha.io
//	link_domains: [bolha.us, bolha.io]  # the domains an item's address may be on; left out = any
//	trusted_proxies: [172.18.0.1]       # whose X-Forwarded-For the draft API's limit believes
//	sign_in:
//	  instance: https://bolha.us
//	  client_id: abc123                 # the Mastodon app's id (its secret: REGISTRA_CLIENT_SECRET)
//	  roles: [Fundador=admin, Magos=editor, Sábios, Protetores]
//	  providers_file: /config/auth.yaml # goweb's providers file instead of the three above
//	  sessions_file: /data/sessions.json
//	posting:
//	  instance: https://bolha.us
//	  visibility: public
//	  tags: ["#bolhaverso"]
//	  max_chars: 2400
//	vigia_central:                      # optional: send the published rounds to a central platform
//	  url: https://central.example
//	  token_env: VIGIA_CENTRAL_TOKEN    # the variable that holds the token, never the token
//	instance_name: registra-1           # which installation, for the platform
//	metrics:
//	  listen: ":9090"                   # optional: /metrics, on a port of its own, never a public one
//
// The app reads the file again every 30 s. The posting settings (visibility, tags, max_chars)
// change at once; the others need a restart, and /api/v1/config lists them until then. A file
// that does not load is refused and the last good one stays (kept in the database, so a
// restart with a broken file still starts).

type fileConfig struct {
	BaseURL     *string                      `yaml:"base_url"`
	Lang        *string                      `yaml:"lang"`
	Family      *string                      `yaml:"family"`
	Texts       map[string]map[string]string `yaml:"texts"` // texts.go: language, key, text
	FeedIDBase  *string                      `yaml:"feed_id_base"`
	LinkDomains []string                     `yaml:"link_domains"`
	Proxies     []string                     `yaml:"trusted_proxies"`
	SignIn      *fileSignIn                  `yaml:"sign_in"`
	Posting     *filePosting                 `yaml:"posting"`
	// Metrics: the /metrics listener (goweb metrics, its decision 0018)
	Metrics metrics.Config `yaml:"metrics"`
	// Feedback: the links to report a problem or ask for a feature (goweb feedback, its decision 0029)
	Feedback feedback.Config `yaml:"feedback"`
	// Updates: the daily lookup of new versions (goweb release, its decision 0022)
	Updates release.Config `yaml:"updates"`

	// report.go: vigia_central
	reportFileKeys `yaml:",inline"` // remove this line with report.go
}

// fileParses read an optional part's keys (report.go: vigia_central), in parseConfigFile's
// order; their errors count like the others'.
var fileParses []func(fc fileConfig, f fileSettings) error

type fileSignIn struct {
	Instance      *string  `yaml:"instance"`
	ClientID      *string  `yaml:"client_id"`
	Roles         []string `yaml:"roles"`
	ProvidersFile *string  `yaml:"providers_file"`
	SessionsFile  *string  `yaml:"sessions_file"`
}

type filePosting struct {
	Instance   *string  `yaml:"instance"`
	Visibility *string  `yaml:"visibility"`
	Tags       []string `yaml:"tags"`
	MaxChars   *int     `yaml:"max_chars"`
	Markdown   *bool    `yaml:"markdown"`
	Account    *string  `yaml:"account"`
}

// fileKeys: each file key and the variable it stands for, in the file's order.
var fileKeys = []struct{ key, env string }{
	{"base_url", "REGISTRA_BASE_URL"},
	{"lang", "REGISTRA_LANG"},
	{"family", "REGISTRA_FAMILY"},
	{"texts", "REGISTRA_TEXTS"},
	{"feed_id_base", "REGISTRA_FEED_ID_BASE"},
	{"link_domains", "REGISTRA_LINK_DOMAINS"},
	{"trusted_proxies", "REGISTRA_TRUSTED_PROXIES"},
	{"sign_in.instance", "REGISTRA_INSTANCE"},
	{"sign_in.client_id", "REGISTRA_CLIENT_ID"},
	{"sign_in.roles", "REGISTRA_ROLES"},
	{"sign_in.providers_file", "REGISTRA_AUTH_CONFIG"},
	{"sign_in.sessions_file", "REGISTRA_SESSIONS_FILE"},
	{"posting.instance", "REGISTRA_MASTODON_INSTANCE"},
	{"posting.visibility", "REGISTRA_POST_VISIBILITY"},
	{"posting.tags", "REGISTRA_POST_TAGS"},
	{"posting.max_chars", "REGISTRA_MAX_CHARS"},
	{"posting.markdown", "REGISTRA_POST_MARKDOWN"},
	{"posting.account", "REGISTRA_POST_ACCOUNT"},
	{"metrics.listen", "REGISTRA_METRICS_LISTEN"},
	{"feedback.show", "REGISTRA_FEEDBACK_SHOW"},
	{"feedback.url", "REGISTRA_FEEDBACK_URL"},
	{"feedback.help", "REGISTRA_FEEDBACK_HELP"},
	{"updates.check", "REGISTRA_UPDATES_CHECK"},
	// the optional parts append theirs (report.go: vigia_central.*)
}

// liveKeys change without a restart.
var liveKeys = []string{"posting.visibility", "posting.tags", "posting.max_chars", "posting.markdown"}

// noFileKey: goweb sign-in variables registra.yaml has no key for. They were read from the
// environment before 0.12.0; now the providers file (sign_in.providers_file) says these things.
var noFileKey = []string{"REGISTRA_AUTH", "REGISTRA_SESSION_TTL", "REGISTRA_GLOBAL_ADMINS",
	"REGISTRA_OIDC_ISSUER", "REGISTRA_OIDC_SCOPES", "REGISTRA_OIDC_ROLES_CLAIM", "REGISTRA_OIDC_ORG_ROLES_CLAIM",
	"REGISTRA_OIDC_ROLES_ORG", "REGISTRA_OIDC_END_SESSION", "REGISTRA_OIDC_PROMPT", "REGISTRA_USERS_FILE", "REGISTRA_TOTP_LEVEL"}

// isSetting: a setting variable, which only the file sets (or, without a key, nothing does).
func isSetting(name string) bool {
	if slices.Contains(noFileKey, name) {
		return true
	}
	for _, k := range fileKeys {
		if k.env == name {
			return true
		}
	}
	return false
}

// fileSettings are the variables the file sets, by name.
type fileSettings map[string]string

// over is what loadConfigFrom reads: a setting from the file alone (empty when the file leaves
// it out), anything else from getenv: where the app runs, the secrets, and the variables a
// *_env key names (even when one is named like a former setting, as REGISTRA_CLIENT_ID by
// production's providers file).
func (f fileSettings) over(getenv func(string) string) func(string) string {
	named := f.envNames()
	return func(k string) string {
		if isSetting(k) && !named[k] {
			return f[k]
		}
		return getenv(k)
	}
}

// envNames are the variables the file's *_env keys name: vigia_central.token_env, and
// client_id_env / client_secret_env in the providers file (read loosely here; auth.FromEnv
// reads it strictly, so a file it can't read is reported there). A name that is a setting
// never counts, so no *_env key can move a setting back to the environment; the exception is
// REGISTRA_CLIENT_ID, the sign-in app's id, which providers files name.
func (f fileSettings) envNames() map[string]bool {
	out := map[string]bool{}
	for _, k := range f.envKeys() {
		if !isSetting(k.name) || k.name == "REGISTRA_CLIENT_ID" {
			out[k.name] = true
		}
	}
	return out
}

// envKey is one *_env key of the file or the providers file and the variable it names.
type envKey struct{ key, name string }

// envKeys lists them as written: vigia_central.token_env, and each provider's client_id_env
// and client_secret_env (the providers file read loosely: auth.FromEnv reads it strictly).
func (f fileSettings) envKeys() []envKey {
	var out []envKey
	if n := f["REGISTRA_VIGIA_CENTRAL_TOKEN_ENV"]; n != "" {
		out = append(out, envKey{"vigia_central.token_env", n})
	}
	path := f["REGISTRA_AUTH_CONFIG"]
	if path == "" {
		return out
	}
	data, err := auth.ReadConfigFile(path)
	if err != nil {
		return out
	}
	var doc struct {
		Auth struct {
			Providers []struct {
				ID              string `yaml:"id"`
				ClientIDEnv     string `yaml:"client_id_env"`
				ClientSecretEnv string `yaml:"client_secret_env"`
			} `yaml:"providers"`
		} `yaml:"auth"`
	}
	if yaml.Unmarshal(data, &doc) != nil {
		return out
	}
	for i, p := range doc.Auth.Providers {
		where := fmt.Sprintf("sign_in.providers_file: provider %d", i+1)
		if p.ID != "" {
			where = "sign_in.providers_file: provider " + p.ID
		}
		if n := strings.TrimSpace(p.ClientIDEnv); n != "" {
			out = append(out, envKey{where + " client_id_env", n})
		}
		if n := strings.TrimSpace(p.ClientSecretEnv); n != "" {
			out = append(out, envKey{where + " client_secret_env", n})
		}
	}
	return out
}

// oldPrefix started registra's variables up to 0.12 (as updates; decision 0011).
const oldPrefix = "UPDATES_"

// newName is an old variable's name under envPrefix.
func newName(old string) string { return envPrefix + strings.TrimPrefix(old, oldPrefix) }

// checkOldNames refuses every UPDATES_* variable set in the environment (1.0.0, decision
// 0011): nothing reads them any more, so one left behind would be silently ignored. Each is
// named with what replaces it, never with its value; an empty one counts as unset.
func checkOldNames(environ []string) error {
	var found []string
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, oldPrefix) || strings.TrimSpace(value) == "" {
			continue
		}
		found = append(found, oldNameMessage(name))
	}
	if len(found) == 0 {
		return nil
	}
	slices.Sort(found)
	return fmt.Errorf("%s (registra 1.0.0 reads REGISTRA_* names only)", strings.Join(found, "; "))
}

// oldNameMessage: rename it, or, for a former setting, where it lives now.
func oldNameMessage(old string) string {
	n := newName(old)
	switch {
	case slices.Contains(noFileKey, n):
		return old + " is no longer read: say it in the providers file (sign_in.providers_file)"
	case isSetting(n) && n != "REGISTRA_CLIENT_ID": // the client id is also a providers file's variable
		return old + " is no longer read: set " + keyOf(n) + " in registra.yaml"
	}
	return old + " is no longer read: rename it to " + n
}

// checkOldEnvKeys refuses a *_env key that names an UPDATES_* variable: the variable would be
// refused at start, so the key must name its new name (and the environment hold it).
func (f fileSettings) checkOldEnvKeys() error {
	var found []string
	for _, k := range f.envKeys() {
		if strings.HasPrefix(k.name, oldPrefix) {
			found = append(found, k.key+" names "+k.name+", which is no longer read: rename it to "+newName(k.name)+" (in the file and in the environment)")
		}
	}
	if len(found) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(found, "; "))
}

// checkEnv refuses a former setting variable in the environment (0.12.0, decision 0010): the
// file is the only place for it. The message names each variable and where it goes now, never
// a value. An empty variable counts as unset; one a *_env key names is not a setting.
func checkEnv(f fileSettings, lookup func(string) (string, bool)) error {
	// the providers file names variables the list below would otherwise refuse: if it can't be
	// read, say that first (key and path only)
	if path := f["REGISTRA_AUTH_CONFIG"]; path != "" {
		if _, err := auth.ReadConfigFile(path); err != nil {
			return fmt.Errorf("sign_in.providers_file: cannot read %s (remove the key to sign in with sign_in.instance, client_id and roles)", path)
		}
	}
	if err := f.checkOldEnvKeys(); err != nil {
		return err
	}
	named := f.envNames()
	var found []string
	set := func(name string) bool {
		v, ok := lookup(name)
		return ok && strings.TrimSpace(v) != "" && !named[name]
	}
	for _, k := range fileKeys {
		if set(k.env) {
			found = append(found, k.env+" -> "+k.key)
		}
	}
	for _, name := range noFileKey {
		if set(name) {
			found = append(found, name+" -> the providers file (sign_in.providers_file)")
		}
	}
	if len(found) == 0 {
		return nil
	}
	return fmt.Errorf("settings are read only from registra.yaml (REGISTRA_CONFIG) since 0.12.0; remove from the environment and set in the file: %s",
		strings.Join(found, ", "))
}

// keys are the file keys it sets, in the file's order.
func (f fileSettings) keys() []string {
	var out []string
	for _, k := range fileKeys {
		if _, ok := f[k.env]; ok {
			out = append(out, k.key)
		}
	}
	return out
}

// parseConfigFile decodes the file (strict) and checks every value the way the variables are
// checked; errors name the file's keys, never a value.
func parseConfigFile(data []byte) (fileSettings, error) {
	var fc fileConfig
	if err := confkit.Decode(data, &fc); err != nil {
		return nil, err
	}
	f := fileSettings{}
	str := func(env string, v *string) error {
		if v == nil {
			return nil
		}
		if strings.TrimSpace(*v) == "" {
			return fmt.Errorf("%s: empty (leave the key out instead)", keyOf(env))
		}
		f[env] = strings.TrimSpace(*v)
		return nil
	}
	errs := []error{str("REGISTRA_BASE_URL", fc.BaseURL), str("REGISTRA_LANG", fc.Lang),
		str("REGISTRA_FAMILY", fc.Family), str("REGISTRA_FEED_ID_BASE", fc.FeedIDBase)}
	if fc.Texts != nil {
		own, err := encodeTexts(fc.Texts)
		errs = append(errs, err)
		f["REGISTRA_TEXTS"] = own
	}
	if fc.LinkDomains != nil {
		for _, d := range fc.LinkDomains {
			if strings.ContainsAny(d, " ,") || strings.TrimSpace(d) == "" {
				errs = append(errs, fmt.Errorf("link_domains: one domain per entry"))
				break
			}
		}
		f["REGISTRA_LINK_DOMAINS"] = strings.Join(fc.LinkDomains, ",")
	}
	if fc.Proxies != nil {
		for _, p := range fc.Proxies {
			if strings.ContainsAny(p, " ,") || strings.TrimSpace(p) == "" {
				errs = append(errs, fmt.Errorf("trusted_proxies: one address or CIDR per entry"))
				break
			}
		}
		f["REGISTRA_TRUSTED_PROXIES"] = strings.Join(fc.Proxies, ",")
	}
	if fc.SignIn != nil {
		errs = append(errs, str("REGISTRA_INSTANCE", fc.SignIn.Instance), str("REGISTRA_CLIENT_ID", fc.SignIn.ClientID),
			str("REGISTRA_AUTH_CONFIG", fc.SignIn.ProvidersFile), str("REGISTRA_SESSIONS_FILE", fc.SignIn.SessionsFile))
		if fc.SignIn.Roles != nil {
			for _, r := range fc.SignIn.Roles {
				if strings.Contains(r, ",") || strings.TrimSpace(r) == "" {
					errs = append(errs, fmt.Errorf("sign_in.roles: one role per entry, as Name or Name=level"))
					break
				}
			}
			f["REGISTRA_ROLES"] = strings.Join(fc.SignIn.Roles, ",")
		}
	}
	for _, parse := range fileParses {
		errs = append(errs, parse(fc, f))
	}
	if fc.Posting != nil {
		errs = append(errs, str("REGISTRA_MASTODON_INSTANCE", fc.Posting.Instance), str("REGISTRA_POST_VISIBILITY", fc.Posting.Visibility),
			str("REGISTRA_POST_ACCOUNT", fc.Posting.Account))
		if fc.Posting.Tags != nil {
			for _, t := range fc.Posting.Tags {
				if strings.ContainsAny(t, " ,") {
					errs = append(errs, fmt.Errorf("posting.tags: one hashtag per entry"))
					break
				}
			}
			f["REGISTRA_POST_TAGS"] = strings.Join(fc.Posting.Tags, " ")
		}
		if fc.Posting.MaxChars != nil {
			f["REGISTRA_MAX_CHARS"] = strconv.Itoa(*fc.Posting.MaxChars)
		}
		if fc.Posting.Markdown != nil {
			f["REGISTRA_POST_MARKDOWN"] = strconv.FormatBool(*fc.Posting.Markdown)
		}
	}
	if fc.Metrics.Listen != "" {
		f["REGISTRA_METRICS_LISTEN"] = fc.Metrics.Listen
	}
	errs = append(errs, fc.Metrics.Check())
	if v := fc.Feedback.Show; v != nil {
		f["REGISTRA_FEEDBACK_SHOW"] = strconv.FormatBool(*v)
	}
	if v := fc.Feedback.URL; v != "" {
		f["REGISTRA_FEEDBACK_URL"] = v
	}
	if v := fc.Feedback.Help; v != "" {
		f["REGISTRA_FEEDBACK_HELP"] = v
	}
	errs = append(errs, fc.Feedback.Check())
	if fc.Updates.Check != nil {
		f["REGISTRA_UPDATES_CHECK"] = strconv.FormatBool(*fc.Updates.Check)
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	// the same checks as the variables, on the file's values alone
	only := f.over(func(string) string { return "" })
	if _, err := loadConfigFrom(only, false); err != nil {
		return nil, fileError(err)
	}
	if v, ok := f["REGISTRA_ROLES"]; ok {
		if _, err := auth.ParseRoles(v); err != nil {
			return nil, fmt.Errorf("sign_in.roles: %v", err)
		}
	}
	if v, ok := f["REGISTRA_BASE_URL"]; ok && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://127.0.0.1") {
		return nil, fmt.Errorf("base_url: an https URL")
	}
	for _, env := range []string{"REGISTRA_INSTANCE", "REGISTRA_FEED_ID_BASE"} {
		if v, ok := f[env]; ok && !strings.HasPrefix(v, "https://") {
			return nil, fmt.Errorf("%s: an https URL", keyOf(env))
		}
	}
	return f, nil
}

func keyOf(env string) string {
	for _, k := range fileKeys {
		if k.env == env {
			return k.key
		}
	}
	return env
}

// fileError says a variable's error in the file's words: "REGISTRA_LANG must be..." → "lang must be...".
// Longer names first, so REGISTRA_INSTANCE_NAME is not read as REGISTRA_INSTANCE.
func fileError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	keys := slices.Clone(fileKeys)
	slices.SortStableFunc(keys, func(a, b struct{ key, env string }) int { return len(b.env) - len(a.env) })
	for _, k := range keys {
		msg = strings.ReplaceAll(msg, k.env, k.key)
	}
	return fmt.Errorf("%s", msg)
}

// configFile is the server's view of registra.yaml: the reloader (nil when REGISTRA_CONFIG is not
// set: the commands run on the defaults; the server refuses to start), and the keys changed since start that wait for a restart.
type configFile struct {
	rl *confkit.Reloader[fileSettings]

	mu      sync.Mutex
	started fileSettings // what the running process was started with
	pending []string
}

// openConfigFile reads REGISTRA_CONFIG, if set, with the last good copy in the database.
func openConfigFile(st *store) (*configFile, error) {
	path := os.Getenv("REGISTRA_CONFIG")
	if path == "" {
		return &configFile{}, nil
	}
	rl, err := confkit.NewReloader(path, confkit.Options{LastGood: confkit.DBLastGood{DB: st.db.DB}, Settle: configSettle}, parseConfigFile)
	if err != nil {
		return nil, fmt.Errorf("REGISTRA_CONFIG %s: %v", path, err)
	}
	f, _ := rl.Current()
	return &configFile{rl: rl, started: f}, nil
}

// settings are the file's current values (none without a file).
func (c *configFile) settings() fileSettings {
	if c == nil || c.rl == nil {
		return fileSettings{}
	}
	f, _ := c.rl.Current()
	return f
}

// changed records a new file: the keys outside liveKeys that differ from the start wait for a
// restart.
func (c *configFile) changed(f fileSettings) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, k := range fileKeys {
		if slices.Contains(liveKeys, k.key) {
			continue
		}
		a, inA := c.started[k.env]
		b, inB := f[k.env]
		if a != b || inA != inB {
			out = append(out, k.key)
		}
	}
	c.pending = out
	return out
}

func (c *configFile) restartPending() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.pending)
}

// configEvery is how often the file is read again.
const configEvery = 30 * time.Second

// configSettle: confkit's wait before reading a changed file again (0: its default, 1 s; the
// tests turn it off).
var configSettle time.Duration

// applyConfig takes a new registra.yaml while running: the posting settings at once, the rest
// listed as waiting for a restart.
func (s *server) applyConfig(f fileSettings) {
	c, err := loadConfigFrom(f.over(os.Getenv), false)
	if err != nil { // parseConfigFile checked the file alone; the mix with the environment failed
		log.Printf("config: new file not applied: %v", fileError(err))
		return
	}
	s.setPosting(c)
	_, st := s.file.rl.Current()
	msg := fmt.Sprintf("config: %s (%s) applied: visibility %s, max_chars %d, tags %q", st.Path, st.Digest, c.visibility, c.maxChars, c.tags)
	if p := s.file.changed(f); len(p) > 0 {
		msg += "; restart to apply " + strings.Join(p, ", ")
	}
	log.Print(msg)
}

type apiConfigFile struct {
	Path           string   `json:"path"`
	Digest         string   `json:"digest,omitempty"`
	LoadedAt       *string  `json:"loaded_at"`
	FromLastGood   bool     `json:"from_last_good"`
	Refused        bool     `json:"refused"`
	RefusedAt      *string  `json:"refused_at"`
	Sets           []string `json:"sets"`
	RestartPending []string `json:"restart_pending"`
}

type apiSettings struct {
	BaseURL    string `json:"base_url"`
	Lang       string `json:"lang"`
	Family     string `json:"family"`
	FeedIDBase string `json:"feed_id_base,omitempty"`
	// LinkDomains: the domains an item's address may be on; empty = any public host
	LinkDomains []string `json:"link_domains"`
	SignIn      struct {
		Instance string   `json:"instance"`
		Roles    []string `json:"roles"`
	} `json:"sign_in"`
	Posting struct {
		Enabled    bool     `json:"enabled"`
		Instance   string   `json:"instance"`
		Visibility string   `json:"visibility"`
		Tags       []string `json:"tags"`
		MaxChars   int      `json:"max_chars"`
		Markdown   bool     `json:"markdown"`
	} `json:"posting"`
}

// GET /api/v1/config: the settings in force and registra.yaml's state (public, like the site:
// no secret is a setting; why a file was refused goes to the log only, never here).
func (s *server) apiConfig(w http.ResponseWriter, _ *http.Request) {
	var st apiSettings
	st.BaseURL, st.Lang, st.Family, st.FeedIDBase = s.cfg.baseURL, s.cfg.lang, s.cfg.family, s.cfg.feedIDBase
	st.SignIn.Instance = s.cfg.signIn
	st.LinkDomains = s.cfg.links
	if st.LinkDomains == nil {
		st.LinkDomains = []string{}
	}
	st.SignIn.Roles = []string{}
	for r := range strings.SplitSeq(s.cfg.roles, ",") {
		if r = strings.TrimSpace(r); r != "" {
			st.SignIn.Roles = append(st.SignIn.Roles, r)
		}
	}
	p := s.posting()
	st.Posting.Enabled, st.Posting.Instance, st.Posting.Visibility, st.Posting.MaxChars = s.masto.enabled(), s.cfg.instance, p.visibility, p.maxChars
	st.Posting.Markdown = !p.plain
	st.Posting.Tags = strings.Fields(p.tags)
	if st.Posting.Tags == nil {
		st.Posting.Tags = []string{}
	}
	var file *apiConfigFile
	if s.file != nil && s.file.rl != nil {
		f, cs := s.file.rl.Current()
		file = &apiConfigFile{Path: cs.Path, Digest: cs.Digest, LoadedAt: api.Time(cs.LoadedAt), FromLastGood: cs.FromLastGood,
			Refused: cs.Err != nil, Sets: f.keys(), RestartPending: s.file.restartPending()}
		if cs.Err != nil {
			file.RefusedAt = api.Time(cs.ErrAt)
		}
		if file.Sets == nil {
			file.Sets = []string{}
		}
		if file.RestartPending == nil {
			file.RestartPending = []string{}
		}
	}
	api.JSON(w, http.StatusOK, struct {
		Version  string         `json:"version"`
		File     *apiConfigFile `json:"file"`
		Settings apiSettings    `json:"settings"`
	}{version, file, st})
}
