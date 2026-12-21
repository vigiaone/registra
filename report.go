package main

import (
	"log"

	"gitlab.gutocarvalho.net/open/base/goweb/report"
)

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
	r := &report.Reporter{Store: st.rep, URL: cfg.central.URL, Token: token, Component: "registra",
		AppVersion: version, Instance: cfg.instanceName, Log: func(m string) { log.Print(m) }}
	st.reporting, st.kick = true, r.Kick
	return r, nil
}
