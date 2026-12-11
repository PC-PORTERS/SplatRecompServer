package Match

import (
	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Rmc"
)

func (Value *Matchmaker) OpenPart(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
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
	if Value.HostOk(Room, Conn.Identity(), "open") {
		Room.Open = true
	}
	return nil
}

func (Value *Matchmaker) ClosePart(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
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
	if Value.HostOk(Room, Conn.Identity(), "close") {
		Value.Shut(Room, "host closed")
	}
	return nil
}

func (Value *Matchmaker) ModAttr(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	Gid := In.U32()
	At := In.U32()
	Got := In.U32()
	if Err := In.Err; Err != nil {
		return Err
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Room, Err := Value.Get(Gid)
	if Err != nil {
		return Err
	}
	if Value.HostOk(Room, Conn.Identity(), "attr") && uint64(At) < uint64(len(Room.Attribs)) {
		Room.Attribs[At] = Got
	}
	return nil
}

func (Value *Matchmaker) Progress(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	Gid := In.U32()
	Score := In.U8()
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
		return nil
	}
	Room.Score = Score
	return nil
}
