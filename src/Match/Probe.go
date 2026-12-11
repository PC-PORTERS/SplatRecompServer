package Match

import (
	"strconv"

	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Router"
	"splatrecompserver/src/Utils"
)

func (Value *Matchmaker) NatProp(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	M, F, R := In.U32(), In.U32(), In.U32()
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Host := Conn.RemoteAddr().Addr().String()
	var Port int
	var Known bool
	if Value.Opts.Nat != nil {
		Port, Known = Value.Opts.Nat.Consume(Host)
	}
	Utils.Infof("nat pid=%08x m=%d f=%d rtt=%d host=%s port=%d", Pid, M, F, R, Host, Port)
	if !Known {
		return nil
	}
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.NatPort[Pid] = Port
	for _, Url := range Value.Urls[Pid] {
		if Url.Int("type") == UrlPublic {
			Url.SetInt("port", Port)
		}
	}
	return nil
}

func Traversed(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	Cid := In.U32()
	Ok := In.Bool()
	if Err := In.Err; Err != nil {
		return Err
	}
	Utils.Infof("traverse pid=%08x cid=%d ok=%t", Conn.Identity(), Cid, Ok)
	return nil
}

func (Value *Matchmaker) Shared(A uint32, B uint32) bool {
	for _, Gid := range Value.Order {
		Room := Value.Rooms[Gid]
		if Value.IsMember(Room, A) && Value.IsMember(Room, B) {
			return true
		}
	}
	return false
}

func (Value *Matchmaker) ProbeOk(Conn *Rmc.Conn, Text string) bool {
	if Text == "" || Text == Conn.RemoteAddr().Addr().String() {
		return true
	}
	if Conn.RemoteAddr().Addr().IsLoopback() || Value.Fake[Text] {
		return true
	}
	if Value.Opts.Active() {
		Host, _ := Router.Virtual(Conn.Identity())
		if Host == Text {
			return true
		}
	}
	for _, Own := range Value.Urls[Conn.Identity()] {
		if Own.Get("address") == Text {
			return true
		}
	}
	return false
}

func (Value *Matchmaker) Probe(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	Targets := ReadUrls(In)
	Ask := ReadUrl(In)
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Utils.Infof("probe pid=%08x n=%d url=%s", Pid, len(Targets), Ask)
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if !Value.ProbeOk(Conn, Ask.Get("address")) {
		Utils.Warnf("probe pid=%08x refused", Pid)
		return nil
	}
	Next := Ask.Copy()
	if Value.Opts.Active() {
		Host, Port := Router.Virtual(Pid)
		Next.Set("address", Host)
		Next.SetInt("port", Port)
	} else if Conn.RemoteAddr().Addr().IsLoopback() || Value.Fake[Next.Get("address")] {
		// Same-host peer: its game socket really binds loopback, whatever fake IP it announced.
		Next.Set("address", "127.0.0.1")
	}
	Text := Next.String()
	for _, One := range Targets {
		Peer := Value.Rvc[uint32(One.Int("RVCID"))]
		if Peer == 0 {
			Parsed, _ := strconv.ParseUint(One.Get("PID"), 10, 32)
			Peer = uint32(Parsed)
		}
		if !Value.Shared(Pid, Peer) {
			continue
		}
		Client := Value.Conns[Peer]
		if Client == nil {
			continue
		}
		go func() {
			Utils.Infof("probe forward pid=%08x -> pid=%08x station=%s", Pid, Peer, Text)
			if Err := Client.Request(ProtoNat, 2, func(Out *NexStream.Writer) { Out.Text(Text) }); Err != nil {
				Utils.Warnf("probe forward to pid=%08x failed: %v", Peer, Err)
			}
		}()
	}
	return nil
}
