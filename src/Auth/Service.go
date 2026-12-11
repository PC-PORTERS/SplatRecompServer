package Auth

import (
	"crypto/subtle"
	"sync"
	"time"

	"github.com/google/uuid"

	"splatrecompserver/src/Store"
	"splatrecompserver/src/Utils"
)

type Service struct {
	Store  *Store.Store
	Lock   sync.Mutex
	Tokens map[string]uint32
	Uuids  map[uint32]string
}

func New(Backend *Store.Store) *Service {
	return &Service{Store: Backend, Tokens: map[string]uint32{}, Uuids: map[uint32]string{}}
}

func Now() int64 {
	return time.Now().Unix()
}

func (Value *Service) Signup(Pid uint32, Password string) (string, string, error) {
	if Pid == 0 || Pid > MaxPid {
		return "", "", BadIdentity
	}
	if Err := CheckPassword(Password); Err != nil {
		return "", "", Err
	}
	Key := DeriveKey(Password, Pid)
	Id := uuid.NewString()
	Token := Utils.RandomHex(24)
	Now := Now()
	if Err := Value.Store.Create(Pid, Id, Key, Utils.HashText(Token), Now); Err != nil {
		return "", "", Err
	}
	Value.Lock.Lock()
	Value.Tokens[Token] = Pid
	Value.Uuids[Pid] = Id
	Value.Lock.Unlock()
	return Id, Token, nil
}

func (Value *Service) Verify(Pid uint32, Password string) (bool, error) {
	Got, Found, Err := Value.Store.Get(Pid)
	if Err != nil || !Found {
		return false, Err
	}
	return subtle.ConstantTimeCompare(DeriveKey(Password, Pid), Got.Key) == 1, nil
}

func (Value *Service) Key(Pid uint32) ([]byte, bool, error) {
	Got, Found, Err := Value.Store.Get(Pid)
	if Err != nil || !Found {
		return nil, false, Err
	}
	return Got.Key, true, nil
}

func (Value *Service) Uuid(Pid uint32) (string, bool, error) {
	Value.Lock.Lock()
	Id, Known := Value.Uuids[Pid]
	Value.Lock.Unlock()
	if Known {
		return Id, true, nil
	}
	Got, Found, Err := Value.Store.Get(Pid)
	if Err != nil || !Found {
		return "", false, Err
	}
	Value.Lock.Lock()
	Value.Uuids[Pid] = Got.Uuid
	Value.Lock.Unlock()
	return Got.Uuid, true, nil
}

func (Value *Service) CheckToken(Token string) (uint32, bool) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Pid, Known := Value.Tokens[Token]
	return Pid, Known
}

func (Value *Service) Remember(Pid uint32, Uuid string, Token string) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Tokens[Token] = Pid
	Value.Uuids[Pid] = Uuid
}

func (Value *Service) Touch(Pid uint32) error {
	return Value.Store.Touch(Pid, Now())
}

func (Value *Service) Banned(Pid uint32) (bool, error) {
	return Value.Store.Banned(Pid, Now())
}
