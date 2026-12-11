package Match

import (
	"slices"
	"time"

	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Utils"
)

func (Value *Matchmaker) Shut(Room *Session, Why string) {
	if Timer := Value.Timers[Room.Id]; Timer != nil {
		Timer.Stop()
		delete(Value.Timers, Room.Id)
	}
	if Room.Open {
		Room.Open = false
		Value.Gone[Room.Id] = time.Now()
		Utils.Infof("match gid=%08x shut (%s)", Room.Id, Why)
	}
}

func (Value *Matchmaker) Arm(Room *Session) {
	End, Known := Value.Ends[Room.Id]
	if !Known || Value.Timers[Room.Id] != nil {
		return
	}
	Value.Timers[Room.Id] = time.AfterFunc(time.Until(End), func() {
		Value.Lock.Lock()
		defer Value.Lock.Unlock()
		if Value.Rooms[Room.Id] == Room && Room.Open {
			Value.Shut(Room, "fill over")
		}
	})
}

func (Value *Matchmaker) Joinable(Room *Session, Pid uint32) error {
	if Value.IsMember(Room, Pid) {
		return nil
	}
	if !Room.Open {
		return Rmc.Refuse(Rmc.SessionShut)
	}
	if Value.Full(Room) {
		return Rmc.Refuse(Rmc.SessionFull)
	}
	return nil
}

func (Value *Matchmaker) Join(Room *Session, Pid uint32, Claimed int) {
	if !Value.IsMember(Room, Pid) {
		Value.Members[Room.Id] = append(Value.Members[Room.Id], Pid)
	}
	Room.Members = uint32(Utils.Min(Utils.Max(len(Value.Members[Room.Id]), Claimed), Size(Room)))
}

func (Value *Matchmaker) Leave(Gid uint32, Pid uint32) bool {
	List, Known := Value.Members[Gid]
	if !Known {
		return false
	}
	if I := slices.Index(List, Pid); I >= 0 {
		List = slices.Delete(List, I, I+1)
		Value.Members[Gid] = List
	}
	if len(List) == 0 {
		Value.Forget(Gid)
	} else if Value.Rooms[Gid].Owner == Pid {
		Value.Rooms[Gid].Owner, Value.Rooms[Gid].Host = List[0], List[0]
	}
	return true
}

func (Value *Matchmaker) Get(Gid uint32) (*Session, error) {
	if Room := Value.Rooms[Gid]; Room != nil {
		return Room, nil
	}
	return nil, Rmc.Refuse(Rmc.SessionVoid)
}

func (Value *Matchmaker) IsMember(Room *Session, Pid uint32) bool {
	return slices.Contains(Value.Members[Room.Id], Pid)
}

func (Value *Matchmaker) HostOk(Room *Session, Pid uint32, What string) bool {
	if Room.Owner == Pid {
		return true
	}
	Utils.Warnf("%s pid=%08x refused, owner=%08x gid=%08x", What, Pid, Room.Owner, Room.Id)
	return false
}

func (Value *Matchmaker) Tell(Room *Session, Pid uint32, Text string) {
	Runes := []rune(Text)
	if len(Runes) > MaxMsg {
		Runes = Runes[:MaxMsg]
	}
	List := slices.Clone(Value.Members[Room.Id])
	Note := Event{Pid: Pid, Kind: JoinKind, A: Room.Id, B: Pid, Text: string(Runes), C: uint32(len(List))}
	time.AfterFunc(NotifyGap, func() {
		for _, One := range List {
			Value.Lock.Lock()
			Peer, Stopped := Value.Conns[One], Value.Stopped
			Value.Lock.Unlock()
			if Peer == nil || Stopped {
				continue
			}
			if Err := Peer.Request(ProtoNotify, NotifyMethod, Note.Encode); Err != nil {
				Utils.Warnf("notify pid=%08x failed: %v", One, Err)
			}
		}
	})
}
