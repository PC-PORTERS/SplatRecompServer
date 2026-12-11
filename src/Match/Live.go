package Match

import (
	"slices"

	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Utils"
)

type Info struct {
	Id      uint32
	Host    uint32
	Members int
	Closed  bool
}

func (Value *Matchmaker) Opened(Conn *Rmc.Conn) {
	Pid := Conn.Identity()
	if Pid == 0 {
		return
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Live[Pid] == nil {
		Value.Live[Pid] = map[*Rmc.Conn]bool{}
	}
	Value.Live[Pid][Conn] = true
}

func (Value *Matchmaker) Closed(Conn *Rmc.Conn) {
	Pid := Conn.Identity()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if !Value.Live[Pid][Conn] {
		return
	}
	Utils.Infof("conn closed pid=%08x addr=%s", Pid, Conn.RemoteAddr())
	delete(Value.Live[Pid], Conn)
	if len(Value.Live[Pid]) == 0 {
		delete(Value.Live, Pid)
		Value.DropPlayer(Pid)
	}
}

func (Value *Matchmaker) DropUrls(Pid uint32) {
	delete(Value.Conns, Pid)
	delete(Value.Urls, Pid)
	delete(Value.Peers, Pid)
	for Id, Owner := range Value.Rvc {
		if Owner == Pid {
			delete(Value.Rvc, Id)
		}
	}
}

func (Value *Matchmaker) DropPlayer(Pid uint32) {
	Value.DropUrls(Pid)
	for _, Gid := range slices.Clone(Value.Order) {
		Room := Value.Rooms[Gid]
		if !Value.IsMember(Room, Pid) {
			continue
		}
		List := Value.Members[Gid]
		List = slices.Delete(List, slices.Index(List, Pid), slices.Index(List, Pid)+1)
		Value.Members[Gid] = List
		switch {
		case Room.Host == Pid:
			Value.Shut(Room, "host left")
			Value.Forget(Gid)
		case len(List) == 0:
			Value.Shut(Room, "empty")
			Value.Forget(Gid)
		default:
			Room.Members = uint32(len(List))
		}
	}
}

func (Value *Matchmaker) Stats() (int, int, int) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Conns := 0
	for _, Set := range Value.Live {
		Conns += len(Set)
	}
	return len(Value.Conns), len(Value.Rooms) - len(Value.Gone), Conns
}

func (Value *Matchmaker) List() []Info {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Out := make([]Info, 0, len(Value.Order))
	for _, Gid := range Value.Order {
		_, Shut := Value.Gone[Gid]
		Out = append(Out, Info{Gid, Value.Rooms[Gid].Host, len(Value.Members[Gid]), Shut})
	}
	return Out
}

func (Value *Matchmaker) Present() []uint32 {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Out := make([]uint32, 0, len(Value.Conns))
	for Pid := range Value.Conns {
		Out = append(Out, Pid)
	}
	slices.Sort(Out)
	return Out
}

func (Value *Matchmaker) Kick(Pid uint32) {
	Value.Lock.Lock()
	Peer := Value.Conns[Pid]
	delete(Value.Live, Pid)
	Value.DropPlayer(Pid)
	Value.Lock.Unlock()
	if Peer != nil {
		Peer.Close()
	}
	Utils.Warnf("kick pid=%08x", Pid)
}

func (Value *Matchmaker) CanRelay(A uint32, B uint32) bool {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	for _, Gid := range Value.Order {
		Room := Value.Rooms[Gid]
		if Value.IsMember(Room, A) && Value.IsMember(Room, B) {
			return true
		}
	}
	return false
}

func (Value *Matchmaker) RoomMembers(Gid uint32) []uint32 {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	return slices.Clone(Value.Members[Gid])
}

func (Value *Matchmaker) Stop() {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Stopped = true
	for _, Gid := range slices.Clone(Value.Order) {
		Value.Shut(Value.Rooms[Gid], "halt")
		Value.Forget(Gid)
	}
}
