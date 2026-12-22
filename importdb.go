package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"gitlab.gutocarvalho.net/open/base/goweb/sqlitekit"
)

// importSQLite copies a SQLite database (rounds and items) into this PostgreSQL store, in one
// transaction (decision 0006). It refuses a target that already holds rounds, so it runs once,
// on a fresh database; the SQLite file is only read (an old file gains no columns: it opens
// read-only, so a file from before 0.3 must be opened by registra once first). Unix seconds
// become TIMESTAMPTZ (0 becomes NULL) and 0/1 become BOOLEAN. It writes the rows read and the
// rows now in PostgreSQL for each table.
func (s *store) importSQLite(src string, out io.Writer) error {
	if !s.pg {
		return errors.New("the target must be PostgreSQL (REGISTRA_DB=postgres://...)")
	}
	from, err := sqlitekit.Open(src, true)
	if err != nil {
		return fmt.Errorf("%s: %v", src, err)
	}
	defer from.Close()
	ctx := context.Background()
	var have int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rounds`).Scan(&have); err != nil {
		return err
	}
	if have > 0 {
		return fmt.Errorf("the target already has %d rounds: import only into a fresh database", have)
	}
	tx, err := s.db.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	rows, err := from.QueryContext(ctx, `SELECT id, status, note, note_en, created_at, created_by, published_at,
		published_by, mastodon_id, mastodon_url, last_error, imported, retracted_at, retracted_by, retract_reason
		FROM rounds ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("%s: %v", src, err)
	}
	nRounds := 0
	for rows.Next() {
		var r Round
		var mid *string
		var created, published, retracted dbTime
		if err := rows.Scan(&r.ID, &r.Status, &r.Note, &r.NoteEN, &created, &r.CreatedBy, &published,
			&r.PublishedBy, &mid, &r.MastodonURL, &r.LastError, &r.Imported, &retracted, &r.RetractedBy,
			&r.RetractedReason); err != nil {
			rows.Close()
			return fmt.Errorf("round %d: %v", nRounds+1, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO rounds (id, status, note, note_en, created_at, created_by,
			published_at, published_by, mastodon_id, mastodon_url, last_error, imported, retracted_at, retracted_by,
			retract_reason) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.ID, r.Status, r.Note, r.NoteEN, s.at(created.t), r.CreatedBy, s.at(published.t), r.PublishedBy,
			mid, r.MastodonURL, r.LastError, r.Imported, s.at(retracted.t), r.RetractedBy, r.RetractedReason); err != nil {
			rows.Close()
			return fmt.Errorf("round %s: %v", r.ID, err)
		}
		nRounds++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = from.QueryContext(ctx, `SELECT round_id, pos, app, name, component, family, from_v, to_v, level,
		security, note, note_en, url, upstream, raw FROM items ORDER BY round_id, pos`)
	if err != nil {
		return fmt.Errorf("%s: %v", src, err)
	}
	nItems := 0
	for rows.Next() {
		var id string
		var pos int
		var it Item
		if err := rows.Scan(&id, &pos, &it.App, &it.Name, &it.Component, &it.Family, &it.From, &it.To, &it.Level,
			&it.Security, &it.Note, &it.NoteEN, &it.URL, &it.Upstream, &it.Raw); err != nil {
			rows.Close()
			return fmt.Errorf("item %d: %v", nItems+1, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO items (round_id, pos, app, name, component, family, from_v,
			to_v, level, security, note, note_en, url, upstream, raw) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, pos, it.App, it.Name, it.Component, it.Family, it.From, it.To, it.Level, it.Security, it.Note,
			it.NoteEN, it.URL, it.Upstream, it.Raw); err != nil {
			rows.Close()
			return fmt.Errorf("item %s/%d: %v", id, pos, err)
		}
		nItems++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	var gotRounds, gotItems int
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM rounds), (SELECT COUNT(*) FROM items)`).Scan(&gotRounds, &gotItems); err != nil {
		return err
	}
	if gotRounds != nRounds || gotItems != nItems {
		return fmt.Errorf("read %d rounds and %d items, PostgreSQL has %d and %d", nRounds, nItems, gotRounds, gotItems)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Fprintf(out, "rounds %6d read  %6d in PostgreSQL\nitems  %6d read  %6d in PostgreSQL\n", nRounds, nRounds, nItems, gotItems)
	return nil
}
