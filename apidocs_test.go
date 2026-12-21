package main

import (
	"strings"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/api"
	"gitlab.gutocarvalho.net/open/base/goweb/apidocs"
)

// TestAPIDocsPage: the API page documents every route, public; no token form here (reads are
// public, draft tokens come from the command line).
func TestAPIDocsPage(t *testing.T) {
	f := newFixture(t, false)
	w := f.get("/api-docs")
	body := w.Body.String()
	if w.Code != 200 || strings.Contains(body, "<form method") || strings.Contains(body, `id="token"`) {
		t.Fatalf("/api-docs: %d", w.Code)
	}
	d, err := api.ReadDocs(openapiDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range d.Operations {
		if !strings.Contains(body, string(apidocs.Path(o.Path))) {
			t.Errorf("the page misses %s %s", o.Method, o.Path)
		}
	}
	if !strings.Contains(body, `<span class="scope w">drafts:write</span>`) || !strings.Contains(body, `href="/api-docs" aria-current="page"`) {
		t.Error("the drafts scope, the menu")
	}
}
