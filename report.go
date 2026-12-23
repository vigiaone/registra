package main

// Reporting to vigia, the family's central platform (goweb/report, its decision 0013): every
// change of what the public pages show queues the round, in the change's transaction, and the
// server's reporter sends the queue. Everything about it is in this file: its settings
// (vigia_central and instance_name in registra.yaml; the token in the variable token_env
// names), its queue table, the report-all command. Off without vigia_central.
//
// It plugs in through init below; nothing else calls it. To remove it: delete this file and
// report_test.go, the lines marked "remove this line with report.go" (config in main.go,
// fileConfig in config_file.go) and the commented keys in config.example.yaml and
// panel.env.example. An existing database keeps the goweb-report migration as
// applied, harmless.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/lease"
	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

func init() {
	// the queue table, after the app's own (migrations only append)
	optionalSQLite = append(optionalSQLite, report.Schema)
	optionalPG = append(optionalPG, report.PostgresMigrations...)
	fileKeys = append(fileKeys,
		struct{ key, env string }{"vigia_central.url", "REGISTRA_VIGIA_CENTRAL_URL"},
		struct{ key, env string }{"vigia_central.token_env", "REGISTRA_VIGIA_CENTRAL_TOKEN_ENV"},
		struct{ key, env string }{"instance_name", "REGISTRA_INSTANCE_NAME"})
	fileParses = append(fileParses, parseReportFile)
	configLoads = append(configLoads, loadReportConfig)
	serveStarts = append(serveStarts, startReporting)
	commandStores = append(commandStores, func(cfg config, st *store) {
		if cfg.central.Enabled() {
			st.queueRound = st.reportRound // queued here, sent by the server's reporter
		}
	})
	commands["report-all"] = reportAllCommand
	usage += `  registra report-all           queue every published round for the central platform
                                (vigia_central; the first time, or after the platform lost them)
`
}

// reportConfig is the reporting settings in config (embedded): off when the URL is empty.
type reportConfig struct {
	// central: reporting to a central platform (vigia_central in registra.yaml); off when the
	// URL is empty
	central      report.Settings
	instanceName string // instance_name: which installation, for the platform; default the host name
}

// loadReportConfig reads the reporting settings through get (loadConfigFrom).
func loadReportConfig(c *config, get func(string) string) error {
	c.central = report.Settings{URL: strings.TrimSpace(get("REGISTRA_VIGIA_CENTRAL_URL")), TokenEnv: strings.TrimSpace(get("REGISTRA_VIGIA_CENTRAL_TOKEN_ENV"))}
	if err := c.central.Check("REGISTRA_VIGIA_CENTRAL"); err != nil {
		return err
	}
	c.instanceName = get("REGISTRA_INSTANCE_NAME")
	if c.instanceName == "" {
		c.instanceName, _ = os.Hostname()
	}
	return nil
}

// reportFileKeys is registra.yaml's vigia_central (inline in fileConfig).
type reportFileKeys struct {
	// vigia_central: reporting to a central platform (goweb/report)
	VigiaCentral *report.Settings `yaml:"vigia_central"`
	// instance_name: which installation this is, for the platform (default: the host name)
	InstanceName *string `yaml:"instance_name"`
}

// parseReportFile turns vigia_central and instance_name into their variables (parseConfigFile).
func parseReportFile(fc fileConfig, f fileSettings) error {
	if fc.InstanceName != nil {
		if strings.TrimSpace(*fc.InstanceName) == "" {
			return fmt.Errorf("instance_name: empty (leave the key out instead)")
		}
		f["REGISTRA_INSTANCE_NAME"] = strings.TrimSpace(*fc.InstanceName)
	}
	if fc.VigiaCentral == nil {
		return nil
	}
	if err := fc.VigiaCentral.Check("vigia_central"); err != nil {
		return err
	}
	if fc.VigiaCentral.Enabled() {
		f["REGISTRA_VIGIA_CENTRAL_URL"] = fc.VigiaCentral.URL
		f["REGISTRA_VIGIA_CENTRAL_TOKEN_ENV"] = fc.VigiaCentral.TokenEnv
	}
	return nil
}

// newReporter turns reporting on when the settings name a central platform: the store queues
// every change of the public pages and the reporter sends it (goweb/report, its decision
// 0013). Nil when off. The token is read here, the only place that uses it.
func newReporter(cfg config, st *store, getenv func(string) string) (*report.Reporter, error) {
	if !cfg.central.Enabled() {
		return nil, nil
	}
	token, err := cfg.central.Token("vigia_central", getenv)
	if err != nil {
		return nil, err
	}
	r := &report.Reporter{Store: &report.Store{DB: st.db.DB}, URL: cfg.central.URL, Token: token, Component: "registra",
		AppVersion: version, Instance: cfg.instanceName, Log: func(m string) { log.Print(m) }}
	st.queueRound, st.kick = st.reportRound, r.Kick
	return r, nil
}

// startReporting runs the reporter with the server, when vigia_central is set.
func startReporting(ctx context.Context, cfg config, st *store) error {
	rep, err := newReporter(cfg, st, os.Getenv)
	if err != nil {
		return err
	}
	if rep != nil {
		// one replica sends at a time (decision 0012); a change made at another goes out within
		// the reporter's interval, 30 s
		go (&lease.Store{DB: st.db.DB}).Run(ctx, "report", time.Minute, rep.Run)
		log.Printf("report: sending the published rounds to %s", cfg.central.URL)
	}
	return nil
}

// reportAllCommand is `registra report-all`.
func reportAllCommand(cfg config, _ []string, out io.Writer) error {
	if !cfg.central.Enabled() {
		return fmt.Errorf("report-all: no central platform set (vigia_central in registra.yaml)")
	}
	st, err := openStore(cfg.db)
	if err != nil {
		return err
	}
	defer st.Close()
	n, err := st.reportAll(context.Background())
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%d round(s) queued for %s; the server sends them\n", n, cfg.central.URL)
	return nil
}

// reportRound queues a round's public state for the central platform, in tx: a published
// round as its page shows it, a retracted one as status and time only. Other states (draft,
// publishing, discarded) are never public and are not sent. It is the store's queueRound
// when reporting is on.
func (s *store) reportRound(ctx context.Context, tx rtx, id string) error {
	r, err := scanRound(tx.QueryRowContext(ctx, `SELECT `+roundCols+` FROM rounds r WHERE r.id = ?`, id))
	if err != nil {
		return err
	}
	var data report.RegistraRound
	at := r.PublishedAt
	switch r.Status {
	case statusPublished:
		data = report.RegistraRound{Status: r.Status, PublishedAt: r.PublishedAt.UTC(), Note: r.Note, NoteEN: r.NoteEN, PostURL: r.MastodonURL}
		rows, err := tx.QueryContext(ctx, `SELECT app, name, component, family, from_v, to_v, level, security,
			note, note_en, url, upstream FROM items WHERE round_id = ? ORDER BY pos`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it report.RegistraItem
			if err := rows.Scan(&it.App, &it.Name, &it.Component, &it.Family, &it.From, &it.To, &it.Level, &it.Security,
				&it.Note, &it.NoteEN, &it.URL, &it.Upstream); err != nil {
				rows.Close()
				return err
			}
			data.Items = append(data.Items, it)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	case statusRetracted:
		data = report.RegistraRound{Status: r.Status, RetractedAt: r.RetractedAt.UTC()}
		at = r.RetractedAt
	default:
		return nil
	}
	if at.IsZero() {
		at = time.Now()
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return (&report.Store{DB: s.db.DB}).Enqueue(ctx, tx.Tx, report.Item{Kind: report.KindRegistraRound, Key: id, At: at, Data: raw})
}

// reportAll queues every published and retracted round (the first time an installation
// reports, or after the platform lost its data). It returns how many.
func (s *store) reportAll(ctx context.Context) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM rounds WHERE status IN ('published','retracted') ORDER BY id`)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		tx, err := s.db.BeginTx(ctx)
		if err != nil {
			return 0, err
		}
		if err := s.reportRound(ctx, tx, id); err != nil {
			tx.Rollback()
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
