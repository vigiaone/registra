package main

import (
	"os"
	"path/filepath"
	"testing"

	"gitlab.gutocarvalho.net/open/base/goweb/pgkit/pgtest"
)

// testDB is the database of a test: a SQLite file in dir, or with GOWEB_TEST_BACKEND=postgres a
// throwaway PostgreSQL database (GOWEB_TEST_POSTGRES), so the same tests run on both (CI runs
// both).
func testDB(t *testing.T, dir string) string {
	t.Helper()
	if os.Getenv(pgtest.BackendEnv) != "postgres" {
		return filepath.Join(dir, "updates.db")
	}
	if os.Getenv(pgtest.Env) == "" {
		t.Fatalf("%s=postgres needs %s", pgtest.BackendEnv, pgtest.Env)
	}
	return pgtest.DSN(t)
}
