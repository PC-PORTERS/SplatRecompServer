package Store

import (
	"database/sql"
	"strings"
)

const (
	RequestPending  = "pending"
	RequestDeclined = "declined" // created holds the day it was declined: the refusal expires
	RequestAccepted = "accepted"
)

type FriendRequest struct {
	From    uint32
	To      uint32
	Created int64
	State   string
}

// ClaimPseudo gives the pseudo to this player; false when another player has it
// (pseudos are unique ignoring case).
func (Value *Store) ClaimPseudo(Pid uint32, Pseudo string) (bool, error) {
	Pseudo = strings.TrimSpace(Pseudo)
	Result, Err := Value.Db.Exec(`UPDATE players SET pseudo = $2 WHERE pid = $1
		AND NOT EXISTS (SELECT 1 FROM players other WHERE other.pid != $1 AND lower(other.pseudo) = lower($2))`,
		Pid, Pseudo)
	if Err != nil {
		return false, Err
	}
	Changed, Err := Result.RowsAffected()
	return Changed > 0, Err
}

func (Value *Store) PseudoOf(Pid uint32) (string, error) {
	var Pseudo string
	Err := Value.Db.QueryRow(`SELECT pseudo FROM players WHERE pid = $1`, Pid).Scan(&Pseudo)
	if Err == sql.ErrNoRows {
		return "", nil
	}
	return Pseudo, Err
}

func (Value *Store) PIDForPseudo(Pseudo string) (uint32, error) {
	var Pid64 int64
	Err := Value.Db.QueryRow(`SELECT pid FROM players WHERE lower(pseudo) = lower($1) AND pseudo != ''`,
		strings.TrimSpace(Pseudo)).Scan(&Pid64)
	if Err == sql.ErrNoRows {
		return 0, nil
	}
	if Err != nil {
		return 0, Err
	}
	return uint32(Pid64), nil
}

func (Value *Store) PseudosFor(Pids []uint32) (map[uint32]string, error) {
	Names := map[uint32]string{}
	if len(Pids) == 0 {
		return Names, nil
	}
	Args := make([]any, len(Pids))
	for I, Pid := range Pids {
		Args[I] = int64(Pid)
	}
	Marks := make([]string, len(Pids))
	for I := range Pids {
		Marks[I] = "$" + itoa(I+1)
	}
	Rows, Err := Value.Db.Query(`SELECT pid, pseudo FROM players WHERE pid IN (`+strings.Join(Marks, ",")+`)`, Args...)
	if Err != nil {
		return nil, Err
	}
	defer Rows.Close()
	for Rows.Next() {
		var Pid64 int64
		var Pseudo string
		if Err := Rows.Scan(&Pid64, &Pseudo); Err != nil {
			return nil, Err
		}
		Names[uint32(Pid64)] = Pseudo
	}
	return Names, Rows.Err()
}

func itoa(Value int) string {
	if Value == 0 {
		return "0"
	}
	Digits := ""
	for Value > 0 {
		Digits = string(rune('0'+Value%10)) + Digits
		Value /= 10
	}
	return Digits
}

func (Value *Store) GetRequest(From uint32, To uint32) (FriendRequest, bool, error) {
	Request := FriendRequest{From: From, To: To}
	var From64, To64 int64
	Err := Value.Db.QueryRow(`SELECT from_pid, to_pid, created, state FROM friend_requests
		WHERE from_pid = $1 AND to_pid = $2`, From, To).Scan(&From64, &To64, &Request.Created, &Request.State)
	if Err == sql.ErrNoRows {
		return Request, false, nil
	}
	if Err != nil {
		return Request, false, Err
	}
	Request.From, Request.To = uint32(From64), uint32(To64)
	return Request, true, nil
}

func (Value *Store) SetRequest(From uint32, To uint32, State string, Created int64) error {
	_, Err := Value.Db.Exec(`INSERT INTO friend_requests (from_pid, to_pid, created, state)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (from_pid, to_pid) DO UPDATE SET created = EXCLUDED.created, state = EXCLUDED.state`,
		From, To, Created, State)
	return Err
}

func (Value *Store) DeleteRequest(From uint32, To uint32, States ...string) error {
	for _, State := range States {
		if _, Err := Value.Db.Exec(`DELETE FROM friend_requests WHERE from_pid = $1 AND to_pid = $2 AND state = $3`,
			From, To, State); Err != nil {
			return Err
		}
	}
	return nil
}

func (Value *Store) CountPending(Pid uint32, Sent bool) (int, error) {
	Column := "to_pid"
	if Sent {
		Column = "from_pid"
	}
	var Count int
	Err := Value.Db.QueryRow(`SELECT COUNT(*) FROM friend_requests WHERE `+Column+` = $1 AND state = $2`,
		Pid, RequestPending).Scan(&Count)
	return Count, Err
}

func (Value *Store) ListFriends(Pid uint32) ([]uint32, error) {
	Rows, Err := Value.Db.Query(`SELECT friend_pid FROM friendships WHERE pid = $1 ORDER BY created, friend_pid`, Pid)
	if Err != nil {
		return nil, Err
	}
	defer Rows.Close()
	var Out []uint32
	for Rows.Next() {
		var Friend64 int64
		if Err := Rows.Scan(&Friend64); Err != nil {
			return nil, Err
		}
		Out = append(Out, uint32(Friend64))
	}
	return Out, Rows.Err()
}

func (Value *Store) HasEdge(Pid uint32, Friend uint32) (bool, error) {
	var One int64
	Err := Value.Db.QueryRow(`SELECT 1 FROM friendships WHERE pid = $1 AND friend_pid = $2`, Pid, Friend).Scan(&One)
	if Err == sql.ErrNoRows {
		return false, nil
	}
	return Err == nil, Err
}

func (Value *Store) AddEdge(Pid uint32, Friend uint32, Created int64) error {
	_, Err := Value.Db.Exec(`INSERT INTO friendships (pid, friend_pid, created) VALUES ($1, $2, $3)
		ON CONFLICT (pid, friend_pid) DO NOTHING`, Pid, Friend, Created)
	return Err
}

func (Value *Store) DeleteEdge(Pid uint32, Friend uint32) error {
	_, Err := Value.Db.Exec(`DELETE FROM friendships WHERE pid = $1 AND friend_pid = $2`, Pid, Friend)
	return Err
}

func (Value *Store) PendingFor(Pid uint32, Limit int) ([]uint32, error) {
	Rows, Err := Value.Db.Query(`SELECT from_pid FROM friend_requests WHERE to_pid = $1 AND state = $2
		ORDER BY created, from_pid LIMIT $3`, Pid, RequestPending, Limit)
	if Err != nil {
		return nil, Err
	}
	defer Rows.Close()
	var Senders []uint32
	for Rows.Next() {
		var From64 int64
		if Err := Rows.Scan(&From64); Err != nil {
			return nil, Err
		}
		Senders = append(Senders, uint32(From64))
	}
	return Senders, Rows.Err()
}
