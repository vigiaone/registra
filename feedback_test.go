package main

import (
	"strings"
	"testing"
)

// saysWhereToReport: the link in the header and the block above the footer, once each, for this app.
func saysWhereToReport(t *testing.T, where, body string) {
	t.Helper()
	link := `href="https://relata.gutocarvalho.net/new/registra?lang=`
	if strings.Count(body, "report-top") != 1 || strings.Count(body, `<section class="report"`) != 1 || strings.Count(body, link) != 2 || strings.Count(body, `target="_blank" rel="noopener noreferrer"`) < 3 {
		t.Errorf("%s: link %d, block %d", where, strings.Count(body, "report-top"), strings.Count(body, `<section class="report"`))
	}
}

// Every page says where to report a problem: signed out, signed in, on goweb's own pages and where nothing was found.
func TestReportLinks(t *testing.T) {
	f := newFixture(t, true)
	for _, p := range []string{"/", "/apps", "/search", "/api-docs", "/release-notes", "/nope"} {
		saysWhereToReport(t, p, f.get(p).Body.String())
	}
	if strings.Contains(f.get("/").Body.String(), "problem with your account") {
		t.Error("the line of the account without an address for it")
	}
	f.s.cfg.feedback = feedbackConfig("", "", "https://help.example.org")
	if b := f.get("/?lang=pt").Body.String(); !strings.Contains(b, `Problema com a sua conta? <a href="https://help.example.org">Fale com a Ajuda</a>`) {
		t.Error("no line of the account")
	}
	c := f.login("Fundador")
	saysWhereToReport(t, "signed in /drafts", f.get("/drafts", c).Body.String())
}
