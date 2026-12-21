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
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

// registra.yaml (decision 0007): the app's global settings in one file, written by the
// pipeline. Each key stands for one UPDATES_* variable and goes through the same checks; a key
// the file sets wins over the variable. Secrets (the session secret, the sign-in app, the
// official account's token) are never in the file: an unknown key, a secret included, is
// refused. Where the app listens, its data directory and its database stay in the environment.
//
//	base_url: https://registra.bolha.io
//	lang: pt
//	family: bolha
//	feed_id_base: https://updates.bolha.io
//	link_domains: [bolha.us, bolha.io]  # the domains an item's address may be on; left out = any
//	sign_in:
//	  instance: https://bolha.us
//	  roles: [Fundador=admin, Magos=editor, Sábios, Protetores]
//	posting:
//	  instance: https://bolha.us
//	  visibility: public
//	  tags: ["#bolhaverso"]
//	  max_chars: 2400
//	vigia_central:                      # optional: send the published rounds to a central platform
//	  url: https://central.example
//	  token_env: VIGIA_CENTRAL_TOKEN    # the variable that holds the token, never the token
//
// The app reads the file again every 30 s. The posting settings (visibility, tags, max_chars)
// change at once; the others need a restart, and /api/v1/config lists them until then. A file
// that does not load is refused and the last good one stays (kept in the database, so a
// restart with a broken file still starts).

type fileConfig struct {
	BaseURL     *string      `yaml:"base_url"`
	Lang        *string      `yaml:"lang"`
	Family      *string      `yaml:"family"`
	FeedIDBase  *string      `yaml:"feed_id_base"`
	LinkDomains []string     `yaml:"link_domains"`
	SignIn      *fileSignIn  `yaml:"sign_in"`
	Posting     *filePosting `yaml:"posting"`
	// vigia_central: reporting to a central platform (goweb/report)
	VigiaCentral *report.Settings `yaml:"vigia_central"`
}

type fileSignIn struct {
	Instance *string  `yaml:"instance"`
	Roles    []string `yaml:"roles"`
}

type filePosting struct {
	Instance   *string  `yaml:"instance"`
	Visibility *string  `yaml:"visibility"`
	Tags       []string `yaml:"tags"`
	MaxChars   *int     `yaml:"max_chars"`
}

// fileKeys: each file key and the variable it stands for, in the file's order.
var fileKeys = []struct{ key, env string }{
	{"base_url", "UPDATES_BASE_URL"},
	{"lang", "UPDATES_LANG"},
	{"family", "UPDATES_FAMILY"},
	{"feed_id_base", "UPDATES_FEED_ID_BASE"},
	{"link_domains", "UPDATES_LINK_DOMAINS"},
	{"sign_in.instance", "UPDATES_INSTANCE"},
	{"sign_in.roles", "UPDATES_ROLES"},
	{"posting.instance", "UPDATES_MASTODON_INSTANCE"},
	{"posting.visibility", "UPDATES_POST_VISIBILITY"},
	{"posting.tags", "UPDATES_POST_TAGS"},
	{"posting.max_chars", "UPDATES_MAX_CHARS"},
	{"vigia_central.url", "UPDATES_VIGIA_CENTRAL_URL"},
	{"vigia_central.token_env", "UPDATES_VIGIA_CENTRAL_TOKEN_ENV"},
}

// liveKeys change without a restart.
var liveKeys = []string{"posting.visibility", "posting.tags", "posting.max_chars"}

// fileSettings are the variables the file sets, by name.
type fileSettings map[string]string

// over is getenv with the file's values first.
func (f fileSettings) over(getenv func(string) string) func(string) string {
	return func(k string) string {
		if v, ok := f[k]; ok {
			return v
		}
		return getenv(k)
	}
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
	errs := []error{str("UPDATES_BASE_URL", fc.BaseURL), str("UPDATES_LANG", fc.Lang),
		str("UPDATES_FAMILY", fc.Family), str("UPDATES_FEED_ID_BASE", fc.FeedIDBase)}
	if fc.LinkDomains != nil {
		for _, d := range fc.LinkDomains {
			if strings.ContainsAny(d, " ,") || strings.TrimSpace(d) == "" {
				errs = append(errs, fmt.Errorf("link_domains: one domain per entry"))
				break
			}
		}
		f["UPDATES_LINK_DOMAINS"] = strings.Join(fc.LinkDomains, ",")
	}
	if fc.SignIn != nil {
		errs = append(errs, str("UPDATES_INSTANCE", fc.SignIn.Instance))
		if fc.SignIn.Roles != nil {
			for _, r := range fc.SignIn.Roles {
				if strings.Contains(r, ",") || strings.TrimSpace(r) == "" {
					errs = append(errs, fmt.Errorf("sign_in.roles: one role per entry, as Name or Name=level"))
					break
				}
			}
			f["UPDATES_ROLES"] = strings.Join(fc.SignIn.Roles, ",")
		}
	}
	if fc.VigiaCentral != nil {
		if err := fc.VigiaCentral.Check("vigia_central"); err != nil {
			errs = append(errs, err)
		} else if fc.VigiaCentral.Enabled() {
			f["UPDATES_VIGIA_CENTRAL_URL"] = fc.VigiaCentral.URL
			f["UPDATES_VIGIA_CENTRAL_TOKEN_ENV"] = fc.VigiaCentral.TokenEnv
		}
	}
	if fc.Posting != nil {
		errs = append(errs, str("UPDATES_MASTODON_INSTANCE", fc.Posting.Instance), str("UPDATES_POST_VISIBILITY", fc.Posting.Visibility))
		if fc.Posting.Tags != nil {
			for _, t := range fc.Posting.Tags {
				if strings.ContainsAny(t, " ,") {
					errs = append(errs, fmt.Errorf("posting.tags: one hashtag per entry"))
					break
				}
			}
			f["UPDATES_POST_TAGS"] = strings.Join(fc.Posting.Tags, " ")
		}
		if fc.Posting.MaxChars != nil {
			f["UPDATES_MAX_CHARS"] = strconv.Itoa(*fc.Posting.MaxChars)
		}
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
	if v, ok := f["UPDATES_ROLES"]; ok {
		if _, err := auth.ParseRoles(v); err != nil {
			return nil, fmt.Errorf("sign_in.roles: %v", err)
		}
	}
	if v, ok := f["UPDATES_BASE_URL"]; ok && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://127.0.0.1") {
		return nil, fmt.Errorf("base_url: an https URL")
	}
	for _, env := range []string{"UPDATES_INSTANCE", "UPDATES_FEED_ID_BASE"} {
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

// fileError says a variable's error in the file's words: "UPDATES_LANG must be..." → "lang must be...".
func fileError(err error) error {
	msg := err.Error()
	for _, k := range fileKeys {
		msg = strings.ReplaceAll(msg, k.env, k.key)
	}
	return fmt.Errorf("%s", msg)
}

// configFile is the server's view of registra.yaml: the reloader (nil when UPDATES_CONFIG is not
// set), and the keys changed since start that wait for a restart.
type configFile struct {
	rl *confkit.Reloader[fileSettings]

	mu      sync.Mutex
	started fileSettings // what the running process was started with
	pending []string
}

// openConfigFile reads UPDATES_CONFIG, if set, with the last good copy in the database.
func openConfigFile(st *store) (*configFile, error) {
	path := os.Getenv("UPDATES_CONFIG")
	if path == "" {
		return &configFile{}, nil
	}
	rl, err := confkit.NewReloader(path, confkit.Options{LastGood: confkit.DBLastGood{DB: st.db.DB}, Settle: configSettle}, parseConfigFile)
	if err != nil {
		return nil, fmt.Errorf("UPDATES_CONFIG %s: %v", path, err)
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
		log.Printf("config: new file not applied: %v", err)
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
