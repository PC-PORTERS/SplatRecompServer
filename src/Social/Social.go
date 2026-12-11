package Social

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"splatrecompserver/src/Limit"
	"splatrecompserver/src/Store"
	"splatrecompserver/src/Utils"
)

const (
	OnlineWindow       = int64(30)
	TokenTTL           = int64(12 * 3600)
	MaxFriends         = 100
	MaxTokens          = 20000
	MaxPendingSent     = 20
	MaxPendingReceived = 50
	DeclineTTL         = int64(30 * 86400)
)

var (
	PseudoRE = regexp.MustCompile(`^[A-Za-z0-9 _.\-]{2,10}$`)
	ModeRE   = regexp.MustCompile(`^[0-9a-f]{88}$`)
	Reserved = map[string]bool{"admin": true, "administrator": true, "moderator": true, "mod": true, "staff": true,
		"support": true, "server": true, "system": true, "nintendo": true, "splatoon": true, "official": true,
		"owner": true, "root": true, "console": true, "player": true}
)

const PseudoRules = "2 to 10 characters: letters, digits, space, _ - ."

type Error struct {
	Status  int
	Message string
}

func (Value *Error) Error() string { return Value.Message }

func Refuse(Status int, Message string) *Error { return &Error{Status, Message} }

type Accounts interface {
	Verify(Pid uint32, Password string) (bool, error)
	Banned(Pid uint32) (bool, error)
	ClaimPseudo(Pid uint32, Pseudo string) (bool, error)
	PseudoOf(Pid uint32) (string, error)
	PIDForPseudo(Pseudo string) (uint32, error)
	PseudosFor(Pids []uint32) (map[uint32]string, error)
	GetRequest(From uint32, To uint32) (Store.FriendRequest, bool, error)
	SetRequest(From uint32, To uint32, State string, Created int64) error
	DeleteRequest(From uint32, To uint32, States ...string) error
	CountPending(Pid uint32, Sent bool) (int, error)
	PendingFor(Pid uint32, Limit int) ([]uint32, error)
	ListFriends(Pid uint32) ([]uint32, error)
	HasEdge(Pid uint32, Friend uint32) (bool, error)
	AddEdge(Pid uint32, Friend uint32, Created int64) error
	DeleteEdge(Pid uint32, Friend uint32) error
}

type Friend struct {
	PID  string `json:"pid"`
	Name string `json:"name"`
	Mode string `json:"mode"`
}

// ListFriend is one entry of the server-side friend list.
type ListFriend struct {
	PID    string `json:"pid"`
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Online bool   `json:"online"`
	Mutual bool   `json:"mutual"`
}

type Request struct {
	PID  string `json:"pid"`
	Name string `json:"name"`
}

type session struct {
	Pid     uint32
	Expires int64
}

type presence struct {
	Seen int64
	Mode string
}

type Service struct {
	Accounts     Accounts
	Clock        func() int64
	Lock         sync.Mutex
	Tokens       map[string]session
	TokenOf      map[uint32]string
	Presences    map[uint32]presence
	NextPrune    int64
	SessionRate  *Limit.Limiter
	AuthRate     *Limit.Limiter
	LookupRate   *Limit.Limiter
	LookupIPRate *Limit.Limiter
	PresenceRate *Limit.Limiter
	RequestRate  *Limit.Limiter
	AnswerRate   *Limit.Limiter
	RequestLock  sync.Mutex
}

func Now() int64 { return time.Now().Unix() }

func New(Backend Accounts) *Service {
	return &Service{Accounts: Backend, Clock: Now,
		Tokens: map[string]session{}, TokenOf: map[uint32]string{}, Presences: map[uint32]presence{},
		SessionRate: Limit.New(30, 60, nil), AuthRate: Limit.New(300, 60, nil),
		LookupRate: Limit.New(20, 60, nil), LookupIPRate: Limit.New(60, 60, nil),
		PresenceRate: Limit.New(40, 60, nil), RequestRate: Limit.New(10, 60, nil), AnswerRate: Limit.New(30, 60, nil)}
}

func CleanPseudo(Value any) (string, bool) {
	Text, IsText := Value.(string)
	if !IsText {
		return "", false
	}
	Text = strings.TrimSpace(Text)
	return Text, PseudoRE.MatchString(Text)
}

func ParseFriend(Value any) (uint32, bool) {
	Text, IsText := Value.(string)
	if !IsText {
		return 0, false
	}
	Text = strings.ToLower(strings.TrimSpace(Text))
	Text = strings.TrimPrefix(strings.TrimPrefix(Text, "+"), "0x")
	Number, Err := strconv.ParseUint(Text, 16, 64)
	if Err != nil || Number == 0 || Number > 0x7FFFFFFF {
		return 0, false
	}
	return uint32(Number), true
}

func HexPid(Pid uint32) string { return fmt.Sprintf("%08x", Pid) }

func (Value *Service) AllowAuth(Ip string) bool {
	return Value.SessionRate.Allow(Ip) && Value.AuthRate.Allow("all")
}

func (Value *Service) refuseBanned(Pid uint32) error {
	BannedNow, Err := Value.Accounts.Banned(Pid)
	if Err != nil {
		Utils.Errorf("ban check failed: %v", Err)
		return Refuse(500, "internal error")
	}
	if BannedNow {
		return Refuse(403, "this player is banned")
	}
	return nil
}

func (Value *Service) PIDOf(Token string) uint32 {
	Now := Value.Clock()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Entry, Known := Value.Tokens[Token]
	if !Known {
		return 0
	}
	if Now > Entry.Expires {
		Value.forgetToken(Token)
		return 0
	}
	return Entry.Pid
}

func (Value *Service) OpenSession(Pid uint32, Password string) (string, error) {
	Ok, Err := Value.Accounts.Verify(Pid, Password)
	if Err != nil {
		Utils.Errorf("verify failed: %v", Err)
		return "", Refuse(500, "internal error")
	}
	if !Ok {
		return "", Refuse(401, "unknown player or wrong password")
	}
	if Err := Value.refuseBanned(Pid); Err != nil {
		return "", Err
	}
	Secret := make([]byte, 16)
	if _, Err := rand.Read(Secret); Err != nil {
		return "", Refuse(500, "internal error")
	}
	Token := hex.EncodeToString(Secret)
	Now := Value.Clock()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if len(Value.Tokens) >= MaxTokens {
		Value.prune(Now, true)
	}
	if Previous, Known := Value.TokenOf[Pid]; Known {
		delete(Value.Tokens, Previous)
	}
	Value.Tokens[Token] = session{Pid, Now + TokenTTL}
	Value.TokenOf[Pid] = Token
	return Token, nil
}

func (Value *Service) ClaimPseudo(Pid uint32, Password string, Pseudo any) (string, error) {
	Ok, Err := Value.Accounts.Verify(Pid, Password)
	if Err != nil {
		Utils.Errorf("verify failed: %v", Err)
		return "", Refuse(500, "internal error")
	}
	if !Ok {
		return "", Refuse(401, "unknown player or wrong password")
	}
	if Err := Value.refuseBanned(Pid); Err != nil {
		return "", Err
	}
	Clean, Valid := CleanPseudo(Pseudo)
	if !Valid {
		return "", Refuse(400, PseudoRules)
	}
	if Reserved[strings.ToLower(Clean)] {
		return "", Refuse(400, "this pseudo is reserved")
	}
	Won, Err := Value.Accounts.ClaimPseudo(Pid, Clean)
	if Err != nil {
		Utils.Errorf("pseudo claim failed: %v", Err)
		return "", Refuse(500, "internal error")
	}
	if !Won {
		return "", Refuse(409, "this pseudo is taken")
	}
	return Clean, nil
}

func (Value *Service) Lookup(Token string, Pseudo any, Ip string) (map[string]any, error) {
	Pid := Value.PIDOf(Token)
	if Pid == 0 {
		return nil, Refuse(401, "session expired")
	}
	if Err := Value.refuseBanned(Pid); Err != nil {
		return nil, Err
	}
	if !Value.LookupRate.Allow(strconv.FormatUint(uint64(Pid), 10)) || !Value.LookupIPRate.Allow(Ip) {
		return nil, Refuse(429, "too many searches, wait a moment")
	}
	Clean, Valid := CleanPseudo(Pseudo)
	if !Valid {
		return nil, Refuse(400, PseudoRules)
	}
	Found, Err := Value.Accounts.PIDForPseudo(Clean)
	if Err != nil {
		Utils.Errorf("pseudo lookup failed: %v", Err)
		return nil, Refuse(500, "internal error")
	}
	if Found == 0 {
		return map[string]any{"found": false}, nil
	}
	Name, Err := Value.Accounts.PseudoOf(Found)
	if Err != nil {
		Utils.Errorf("pseudo read failed: %v", Err)
		return nil, Refuse(500, "internal error")
	}
	return map[string]any{"found": true, "pid": HexPid(Found), "pseudo": Name,
		"online": Value.online(Found), "self": Found == Pid}, nil
}

func (Value *Service) online(Pid uint32) bool {
	Now := Value.Clock()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Entry, Known := Value.Presences[Pid]
	return Known && Now-Entry.Seen >= 0 && OnlineWindow >= Now-Entry.Seen
}

func (Value *Service) Heartbeat(Token string, Mode any) ([]Friend, []ListFriend, error) {
	Pid := Value.PIDOf(Token)
	if Pid == 0 {
		return nil, nil, Refuse(401, "session expired")
	}
	if Err := Value.refuseBanned(Pid); Err != nil {
		return nil, nil, Err
	}
	if !Value.PresenceRate.Allow(strconv.FormatUint(uint64(Pid), 10)) {
		return nil, nil, Refuse(429, "too many updates")
	}
	ModeText := ""
	if Text, IsText := Mode.(string); IsText {
		ModeText = Text
	}
	if ModeText != "" && !ModeRE.MatchString(ModeText) {
		return nil, nil, Refuse(400, "invalid game mode")
	}
	Outgoing, Err := Value.Accounts.ListFriends(Pid)
	if Err != nil {
		Utils.Errorf("friend list read failed: %v", Err)
		return nil, nil, Refuse(500, "internal error")
	}
	Now := Value.Clock()
	Value.Lock.Lock()
	Value.Presences[Pid] = presence{Now, ModeText}
	Value.prune(Now, false)
	Snapshot := map[uint32]presence{}
	for _, FriendPid := range Outgoing {
		if Entry, Known := Value.Presences[FriendPid]; Known {
			Snapshot[FriendPid] = Entry
		}
	}
	Value.Lock.Unlock()
	Names, Err := Value.Accounts.PseudosFor(Outgoing)
	if Err != nil {
		Utils.Errorf("pseudo read failed: %v", Err)
		return nil, nil, Refuse(500, "internal error")
	}
	Mutual := []Friend{}
	Full := []ListFriend{}
	for _, FriendPid := range Outgoing {
		Entry, Known := Snapshot[FriendPid]
		IsOnline := Known && OnlineWindow >= Now-Entry.Seen
		Reverse, Err := Value.Accounts.HasEdge(FriendPid, Pid)
		if Err != nil {
			Utils.Errorf("friend edge read failed: %v", Err)
			return nil, nil, Refuse(500, "internal error")
		}
		Name, Named := Names[FriendPid]
		if !Named || Name == "" {
			Name = "Ami"
		}
		FriendMode := ""
		if IsOnline {
			FriendMode = Entry.Mode
		}
		Full = append(Full, ListFriend{HexPid(FriendPid), Name, FriendMode, IsOnline, Reverse})
		if IsOnline && Reverse {
			Mutual = append(Mutual, Friend{HexPid(FriendPid), Name, FriendMode})
		}
	}
	return Mutual, Full, nil
}

func (Value *Service) prune(Now int64, Force bool) {
	if !Force && Now >= Value.NextPrune {
		// fallthrough to pruning below
	} else if !Force {
		return
	}
	Value.NextPrune = Now + 30
	for Pid, Entry := range Value.Presences {
		if Now-Entry.Seen > OnlineWindow*4 {
			delete(Value.Presences, Pid)
		}
	}
	for Token, Entry := range Value.Tokens {
		if Now > Entry.Expires {
			Value.forgetToken(Token)
		}
	}
	for len(Value.Tokens) > MaxTokens {
		for Token := range Value.Tokens {
			Value.forgetToken(Token)
			break
		}
	}
}

func (Value *Service) forgetToken(Token string) {
	Entry, Known := Value.Tokens[Token]
	if !Known {
		return
	}
	delete(Value.Tokens, Token)
	if Value.TokenOf[Entry.Pid] == Token {
		delete(Value.TokenOf, Entry.Pid)
	}
}
