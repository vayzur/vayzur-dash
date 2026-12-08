package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
	user_id      INTEGER PRIMARY KEY AUTOINCREMENT,
	account_hash TEXT NOT NULL UNIQUE,
	peer_id      TEXT,
	privkey      TEXT,
	allowed_ip   TEXT,
	created_at   INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
`

// peer_id, privkey and allowed_ip are NULL when the user has no peer
// (key rotation later). The queries turn NULL into "" and "" into NULL.
const selectUser = `
SELECT u.user_id, COALESCE(u.peer_id, ''), COALESCE(u.privkey, ''), COALESCE(u.allowed_ip, '')
FROM users u `

type Store struct {
	db *sql.DB
}

func NewStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}

	path := filepath.Join(dataDir, "vayzur-dash.db")
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func (s *Store) CreateUser(ctx context.Context, accountHash string, peer *Peer) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO users (account_hash, peer_id, privkey, allowed_ip)
		 VALUES (?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`,
		accountHash, peer.ID, peer.Privkey, peer.AllowedIP)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *Store) GetUserByAccountHash(ctx context.Context, accountHash string) (*User, error) {
	row := s.db.QueryRowContext(ctx, selectUser+`WHERE u.account_hash = ?`, accountHash)
	return scanUser(row)
}

func (s *Store) GetUserBySession(ctx context.Context, tokenHash string) (*User, error) {
	row := s.db.QueryRowContext(ctx,
		selectUser+`JOIN sessions s ON s.user_id = u.user_id
		 WHERE s.token_hash = ? AND s.expires_at > unixepoch()`, tokenHash)
	return scanUser(row)
}

func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		tokenHash, userID, expiresAt.Unix())
	return err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= unixepoch()`)
	return err
}

func scanUser(row *sql.Row) (*User, error) {
	user := &User{}
	err := row.Scan(&user.ID, &user.PeerID, &user.Privkey, &user.AllowedIP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return user, nil
}
