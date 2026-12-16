package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitlab.gutocarvalho.net/open/gcn/goweb/sqlitekit"
)

// The rounds live in one SQLite file (decision 0002). Every public query filters on
// status = 'published': a draft or a discarded round never leaves the drafts pages.

var schema = []string{
	`CREATE TABLE IF NOT EXISTS rounds (
		id           TEXT PRIMARY KEY,
		status       TEXT NOT NULL,
		note         TEXT NOT NULL DEFAULT '',
		note_en      TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL,
		created_by   TEXT NOT NULL,
		published_at INTEGER NOT NULL DEFAULT 0,
		published_by TEXT NOT NULL DEFAULT '',
		mastodon_id  TEXT,
		mastodon_url TEXT NOT NULL DEFAULT '',
		last_error   TEXT NOT NULL DEFAULT '',
		imported     INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS rounds_mastodon ON rounds(mastodon_id) WHERE mastodon_id IS NOT NULL`,
	`CREATE INDEX IF NOT EXISTS rounds_public ON rounds(status, published_at)`,
	`CREATE TABLE IF NOT EXISTS items (
		round_id  TEXT NOT NULL REFERENCES rounds(id) ON DELETE CASCADE,
		pos       INTEGER NOT NULL,
		app       TEXT NOT NULL,
		name      TEXT NOT NULL,
		component TEXT NOT NULL DEFAULT '',
		family    TEXT NOT NULL,
		from_v    TEXT NOT NULL DEFAULT '',
		to_v      TEXT NOT NULL DEFAULT '',
		level     TEXT NOT NULL DEFAULT '',
		security  INTEGER NOT NULL DEFAULT 0,
		note      TEXT NOT NULL DEFAULT '',
		note_en   TEXT NOT NULL DEFAULT '',
		url       TEXT NOT NULL DEFAULT '',
		upstream  TEXT NOT NULL DEFAULT '',
		raw       INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (round_id, pos)
	)`,
	`CREATE INDEX IF NOT EXISTS items_app ON items(app)`,
}

// Columns added after the first version: AddColumns adds the ones a database lacks.
var roundColumns = []sqlitekit.Column{
	{Name: "retracted_at", Add: `ALTER TABLE rounds ADD COLUMN retracted_at INTEGER NOT NULL DEFAULT 0`},
	{Name: "retracted_by", Add: `ALTER TABLE rounds ADD COLUMN retracted_by TEXT NOT NULL DEFAULT ''`},
	{Name: "retract_reason", Add: `ALTER TABLE rounds ADD COLUMN retract_reason TEXT NOT NULL DEFAULT ''`},
}

type store struct{ db *sql.DB }

var errNotFound = errors.New("not found")

// errState: the round is not in the state the change needs (published twice, edited after
// publishing). The caller shows the round again instead of an error page.
var errState = errors.New("round changed state")

func openStore(path string) (*store, error) {
	db, err := sqlitekit.Open(path, false, schema...)
	if err != nil {
		return nil, err
	}
	if err := sqlitekit.AddColumns(db, "rounds", roundColumns); err != nil {
		db.Close()
		return nil, err
	}
	return &store{db}, nil
}

func (s *store) Close() error { return s.db.Close() }

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0).In(saoPaulo)
}

// create stores a new round and gives it the next id of its day.
func (s *store) create(ctx context.Context, r *Round) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	day := r.CreatedAt.In(saoPaulo).Format("2006-01-02")
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM rounds WHERE id LIKE ? || '-%'`, day).Scan(&n); err != nil {
		return err
	}
	for {
		r.ID = fmt.Sprintf("%s-%02d", day, n+1)
		var x int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM rounds WHERE id = ?`, r.ID).Scan(&x)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		n++
	}
	var mid any
	if r.MastodonID != "" {
		mid = r.MastodonID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO rounds (id, status, note, note_en, created_at, created_by,
		published_at, published_by, mastodon_id, mastodon_url, imported) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.Status, r.Note, r.NoteEN, unix(r.CreatedAt), r.CreatedBy, unix(r.PublishedAt), r.PublishedBy,
		mid, r.MastodonURL, r.Imported); err != nil {
		return err
	}
	if err := insertItems(ctx, tx, r.ID, r.Items); err != nil {
		return err
	}
	return tx.Commit()
}

func insertItems(ctx context.Context, tx *sql.Tx, id string, items []Item) error {
	for i, it := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO items (round_id, pos, app, name, component, family, from_v, to_v,
			level, security, note, note_en, url, upstream, raw) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, i, it.App, it.Name, it.Component, it.Family, it.From, it.To, it.Level, it.Security,
			it.Note, it.NoteEN, it.URL, it.Upstream, it.Raw); err != nil {
			return err
		}
	}
	return nil
}

const roundCols = `r.id, r.status, r.note, r.note_en, r.created_at, r.created_by, r.published_at, r.published_by,
	COALESCE(r.mastodon_id, ''), r.mastodon_url, r.last_error, r.imported, r.retracted_at, r.retracted_by, r.retract_reason`

func scanRound(sc interface{ Scan(...any) error }) (Round, error) {
	var r Round
	var created, published, retracted int64
	err := sc.Scan(&r.ID, &r.Status, &r.Note, &r.NoteEN, &created, &r.CreatedBy, &published, &r.PublishedBy,
		&r.MastodonID, &r.MastodonURL, &r.LastError, &r.Imported, &retracted, &r.RetractedBy, &r.RetractedReason)
	r.CreatedAt, r.PublishedAt, r.RetractedAt = fromUnix(created), fromUnix(published), fromUnix(retracted)
	return r, err
}

// get returns one round with its items, whatever its status (the caller decides who may see it).
func (s *store) get(ctx context.Context, id string) (Round, error) {
	r, err := scanRound(s.db.QueryRowContext(ctx, `SELECT `+roundCols+` FROM rounds r WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, errNotFound
	}
	if err != nil {
		return r, err
	}
	rs := []Round{r}
	if err := s.fillItems(ctx, rs); err != nil {
		return r, err
	}
	return rs[0], nil
}

func (s *store) fillItems(ctx context.Context, rs []Round) error {
	if len(rs) == 0 {
		return nil
	}
	idx := map[string]int{}
	args := make([]any, len(rs))
	for i, r := range rs {
		idx[r.ID] = i
		args[i] = r.ID
	}
	// #nosec G202 G701 -- only "?" placeholders are joined; the ids go as arguments
	rows, err := s.db.QueryContext(ctx, `SELECT round_id, app, name, component, family, from_v, to_v, level, security,
		note, note_en, url, upstream, raw FROM items WHERE round_id IN (?`+strings.Repeat(",?", len(rs)-1)+`)
		ORDER BY round_id, pos`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var it Item
		if err := rows.Scan(&id, &it.App, &it.Name, &it.Component, &it.Family, &it.From, &it.To, &it.Level,
			&it.Security, &it.Note, &it.NoteEN, &it.URL, &it.Upstream, &it.Raw); err != nil {
			return err
		}
		rs[idx[id]].Items = append(rs[idx[id]].Items, it)
	}
	return rows.Err()
}

// filter picks what the public pages show: "" everything, "bolha" or "gcn" (items of that
// family or of both), "sec" (security fixes).
func filterSQL(f string) (string, []any) {
	switch f {
	case "bolha", "gcn":
		return ` AND (i.family = ? OR i.family = 'both')`, []any{f}
	case "sec":
		return ` AND i.security = 1`, nil
	}
	return "", nil
}

func (it Item) matches(f string) bool {
	switch f {
	case "bolha", "gcn":
		return it.Family == f || it.Family == "both"
	case "sec":
		return it.Security
	}
	return true
}

// published lists published rounds, newest first, keeping only the items that match the
// filter. It asks for one more than limit so the caller knows there is a next page.
func (s *store) published(ctx context.Context, f string, limit, offset int) ([]Round, error) {
	cond, args := filterSQL(f)
	args = append(args, limit, offset)
	// #nosec G202 -- cond is one of filterSQL's constant fragments; its value goes as an argument
	rows, err := s.db.QueryContext(ctx, `SELECT `+roundCols+` FROM rounds r WHERE r.status = 'published'
		AND EXISTS (SELECT 1 FROM items i WHERE i.round_id = r.id`+cond+`)
		ORDER BY r.published_at DESC, r.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	var rs []Round
	for rows.Next() {
		r, err := scanRound(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		rs = append(rs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.fillItems(ctx, rs); err != nil {
		return nil, err
	}
	for i := range rs {
		keep := rs[i].Items[:0]
		for _, it := range rs[i].Items {
			if it.matches(f) {
				keep = append(keep, it)
			}
		}
		rs[i].Items = keep
	}
	return rs, nil
}

// countPublished is how many published rounds have an item that matches the filter.
func (s *store) countPublished(ctx context.Context, f string) (int, error) {
	cond, args := filterSQL(f)
	var n int
	// #nosec G202 -- cond is one of filterSQL's constant fragments; its value goes as an argument
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rounds r WHERE r.status = 'published'
		AND EXISTS (SELECT 1 FROM items i WHERE i.round_id = r.id`+cond+`)`, args...).Scan(&n)
	return n, err
}

// drafts lists the rounds still waiting for a person (drafts, and posts that were interrupted).
func (s *store) drafts(ctx context.Context) ([]Round, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+roundCols+` FROM rounds r WHERE r.status IN ('draft','publishing')
		ORDER BY r.created_at DESC, r.id DESC`)
	if err != nil {
		return nil, err
	}
	var rs []Round
	for rows.Next() {
		r, err := scanRound(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		rs = append(rs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rs, s.fillItems(ctx, rs)
}

// update replaces a draft's note and items. Only a draft can change.
func (s *store) update(ctx context.Context, id string, r Round) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE rounds SET note = ?, note_en = ? WHERE id = ? AND status = 'draft'`, r.Note, r.NoteEN, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errState
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM items WHERE round_id = ?`, id); err != nil {
		return err
	}
	if err := insertItems(ctx, tx, id, r.Items); err != nil {
		return err
	}
	return tx.Commit()
}

// transition moves a round from one of the states in from to the state to, and fails with
// errState if it is in none of them: two clicks never publish twice.
func (s *store) transition(ctx context.Context, id string, from []string, set string, args ...any) error {
	// #nosec G202 -- set is a constant from this file's callers; values go as arguments
	q := `UPDATE rounds SET ` + set + ` WHERE id = ? AND status IN (?` + strings.Repeat(",?", len(from)-1) + `)`
	all := append(args, id)
	for _, f := range from {
		all = append(all, f)
	}
	res, err := s.db.ExecContext(ctx, q, all...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errState
	}
	return nil
}

// startPosting marks a draft as being posted before the call to Mastodon, so a second click
// cannot post again. An interrupted post (still "publishing") may be retried: the same
// idempotency key makes Mastodon return the first post instead of making a second.
func (s *store) startPosting(ctx context.Context, id string) error {
	return s.transition(ctx, id, []string{statusDraft, statusPublishing}, `status = 'publishing', last_error = ''`)
}

func (s *store) posted(ctx context.Context, id, by, mid, murl string, at time.Time) error {
	return s.transition(ctx, id, []string{statusPublishing},
		`status = 'published', published_by = ?, published_at = ?, mastodon_id = ?, mastodon_url = ?`, by, unix(at), mid, murl)
}

// postUncertain keeps the round locked as "publishing" with the reason: the post may have
// gone out, so it cannot go back to being edited. A retry first looks for it on the account.
func (s *store) postUncertain(ctx context.Context, id, reason string) error {
	return s.transition(ctx, id, []string{statusPublishing}, `last_error = ?`, reason)
}

// postFailed puts the round back as a draft with the reason, for the editors to see. Only
// when nothing went out: a refusal, or the round changed before posting.
func (s *store) postFailed(ctx context.Context, id, reason string) error {
	return s.transition(ctx, id, []string{statusPublishing}, `status = 'draft', last_error = ?`, reason)
}

func (s *store) publishSiteOnly(ctx context.Context, id, by string, at time.Time) error {
	return s.transition(ctx, id, []string{statusDraft}, `status = 'published', published_by = ?, published_at = ?`, by, unix(at))
}

func (s *store) discard(ctx context.Context, id string) error {
	return s.transition(ctx, id, []string{statusDraft}, `status = 'discarded'`)
}

// retract takes a published round back (decision 0004). The caller deletes the post first;
// mastodon_id stays, so the importer never brings the round back.
func (s *store) retract(ctx context.Context, id, by, reason string, at time.Time) error {
	return s.transition(ctx, id, []string{statusPublished},
		`status = 'retracted', retracted_by = ?, retracted_at = ?, retract_reason = ?`, by, unix(at), reason)
}

// recent lists the latest published or retracted rounds for the signed-in drafts page:
// the way in to retract one.
func (s *store) recent(ctx context.Context, limit int) ([]Round, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+roundCols+` FROM rounds r WHERE r.status IN ('published','retracted')
		ORDER BY MAX(r.published_at, r.retracted_at) DESC, r.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Round
	for rows.Next() {
		r, err := scanRound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// hasMastodon tells the importer whether a post is already in.
func (s *store) hasMastodon(ctx context.Context, mid string) (bool, error) {
	var x int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM rounds WHERE mastodon_id = ?`, mid).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// An appVersion is one line of an app's history.
type appVersion struct {
	Round Round
	Item  Item
}

// appHistory is every published item of one app, newest first.
func (s *store) appHistory(ctx context.Context, app string) ([]appVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+roundCols+`, i.app, i.name, i.component, i.family, i.from_v, i.to_v,
		i.level, i.security, i.note, i.note_en, i.url, i.upstream, i.raw
		FROM items i JOIN rounds r ON r.id = i.round_id
		WHERE r.status = 'published' AND i.raw = 0 AND i.app = ? ORDER BY r.published_at DESC, r.id DESC, i.pos`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []appVersion
	for rows.Next() {
		var v appVersion
		var created, published, retracted int64
		var it Item
		if err := rows.Scan(&v.Round.ID, &v.Round.Status, &v.Round.Note, &v.Round.NoteEN, &created, &v.Round.CreatedBy,
			&published, &v.Round.PublishedBy, &v.Round.MastodonID, &v.Round.MastodonURL, &v.Round.LastError, &v.Round.Imported,
			&retracted, &v.Round.RetractedBy, &v.Round.RetractedReason,
			&it.App, &it.Name, &it.Component, &it.Family, &it.From, &it.To, &it.Level, &it.Security, &it.Note, &it.NoteEN,
			&it.URL, &it.Upstream, &it.Raw); err != nil {
			return nil, err
		}
		v.Round.CreatedAt, v.Round.PublishedAt, v.Round.RetractedAt = fromUnix(created), fromUnix(published), fromUnix(retracted)
		v.Item = it
		out = append(out, v)
	}
	return out, rows.Err()
}

// An appSummary is one line of the apps page: the latest published item of an app.
type appSummary struct {
	App, Name, To, Family string
	When                  time.Time
	Count                 int
}

func (s *store) apps(ctx context.Context) ([]appSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.app, i.name, i.to_v, i.family, r.published_at, c.n
		FROM items i JOIN rounds r ON r.id = i.round_id
		JOIN (SELECT i2.app, COUNT(*) n, MAX(r2.published_at) last FROM items i2 JOIN rounds r2 ON r2.id = i2.round_id
		      WHERE r2.status = 'published' AND i2.raw = 0 GROUP BY i2.app) c ON c.app = i.app AND c.last = r.published_at
		WHERE r.status = 'published' AND i.raw = 0 GROUP BY i.app ORDER BY i.app`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []appSummary
	for rows.Next() {
		var a appSummary
		var at int64
		if err := rows.Scan(&a.App, &a.Name, &a.To, &a.Family, &at, &a.Count); err != nil {
			return nil, err
		}
		a.When = fromUnix(at)
		out = append(out, a)
	}
	return out, rows.Err()
}

// knownItem is the latest published state of a service (or of one part of it).
type knownItem struct{ Name, Component, App, Family, To, URL string }

// known lists the published services, each name and part once with its newest values: the
// edit form fills a new item from them.
func (s *store) known(ctx context.Context) ([]knownItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.name, i.component, i.app, i.family, i.to_v, i.url
		FROM items i JOIN rounds r ON r.id = i.round_id
		WHERE r.status = 'published' AND i.raw = 0
		ORDER BY r.published_at DESC, r.id DESC, i.pos LIMIT 2000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[[2]string]bool{}
	var out []knownItem
	for rows.Next() {
		var k knownItem
		if err := rows.Scan(&k.Name, &k.Component, &k.App, &k.Family, &k.To, &k.URL); err != nil {
			return nil, err
		}
		if id := [2]string{k.Name, k.Component}; !seen[id] {
			seen[id] = true
			out = append(out, k)
		}
	}
	return out, rows.Err()
}

// stats for the home page: items in the last 7 days, security fixes in the last 30, rounds.
type stats struct{ Week, Security, Rounds int }

func (s *store) stats(ctx context.Context, now time.Time) (stats, error) {
	var st stats
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM items i JOIN rounds r ON r.id = i.round_id WHERE r.status = 'published' AND r.published_at >= ?),
		(SELECT COUNT(*) FROM items i JOIN rounds r ON r.id = i.round_id WHERE r.status = 'published' AND i.security = 1 AND r.published_at >= ?),
		(SELECT COUNT(*) FROM rounds WHERE status = 'published')`,
		now.Add(-7*24*time.Hour).Unix(), now.Add(-30*24*time.Hour).Unix()).Scan(&st.Week, &st.Security, &st.Rounds)
	return st, err
}

// setSecurity corrects the security mark of one app's items in a published round (an
// imported post that did not say it). Nothing is posted; only the site changes.
func (s *store) setSecurity(ctx context.Context, id, app string, on bool) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE items SET security = ? WHERE round_id = ? AND app = ?`, on, id, app)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// openDrafts counts the rounds by one author still waiting (draft or publishing).
func (s *store) openDrafts(ctx context.Context, by string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rounds WHERE created_by = ? AND status IN ('draft','publishing')`, by).Scan(&n)
	return n, err
}
