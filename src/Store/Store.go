package Store

import (
	"context"
	"database/sql"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type Account struct {
	Pid         uint32
	Uuid        string
	Key         []byte
	TokenHash   string
	BannedUntil int64
	Created     int64
	Seen        int64
	Pseudo      string
}

type Store struct {
	Db  *sql.DB
	Url string
}

func Open(Url string) (*Store, error) {
	Db, Err := sql.Open("pgx", Url)
	if Err != nil {
		return nil, Err
	}
	Db.SetMaxOpenConns(16)
	Db.SetMaxIdleConns(4)
	Db.SetConnMaxLifetime(5 * time.Minute)
	Ctx, Cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer Cancel()
	if Err := Db.PingContext(Ctx); Err != nil {
		Db.Close()
		return nil, Err
	}
	Out := &Store{Db: Db, Url: Url}
	if Err := Out.Migrate(); Err != nil {
		Db.Close()
		return nil, Err
	}
	return Out, nil
}

func (Value *Store) Close() error {
	return Value.Db.Close()
}

func (Value *Store) Migrate() error {
	Statements := []string{
		`CREATE TABLE IF NOT EXISTS players (
			pid BIGINT PRIMARY KEY CHECK (pid BETWEEN 1 AND 2147483647),
			uuid UUID NOT NULL UNIQUE,
			key BYTEA NOT NULL,
			token_hash TEXT NOT NULL,
			banned_until BIGINT NOT NULL DEFAULT 0,
			created_at BIGINT NOT NULL,
			seen_at BIGINT NOT NULL
		)`,
		`ALTER TABLE players ADD COLUMN IF NOT EXISTS pseudo TEXT NOT NULL DEFAULT ''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS players_pseudo_lower ON players (lower(pseudo)) WHERE pseudo != ''`,
		`CREATE TABLE IF NOT EXISTS friend_requests (
			from_pid BIGINT NOT NULL, to_pid BIGINT NOT NULL, created BIGINT NOT NULL, state TEXT NOT NULL,
			PRIMARY KEY (from_pid, to_pid))`,
		`CREATE INDEX IF NOT EXISTS friend_requests_to ON friend_requests (to_pid, state, created)`,
		`CREATE TABLE IF NOT EXISTS friendships (
			pid BIGINT NOT NULL, friend_pid BIGINT NOT NULL, created BIGINT NOT NULL,
			PRIMARY KEY (pid, friend_pid))`,
	}
	for _, Statement := range Statements {
		if _, Err := Value.Db.Exec(Statement); Err != nil {
			return Err
		}
	}
	return nil
}

func (Value *Store) Get(Pid uint32) (Account, bool, error) {
	var Out Account
	var Pid64 int64
	Err := Value.Db.QueryRow(`SELECT pid, uuid, key, token_hash, banned_until, created_at, seen_at, pseudo
		FROM players WHERE pid = $1`, Pid).Scan(
		&Pid64, &Out.Uuid, &Out.Key, &Out.TokenHash, &Out.BannedUntil, &Out.Created, &Out.Seen, &Out.Pseudo)
	if Err == sql.ErrNoRows {
		return Account{}, false, nil
	}
	if Err != nil {
		return Account{}, false, Err
	}
	Out.Pid = uint32(Pid64)
	return Out, true, nil
}

func (Value *Store) GetUuid(Uuid string) (Account, bool, error) {
	var Out Account
	var Pid64 int64
	Err := Value.Db.QueryRow(`SELECT pid, uuid, key, token_hash, banned_until, created_at, seen_at, pseudo
		FROM players WHERE uuid = $1`, Uuid).Scan(
		&Pid64, &Out.Uuid, &Out.Key, &Out.TokenHash, &Out.BannedUntil, &Out.Created, &Out.Seen, &Out.Pseudo)
	if Err == sql.ErrNoRows {
		return Account{}, false, nil
	}
	if Err != nil {
		return Account{}, false, Err
	}
	Out.Pid = uint32(Pid64)
	return Out, true, nil
}

func (Value *Store) Create(Pid uint32, Uuid string, Key []byte, TokenHash string, Now int64) error {
	_, Err := Value.Db.Exec(`INSERT INTO players
		(pid, uuid, key, token_hash, banned_until, created_at, seen_at)
		VALUES ($1, $2, $3, $4, 0, $5, $5)
		ON CONFLICT (pid) DO UPDATE SET uuid = EXCLUDED.uuid,
			key = EXCLUDED.key, token_hash = EXCLUDED.token_hash, seen_at = EXCLUDED.seen_at`,
		Pid, Uuid, Key, TokenHash, Now)
	return Err
}

func (Value *Store) Touch(Pid uint32, Now int64) error {
	_, Err := Value.Db.Exec(`UPDATE players SET seen_at = $2 WHERE pid = $1`, Pid, Now)
	return Err
}

func (Value *Store) SetBan(Pid uint32, Until int64) error {
	_, Err := Value.Db.Exec(`UPDATE players SET banned_until = $2 WHERE pid = $1`, Pid, Until)
	return Err
}

func (Value *Store) Banned(Pid uint32, Now int64) (bool, error) {
	var Until int64
	Err := Value.Db.QueryRow(`SELECT banned_until FROM players WHERE pid = $1`, Pid).Scan(&Until)
	if Err == sql.ErrNoRows {
		return false, nil
	}
	if Err != nil {
		return false, Err
	}
	return Until > Now, nil
}

func (Value *Store) Count() (int, error) {
	var N int
	Err := Value.Db.QueryRow(`SELECT COUNT(*) FROM players`).Scan(&N)
	return N, Err
}
