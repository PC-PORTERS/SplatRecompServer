package Social

import (
	"fmt"
	"strconv"

	"splatrecompserver/src/Limit"
	"splatrecompserver/src/Store"
	"splatrecompserver/src/Utils"
)

func (Value *Service) requestRefused(Token string, Rate *Limit.Limiter) (uint32, error) {
	Pid := Value.PIDOf(Token)
	if Pid == 0 {
		return 0, Refuse(401, "session expired")
	}
	if Err := Value.refuseBanned(Pid); Err != nil {
		return 0, Err
	}
	if !Rate.Allow(strconv.FormatUint(uint64(Pid), 10)) {
		return 0, Refuse(429, "too many requests, wait a moment")
	}
	return Pid, nil
}

func internalFailure(What string, Err error) error {
	Utils.Errorf("%s failed: %v", What, Err)
	return Refuse(500, "internal error")
}

func Truthy(Value any) bool {
	switch Item := Value.(type) {
	case bool:
		return Item
	case string:
		return Item != "" && Item != "0" && Item != "false"
	case float64:
		return Item != 0
	case nil:
		return false
	default:
		return true
	}
}

// SendRequest asks target to be a friend. The answer never tells whether the target exists,
// is banned, is full or refused before: "sent" in all those cases, "friends" when the target
// had already asked this player.
func (Value *Service) SendRequest(Token string, Target any) (map[string]string, error) {
	Pid, Err := Value.requestRefused(Token, Value.RequestRate)
	if Err != nil {
		return nil, Err
	}
	Other, Valid := ParseFriend(Target)
	if !Valid {
		return nil, Refuse(400, "invalid player")
	}
	if Other == Pid {
		return nil, Refuse(400, "you cannot add yourself")
	}
	Value.RequestLock.Lock()
	defer Value.RequestLock.Unlock()
	Own, Err := Value.Accounts.PseudoOf(Pid)
	if Err != nil {
		return nil, internalFailure("pseudo read", Err)
	}
	if Own == "" {
		return nil, Refuse(400, "choose a pseudo first")
	}
	Sent := map[string]string{"state": "sent"}
	Name, Err := Value.Accounts.PseudoOf(Other)
	if Err != nil {
		return nil, internalFailure("pseudo read", Err)
	}
	BannedNow, Err := Value.Accounts.Banned(Other)
	if Err != nil {
		return nil, internalFailure("ban check", Err)
	}
	if Name == "" || BannedNow {
		return Sent, nil
	}
	Mine, Err := Value.Accounts.HasEdge(Pid, Other)
	if Err != nil {
		return nil, internalFailure("friend edge read", Err)
	}
	Theirs, Err := Value.Accounts.HasEdge(Other, Pid)
	if Err != nil {
		return nil, internalFailure("friend edge read", Err)
	}
	if Mine && Theirs {
		return map[string]string{"state": "friends"}, nil
	}
	if Mine {
		return Sent, nil
	}
	_, Asked, Err := Value.Accounts.GetRequest(Other, Pid)
	if Err != nil {
		return nil, internalFailure("request read", Err)
	}
	if Asked {
		Full, Err := Value.Accounts.ListFriends(Pid)
		if Err != nil {
			return nil, internalFailure("friend list read", Err)
		}
		if len(Full) >= MaxFriends {
			return nil, Refuse(429, "friend list is full (100)")
		}
		if Err := Value.Accounts.SetRequest(Other, Pid, Store.RequestAccepted, Value.Clock()); Err != nil {
			return nil, internalFailure("request write", Err)
		}
		if Err := Value.Accounts.AddEdge(Pid, Other, Value.Clock()); Err != nil {
			return nil, internalFailure("friend edge write", Err)
		}
		if Err := Value.Accounts.DeleteRequest(Pid, Other, Store.RequestPending, Store.RequestDeclined); Err != nil {
			return nil, internalFailure("request write", Err)
		}
		return map[string]string{"state": "friends"}, nil
	}
	Now := Value.Clock()
	Forward, Exists, Err := Value.Accounts.GetRequest(Pid, Other)
	if Err != nil {
		return nil, internalFailure("request read", Err)
	}
	if Exists {
		switch {
		case Forward.State == Store.RequestAccepted:
			if Err := Value.Accounts.AddEdge(Pid, Other, Now); Err != nil {
				return nil, internalFailure("friend edge write", Err)
			}
			if Err := Value.Accounts.AddEdge(Other, Pid, Now); Err != nil {
				return nil, internalFailure("friend edge write", Err)
			}
			return map[string]string{"state": "friends"}, nil
		case Forward.State == Store.RequestPending:
			if Err := Value.Accounts.AddEdge(Pid, Other, Now); Err != nil {
				return nil, internalFailure("friend edge write", Err)
			}
			return Sent, nil
		case DeclineTTL > Now-Forward.Created:
			return Sent, nil
		}
	}
	Existing, Err := Value.Accounts.ListFriends(Pid)
	if Err != nil {
		return nil, internalFailure("friend list read", Err)
	}
	if len(Existing) >= MaxFriends {
		return nil, Refuse(429, "friend list is full (100)")
	}
	SentCount, Err := Value.Accounts.CountPending(Pid, true)
	if Err != nil {
		return nil, internalFailure("request count", Err)
	}
	if SentCount >= MaxPendingSent {
		return nil, Refuse(429, fmt.Sprintf("too many pending requests (%d), wait for answers", MaxPendingSent))
	}
	ReceivedCount, Err := Value.Accounts.CountPending(Other, false)
	if Err != nil {
		return nil, internalFailure("request count", Err)
	}
	if ReceivedCount >= MaxPendingReceived {
		return Sent, nil
	}
	if Err := Value.Accounts.SetRequest(Pid, Other, Store.RequestPending, Now); Err != nil {
		return nil, internalFailure("request write", Err)
	}
	if Err := Value.Accounts.AddEdge(Pid, Other, Now); Err != nil {
		return nil, internalFailure("friend edge write", Err)
	}
	return Sent, nil
}

func (Value *Service) AnswerRequest(Token string, Sender any, Accept any) error {
	Pid, Err := Value.requestRefused(Token, Value.AnswerRate)
	if Err != nil {
		return Err
	}
	Other, Valid := ParseFriend(Sender)
	if !Valid {
		return Refuse(400, "invalid player")
	}
	Value.RequestLock.Lock()
	defer Value.RequestLock.Unlock()
	Found, Pending, Err := Value.Accounts.GetRequest(Other, Pid)
	if Err != nil {
		return internalFailure("request read", Err)
	}
	if !Pending || Found.State != Store.RequestPending {
		return Refuse(404, "no such request")
	}
	State := Store.RequestDeclined
	if Truthy(Accept) {
		State = Store.RequestAccepted
	}
	if Err := Value.Accounts.SetRequest(Other, Pid, State, Value.Clock()); Err != nil {
		return internalFailure("request write", Err)
	}
	if State == Store.RequestAccepted {
		Already, Err := Value.Accounts.HasEdge(Pid, Other)
		if Err != nil {
			return internalFailure("friend edge read", Err)
		}
		if !Already {
			Full, Err := Value.Accounts.ListFriends(Pid)
			if Err != nil {
				return internalFailure("friend list read", Err)
			}
			if len(Full) >= MaxFriends {
				return Refuse(429, "friend list is full (100)")
			}
		}
		if Err := Value.Accounts.AddEdge(Pid, Other, Value.Clock()); Err != nil {
			return internalFailure("friend edge write", Err)
		}
		if Err := Value.Accounts.DeleteRequest(Pid, Other, Store.RequestPending); Err != nil {
			return internalFailure("request write", Err)
		}
	}
	return nil
}

func (Value *Service) CancelRequest(Token string, Target any) error {
	Pid, Err := Value.requestRefused(Token, Value.AnswerRate)
	if Err != nil {
		return Err
	}
	Other, Valid := ParseFriend(Target)
	if !Valid {
		return Refuse(400, "invalid player")
	}
	Value.RequestLock.Lock()
	defer Value.RequestLock.Unlock()
	if Err := Value.Accounts.DeleteEdge(Pid, Other); Err != nil {
		return internalFailure("friend edge delete", Err)
	}
	if Err := Value.Accounts.DeleteRequest(Pid, Other, Store.RequestPending, Store.RequestAccepted); Err != nil {
		return internalFailure("request write", Err)
	}
	if Err := Value.Accounts.DeleteRequest(Other, Pid, Store.RequestAccepted); Err != nil {
		return internalFailure("request write", Err)
	}
	return nil
}

func (Value *Service) PendingRequests(Token string) ([]Request, error) {
	Pid := Value.PIDOf(Token)
	if Pid == 0 {
		return nil, Refuse(401, "session expired")
	}
	Senders, Err := Value.Accounts.PendingFor(Pid, MaxPendingReceived)
	if Err != nil {
		return nil, internalFailure("request read", Err)
	}
	Names, Err := Value.Accounts.PseudosFor(Senders)
	if Err != nil {
		return nil, internalFailure("pseudo read", Err)
	}
	Result := make([]Request, 0, len(Senders))
	for _, Sender := range Senders {
		Name, Named := Names[Sender]
		if !Named || Name == "" {
			Name = "Ami"
		}
		Result = append(Result, Request{HexPid(Sender), Name})
	}
	return Result, nil
}
