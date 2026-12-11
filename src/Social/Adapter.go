package Social

import (
	"splatrecompserver/src/Auth"
	"splatrecompserver/src/Store"
)

// AccountsAdapter combines the auth service (password check, bans) with the
// store (pseudos, friend requests) behind the Accounts interface.
type AccountsAdapter struct {
	Keys    *Auth.Service
	Backend *Store.Store
}

func (Value AccountsAdapter) Verify(Pid uint32, Password string) (bool, error) {
	return Value.Keys.Verify(Pid, Password)
}

func (Value AccountsAdapter) Banned(Pid uint32) (bool, error) {
	return Value.Keys.Banned(Pid)
}

func (Value AccountsAdapter) ClaimPseudo(Pid uint32, Pseudo string) (bool, error) {
	return Value.Backend.ClaimPseudo(Pid, Pseudo)
}

func (Value AccountsAdapter) PseudoOf(Pid uint32) (string, error) {
	return Value.Backend.PseudoOf(Pid)
}

func (Value AccountsAdapter) PIDForPseudo(Pseudo string) (uint32, error) {
	return Value.Backend.PIDForPseudo(Pseudo)
}

func (Value AccountsAdapter) PseudosFor(Pids []uint32) (map[uint32]string, error) {
	return Value.Backend.PseudosFor(Pids)
}

func (Value AccountsAdapter) GetRequest(From uint32, To uint32) (Store.FriendRequest, bool, error) {
	return Value.Backend.GetRequest(From, To)
}

func (Value AccountsAdapter) SetRequest(From uint32, To uint32, State string, Created int64) error {
	return Value.Backend.SetRequest(From, To, State, Created)
}

func (Value AccountsAdapter) DeleteRequest(From uint32, To uint32, States ...string) error {
	return Value.Backend.DeleteRequest(From, To, States...)
}

func (Value AccountsAdapter) CountPending(Pid uint32, Sent bool) (int, error) {
	return Value.Backend.CountPending(Pid, Sent)
}

func (Value AccountsAdapter) PendingFor(Pid uint32, Limit int) ([]uint32, error) {
	return Value.Backend.PendingFor(Pid, Limit)
}

func (Value AccountsAdapter) ListFriends(Pid uint32) ([]uint32, error) {
	return Value.Backend.ListFriends(Pid)
}

func (Value AccountsAdapter) HasEdge(Pid uint32, Friend uint32) (bool, error) {
	return Value.Backend.HasEdge(Pid, Friend)
}

func (Value AccountsAdapter) AddEdge(Pid uint32, Friend uint32, Created int64) error {
	return Value.Backend.AddEdge(Pid, Friend, Created)
}

func (Value AccountsAdapter) DeleteEdge(Pid uint32, Friend uint32) error {
	return Value.Backend.DeleteEdge(Pid, Friend)
}
