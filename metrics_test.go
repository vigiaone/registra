package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// /metrics has the health's checks and the requests by route, never a path; and it is not
// among the public routes (only the metrics.listen listener has it).
func TestMetrics(t *testing.T) {
	s := newFixture(t, false).s
	m := s.newMetrics()
	h := m.HTTP(s.routes())
	for path, code := range map[string]int{"/r/no-such-round": 404, "/drafts/private-id": 302, "/metrics": 404} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != code {
			t.Errorf("%s: %d, want %d", path, rec.Code, code)
		}
	}
	var b bytes.Buffer
	if err := m.Write(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{
		`app_health_status{check="database"} 0`,
		`http_requests_total{method="GET",route="/r/{id}",code="404"} 1`,
		`http_requests_total{method="GET",route="/drafts/{id}",code="302"} 1`,
		`http_requests_total{method="GET",route="/",code="404"} 1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "no-such-round") || strings.Contains(got, "private-id") {
		t.Error("a path reached the metrics")
	}
}

func TestMetricsListenInTheFile(t *testing.T) {
	f, err := parseConfigFile([]byte("metrics:\n  listen: \":9090\"\n"))
	if err != nil || f["REGISTRA_METRICS_LISTEN"] != ":9090" {
		t.Errorf("%v %v", f, err)
	}
	if _, err := parseConfigFile([]byte("metrics:\n  listen: \"9090\"\n")); err == nil || !strings.Contains(err.Error(), "metrics.listen") {
		t.Errorf("a bad address: %v", err)
	}
}
