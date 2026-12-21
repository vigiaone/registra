package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

func decode(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("not JSON: %s", body)
	}
	return v
}

// openapi.yaml lists exactly the routes served, and the document itself is public.
func TestAPIContract(t *testing.T) {
	f := newFixture(t, true)
	if d := api.CheckSpec(openapiDoc, f.s.apiRoutes(http.NewServeMux()).Routes()); len(d) > 0 {
		t.Fatalf("openapi.yaml and the routes differ:\n%s", strings.Join(d, "\n"))
	}
	w := f.get("/api/v1/openapi.json")
	if w.Code != 200 || decode(t, w.Body.Bytes())["openapi"] != "3.1.0" {
		t.Fatalf("openapi.json: %d", w.Code)
	}
	if w := f.get("/api/v1/nothing"); w.Code != 404 || decode(t, w.Body.Bytes())["error"] != "not_found" {
		t.Fatalf("unknown route: %d %s", w.Code, w.Body.String())
	}
	if w := f.do("DELETE", "/api/v1/rounds", nil, nil); w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Fatalf("wrong method: %d %q", w.Code, w.Header().Get("Allow"))
	}
}

// Reads are public and show published rounds only: never a draft, never who published.
func TestAPIReads(t *testing.T) {
	f := newFixture(t, true)
	c := f.login("Fundador")
	pub := f.published(Round{Items: []Item{
		{App: "memos", Name: "Memos", Family: "gcn", From: "1.0.0", To: "1.0.1", Security: true},
		{App: "zonas", Name: "Zonas", Family: "bolha", From: "0.2.0", To: "0.3.0"},
	}}, c)
	f.draft(Round{Items: []Item{{App: "secret-app", Name: "Draft only", Family: "gcn", From: "1", To: "2"}}})

	w := f.get("/api/v1/rounds")
	v := decode(t, w.Body.Bytes())
	rs, _ := v["rounds"].([]any)
	if w.Code != 200 || v["total"] != 1.0 || len(rs) != 1 || rs[0].(map[string]any)["id"] != pub.ID || v["version"] == nil {
		t.Fatalf("rounds: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "secret-app") || strings.Contains(w.Body.String(), "published_by") {
		t.Fatal("a draft or a person leaked into the public API")
	}
	v = decode(t, f.get("/api/v1/rounds?filter=bolha").Body.Bytes())
	items := v["rounds"].([]any)[0].(map[string]any)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["app"] != "zonas" {
		t.Fatalf("filter keeps only matching items: %v", items)
	}
	if v = decode(t, f.get("/api/v1/rounds?filter=sec").Body.Bytes()); v["total"] != 1.0 {
		t.Fatalf("sec: %v", v)
	}
	if w := f.get("/api/v1/rounds/" + pub.ID); w.Code != 200 || decode(t, w.Body.Bytes())["id"] != pub.ID {
		t.Fatalf("round: %d", w.Code)
	}
	if w := f.get("/api/v1/apps"); w.Code != 200 || len(decode(t, w.Body.Bytes())["apps"].([]any)) != 2 {
		t.Fatalf("apps: %s", w.Body.String())
	}
	if w := f.get("/api/v1/apps/memos"); w.Code != 200 || decode(t, w.Body.Bytes())["versions"].([]any)[0].(map[string]any)["to"] != "1.0.1" {
		t.Fatalf("app: %s", w.Body.String())
	}
	if w := f.get("/api/v1/apps/secret-app"); w.Code != 404 {
		t.Fatalf("a draft's app is not public: %d", w.Code)
	}
	if w := f.get("/api/v1/health"); w.Code != 200 || decode(t, w.Body.Bytes())["status"] != "ok" {
		t.Fatalf("health: %s", w.Body.String())
	}
	for _, bad := range []string{"/api/v1/rounds?filter=x", "/api/v1/rounds?limit=500", "/api/v1/apps/Bad_App"} {
		if w := f.get(bad); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}

// Drafts need drafts:write: a token made before 0.4.0 (no scopes) takes it from the file's
// default; a read-only token is refused; /api/drafts still works until 0.5.0.
func TestAPIDraftScopes(t *testing.T) {
	f := newFixture(t, true)
	good := `{"items":[{"app":"memos","name":"Memos","family":"gcn","from":"26.11.1","to":"26.11.2"}]}`
	h := func(tok string) map[string]string {
		return map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + tok}
	}
	tok := f.token()
	if w := f.do("POST", "/api/v1/drafts", strings.NewReader(good), h(tok)); w.Code != 201 {
		t.Fatalf("v1: %d %s", w.Code, w.Body.String())
	}
	reader, _, err := f.tokens.CreateScoped("reader", "test", 0, []string{auth.ScopeRead})
	if err != nil {
		t.Fatal(err)
	}
	if w := f.do("POST", "/api/v1/drafts", strings.NewReader(good), h(reader)); w.Code != 403 {
		t.Fatalf("read-only token: %d", w.Code)
	}
	// an old token: strip its stored scopes, as 0.3 wrote them
	raw, _ := os.ReadFile(f.tokens.Path)
	var file map[string]map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, v := range file {
		if v["name"] == "claude" {
			delete(v, "scopes")
		}
	}
	raw, _ = json.Marshal(file)
	if err := os.WriteFile(f.tokens.Path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if w := f.do("POST", "/api/drafts", strings.NewReader(good), h(tok)); w.Code != 201 {
		t.Fatalf("old token on the old path: %d %s", w.Code, w.Body.String())
	}
	w := f.do("POST", "/api/v1/drafts", strings.NewReader(`{"items":[{"app":"x","name":"@guto","family":"gcn","from":"1","to":"2"}]}`), h(tok))
	v := decode(t, w.Body.Bytes())
	fs, _ := v["fields"].([]any)
	if w.Code != 422 || v["error"] != "invalid" || len(fs) == 0 || fs[0].(map[string]any)["item"] != 0.0 {
		t.Fatalf("invalid: %d %s", w.Code, w.Body.String())
	}
}
