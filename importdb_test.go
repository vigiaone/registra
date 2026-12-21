package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/pgkit/pgtest"
)

// TestImportSQLite: every round (each state, imported, security, raw, retracted) reads back the
// same from PostgreSQL after import-sqlite, and the public lists match; a second import is refused.
func TestImportSQLite(t *testing.T) {
	if os.Getenv(pgtest.BackendEnv) != "postgres" {
		t.Skip("PostgreSQL only (CI runs it with GOWEB_TEST_BACKEND=postgres)")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "updates.db")
	src, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	at := time.Date(2026, 11, 22, 23, 30, 0, 0, saoPaulo) // late evening: the day must not shift
	mk := func(status string, imported bool, items ...Item) Round {
		r := Round{Status: statusDraft, CreatedAt: at, CreatedBy: "token:claude", Note: "nota", NoteEN: "note", Items: items}
		if imported {
			r.Status, r.Imported, r.PublishedAt, r.PublishedBy, r.MastodonID, r.MastodonURL =
				statusPublished, true, at, "import", "1155"+status, "https://bolha.us/@atualizacoes/1"
		}
		if err := src.create(ctx, &r); err != nil {
			t.Fatal(err)
		}
		switch status {
		case statusPublished:
			if !imported {
				if err := src.publishSiteOnly(ctx, r.ID, "gutocarvalho", at.Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
		case statusRetracted:
			if err := src.publishSiteOnly(ctx, r.ID, "gutocarvalho", at); err != nil {
				t.Fatal(err)
			}
			if err := src.retract(ctx, r.ID, "gutocarvalho", "errado", at.Add(2*time.Hour)); err != nil {
				t.Fatal(err)
			}
		case statusDiscarded:
			if err := src.discard(ctx, r.ID); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}
	memos := Item{App: "memos", Name: "Memos", Family: "gcn", From: "1.0.0", To: "1.0.1", Level: "patch", Security: true, URL: "memos.example"}
	raw := Item{App: "x", Name: "linha solta", Family: "bolha", Raw: true}
	ids := []string{
		mk(statusDraft, false, memos).ID,
		mk(statusPublished, false, memos, Item{App: "kuma", Name: "Uptime Kuma", Family: "both", From: "2.0", To: "2.1", Level: "minor"}).ID,
		mk(statusPublished, true, memos, raw).ID,
		mk(statusRetracted, false, memos).ID,
		mk(statusDiscarded, false, memos).ID,
	}

	dst, err := openStore(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var out bytes.Buffer
	if err := dst.importSQLite(path, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "rounds      5 read       5 in PostgreSQL") {
		t.Errorf("report: %s", out.String())
	}
	for _, id := range ids {
		a, err := src.get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		b, err := dst.get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("round %s differs:\nsqlite   %+v\npostgres %+v", id, a, b)
		}
	}
	for _, f := range []string{"", "gcn", "sec"} {
		a, _ := src.published(ctx, f, 10, 0)
		b, _ := dst.published(ctx, f, 10, 0)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("published(%q) differs", f)
		}
	}
	a, _ := src.apps(ctx)
	b, _ := dst.apps(ctx)
	if !reflect.DeepEqual(a, b) || len(a) != 2 {
		t.Errorf("apps differ:\n%+v\n%+v", a, b)
	}
	ra, _ := src.recent(ctx, 10)
	rb, _ := dst.recent(ctx, 10)
	if !reflect.DeepEqual(ra, rb) || len(ra) != 3 || ra[0].Status != statusRetracted {
		t.Errorf("recent differs or is out of order: %d %d", len(ra), len(rb))
	}
	if err := dst.importSQLite(path, &out); err == nil {
		t.Error("a second import into a database with rounds was accepted")
	}
}
