package database

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/features/auth"
)

var _ auth.Store = (*SqliteLibrary)(nil)

const authSchema = `
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	issuer TEXT NOT NULL,
	subject TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL,
	UNIQUE (issuer, subject)
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	expires INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS api_tokens (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	suffix TEXT NOT NULL,
	scopes TEXT NOT NULL,
	created INTEGER NOT NULL,
	expires INTEGER NOT NULL DEFAULT 0,
	last_used INTEGER NOT NULL DEFAULT 0
);`

// UpsertUser implements auth.Store.
func (d *SqliteLibrary) UpsertUser(ctx context.Context, u *auth.User) (*auth.User, error) {
	out := *u
	err := d.db.QueryRowContext(ctx,
		`INSERT INTO users (id, issuer, subject, email, name, created) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (issuer, subject) DO UPDATE SET email=excluded.email, name=excluded.name
		 RETURNING id, created`,
		u.ID, u.Issuer, u.Subject, u.Email, u.Name, u.Created).Scan(&out.ID, &out.Created)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AddSession implements auth.Store.
func (d *SqliteLibrary) AddSession(ctx context.Context, tokenHash, userID string, expires int64) error {
	_, err := d.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires) VALUES (?, ?, ?)`, tokenHash, userID, expires)
	return err
}

// UserBySession implements auth.Store.
func (d *SqliteLibrary) UserBySession(ctx context.Context, tokenHash string, now int64) (*auth.User, error) {
	var u auth.User
	err := d.db.QueryRowContext(ctx,
		`SELECT u.id, u.issuer, u.subject, u.email, u.name, u.created
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash=? AND s.expires>?`, tokenHash, now).
		Scan(&u.ID, &u.Issuer, &u.Subject, &u.Email, &u.Name, &u.Created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// DeleteSession implements auth.Store.
func (d *SqliteLibrary) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, tokenHash)
	return err
}

// DeleteExpiredSessions implements auth.Store.
func (d *SqliteLibrary) DeleteExpiredSessions(ctx context.Context, now int64) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires<=?`, now)
	return err
}

// AddAPIToken implements auth.Store.
func (d *SqliteLibrary) AddAPIToken(ctx context.Context, t *auth.APIToken) error {
	_, err := d.db.ExecContext(ctx,
		`INSERT INTO api_tokens (id, user_id, name, token_hash, suffix, scopes, created, expires)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.UserID, t.Name, t.Hash, t.Suffix, t.Scopes.String(), t.Created, t.Expires)
	return err
}

// UseAPIToken implements auth.Store.
func (d *SqliteLibrary) UseAPIToken(ctx context.Context, tokenHash string, now int64) (*auth.APIToken, error) {
	var t auth.APIToken
	var scopes string
	err := d.db.QueryRowContext(ctx,
		`SELECT id, user_id, scopes FROM api_tokens WHERE token_hash=? AND (expires=0 OR expires>?)`, tokenHash, now).
		Scan(&t.ID, &t.UserID, &scopes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrInvalidAPIToken
	}
	if err != nil {
		return nil, err
	}
	t.Scopes, t.LastUsed = access.Parse(scopes), now
	// Only bookkeeping: a busy database must not reject a valid token.
	if _, err := d.db.ExecContext(ctx, `UPDATE api_tokens SET last_used=? WHERE id=?`, now, t.ID); err != nil {
		slog.Warn("Could not record API token use", "error", err)
	}
	return &t, nil
}

// UpdateAPIToken implements auth.Store.
func (d *SqliteLibrary) UpdateAPIToken(ctx context.Context, t *auth.APIToken) error {
	res, err := d.db.ExecContext(ctx, `UPDATE api_tokens SET scopes=?, expires=? WHERE id=? AND user_id=?`,
		t.Scopes.String(), t.Expires, t.ID, t.UserID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(auth.ErrInvalidAPIToken, err)
	}
	return nil
}

// DeleteAPIToken implements auth.Store.
func (d *SqliteLibrary) DeleteAPIToken(ctx context.Context, id, userID string) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id=? AND user_id=?`, id, userID)
	return err
}

// ListAPITokens implements auth.Store.
func (d *SqliteLibrary) ListAPITokens(ctx context.Context, userID string) ([]*auth.APIToken, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT id, user_id, name, suffix, scopes, created, expires, last_used
		 FROM api_tokens WHERE user_id=? ORDER BY created DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tokens []*auth.APIToken
	for rows.Next() {
		t := &auth.APIToken{}
		var scopes string
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Suffix, &scopes, &t.Created, &t.Expires, &t.LastUsed); err != nil {
			return nil, err
		}
		t.Scopes = access.Parse(scopes)
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}
