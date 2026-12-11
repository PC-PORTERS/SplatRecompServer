package Match

import (
	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Station"
	"splatrecompserver/src/Utils"
)

const (
	ProtoNat   = 3
	ProtoMatch = 21
	ProtoExt   = 109
	ProtoEx    = 50
)

func (Value *Matchmaker) Services() Rmc.Services {
	return Rmc.Services{
		ProtoSecure: Value.Secure(),
		ProtoExt: {
			1:  Value.ClosePart,
			2:  Value.OpenPart,
			8:  Value.ModAttr,
			16: PlayingNow,
			30: Value.JoinEx,
			34: Value.Progress,
			38: Value.MakeRoom,
			39: Value.JoinRoom,
			40: Value.Auto,
			41: Value.Detail,
		},
		ProtoMatch: {
			2:  Value.LeaveRoom,
			41: Value.UrlsFor,
		},
		ProtoEx: {1: Value.EndPart},
		ProtoNat: {
			3: Value.Probe,
			4: Traversed,
			5: Value.NatProp,
		},
	}
}

func PlayingNow(_ *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	In.U32s()
	if Err := In.Err; Err != nil {
		return Err
	}
	Out.U32(0)
	return nil
}

func (Value *Matchmaker) Auto(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Ask := DecodeAuto(In)
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Conns[Pid] = Conn
	Room := Value.FindOpen(Ask.Room)
	var Err error
	if Room == nil {
		Room, Err = Value.Create(Ask.Room, Pid, Value.Fill)
		if Err != nil {
			return Err
		}
	}
	Value.Join(Room, Pid, int(Ask.Count))
	Utils.Infof("auto pid=%08x gid=%08x n=%d", Pid, Room.Id, len(Value.Members[Room.Id]))
	if Value.Full(Room) {
		Value.Shut(Room, "full")
	} else {
		Value.Arm(Room)
	}
	Room.Encode(Out)
	Value.Tell(Room, Pid, Ask.Message)
	return nil
}

func (Value *Matchmaker) MakeRoom(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Ask := DecodeCreate(In)
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Conns[Pid] = Conn
	Room, Err := Value.Create(Ask.Room, Pid, 0)
	if Err != nil {
		return Err
	}
	Value.Join(Room, Pid, int(Ask.Count))
	Utils.Infof("create pid=%08x gid=%08x", Pid, Room.Id)
	Room.Encode(Out)
	Value.Tell(Room, Pid, Ask.Message)
	return nil
}

func (Value *Matchmaker) JoinRoom(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Ask := DecodeJoin(In)
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Conns[Pid] = Conn
	Room, Err := Value.Get(Ask.Gid)
	if Err != nil {
		return Err
	}
	if Err := Value.Joinable(Room, Pid); Err != nil {
		return Err
	}
	Value.Join(Room, Pid, 0)
	Utils.Infof("join pid=%08x gid=%08x n=%d", Pid, Room.Id, len(Value.Members[Room.Id]))
	Room.Encode(Out)
	Value.Tell(Room, Pid, Ask.Message)
	return nil
}

func (Value *Matchmaker) JoinEx(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Gid := In.U32()
	Text := In.Text()
	In.Bool()
	In.U16()
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Conns[Pid] = Conn
	Room, Err := Value.Get(Gid)
	if Err != nil {
		return Err
	}
	if Err := Value.Joinable(Room, Pid); Err != nil {
		return Err
	}
	Value.Join(Room, Pid, 0)
	Value.Tell(Room, Pid, Text)
	Out.Buffer(Room.Key)
	return nil
}

func (Value *Matchmaker) Detail(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Gid := In.U32()
	if Err := In.Err; Err != nil {
		return Err
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Room, Err := Value.Get(Gid)
	if Err != nil {
		return Err
	}
	if Err := Value.Joinable(Room, Conn.Identity()); Err != nil {
		return Err
	}
	Room.Encode(Out)
	return nil
}

func (Value *Matchmaker) UrlsFor(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Gid := In.U32()
	if Err := In.Err; Err != nil {
		return Err
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Room, Err := Value.Get(Gid)
	if Err != nil {
		return Err
	}
	if !Value.IsMember(Room, Conn.Identity()) {
		return Rmc.Refuse(Rmc.SessionVoid)
	}
	List := Value.Urls[Room.Host]
	if len(List) > 2 {
		List = List[:2]
	}
	Copies := make([]*Station.Url, len(List))
	for I, Url := range List {
		Copies[I] = Url.Copy()
		if _, IsLocal := Value.LocalIp(Room.Host); IsLocal {
			Copies[I].Set("address", "127.0.0.1")
		}
	}
	Utils.Infof("urls-for gid=%08x caller=%08x host=%08x urls=%v", Room.Id, Conn.Identity(), Room.Host, Copies)
	WriteUrls(Out, Copies)
	return nil
}

func (Value *Matchmaker) LeaveRoom(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Gid := In.U32()
	if Err := In.Err; Err != nil {
		return Err
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Out.Bool(Value.Leave(Gid, Conn.Identity()))
	return nil
}

func (Value *Matchmaker) EndPart(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Gid := In.U32()
	In.Text()
	if Err := In.Err; Err != nil {
		return Err
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Out.Bool(Value.Leave(Gid, Conn.Identity()))
	return nil
}
