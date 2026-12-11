package Prudp

import (
	"crypto/hmac"
	"errors"
	"net/netip"
	"time"

	"splatrecompserver/src/Kerberos"
	"splatrecompserver/src/NexStream"
)

func (Value *Server) Syn(Pack *Packet, Addr netip.AddrPort) error {
	if !hmac.Equal(Pack.Sig, Value.Signer.Sign(Pack, nil, nil)) {
		return errors.New("bad syn")
	}
	if Pack.Flags&FlagNeedAck == 0 || Pack.Session != 0 || Pack.Seq != 0 || Pack.Sub != 0 {
		return errors.New("bad syn shape")
	}
	for _, B := range Pack.ConnSig {
		if B != 0 {
			return errors.New("bad syn shape")
		}
	}
	Back := &Packet{Type: TypeSyn, Flags: FlagAck,
		SrcPort: Value.LocalPort(), SrcKind: StreamKind, DstPort: Pack.SrcPort, DstKind: Pack.SrcKind,
		ConnSig: Value.ConnSig(Addr), MaxSub: 0,
		Minor: Pack.Minor, Funcs: 0}
	if Back.Minor > ServerMinor {
		Back.Minor = ServerMinor
	}
	Back.Sig = Value.Signer.Sign(Back, nil, nil)
	Value.Raw(Back.Encode(), Addr)
	return nil
}

func (Value *Server) Connect(Pack *Packet, Addr netip.AddrPort) error {
	Want := Value.ConnSig(Addr)
	if !hmac.Equal(Pack.Sig, Value.Signer.Sign(Pack, nil, Want)) {
		return errors.New("bad connect")
	}
	if Pack.Flags&FlagNeedAck == 0 || Pack.Seq != 1 || Pack.Sub != 0 {
		return errors.New("bad connect shape")
	}
	if Pack.MaxSub > 0 || Pack.Minor > ServerMinor || Pack.Funcs != 0 {
		return errors.New("bad connect opts")
	}
	Key := ConnKey{Addr, Pack.SrcPort, Pack.SrcKind}
	Value.Lock.Lock()
	Old := Value.Peers[Key]
	Value.Lock.Unlock()
	Got, Err := Value.Parse(Pack.Payload)
	if Err != nil {
		return Err
	}
	if Old != nil && Old.Remote == Pack.Session && Old.SameHello(Pack) {
		Value.Ack(Pack, Addr, Old.Local, Old.FirstRes)
		return nil
	}
	if Old != nil {
		Old.Close()
		Value.Lock.Lock()
		if Value.Peers[Key] == Old {
			delete(Value.Peers, Key)
		}
		Value.Lock.Unlock()
	}
	Peer := NewClient(Value, Key, Pack, Got.Pid, Got.Cid, Got.Session, Got.Answer)
	Value.Lock.Lock()
	Value.Peers[Key] = Peer
	Value.Lock.Unlock()
	Value.Ack(Pack, Addr, Peer.Local, Peer.FirstRes)
	Value.Wait.Add(1)
	go Value.Serve(Peer)
	return nil
}

func (Value *Server) Ack(Hello *Packet, Addr netip.AddrPort, Session uint8, Answer []byte) {
	Back := &Packet{Type: TypeConnect, Flags: FlagAck | FlagHasSize,
		SrcPort: Value.LocalPort(), SrcKind: StreamKind, DstPort: Hello.SrcPort, DstKind: Hello.SrcKind,
		ConnSig: make([]byte, SigSize), MaxSub: Hello.MaxSub,
		Funcs: Hello.Funcs, Minor: Hello.Minor, Session: Session, Seq: 1, Payload: Answer}
	Back.Sig = Value.Signer.Sign(Back, nil, Hello.ConnSig)
	Value.Raw(Back.Encode(), Addr)
}

func (Value *Server) Serve(Peer *Client) {
	defer Value.Wait.Done()
	defer Value.Forget(Peer.Key, Peer)
	Value.Options.Handle(Peer)
	Peer.Finish()
}

func (Value *Server) Parse(Data []byte) (*Login, error) {
	if Value.Options.Secure == nil {
		return &Login{}, nil
	}
	In := NexStream.NewReader(Data, false)
	TicketRaw := In.Buffer()
	AskRaw := In.Buffer()
	if Err := In.Err; Err != nil {
		return nil, Err
	}
	Ticket, Err := Kerberos.DecryptServerTicket(TicketRaw, Value.Options.Secure)
	if Err != nil {
		return nil, Err
	}
	if Ticket.Moment.Before(time.Now().Add(-TicketAge)) {
		return nil, errors.New("ticket old")
	}
	Plain, Err := Kerberos.Decrypt(Ticket.Session, AskRaw)
	if Err != nil {
		return nil, Err
	}
	if len(Plain) != 12 {
		return nil, errors.New("bad hello size")
	}
	Ask := NexStream.NewReader(Plain, false)
	Pid, Cid, Check := Ask.Pid(), Ask.U32(), Ask.U32()
	if Pid != Ticket.Source {
		return nil, errors.New("pid mismatch")
	}
	Out := NexStream.NewWriter(false)
	Out.U32(4)
	Out.U32(Check + 1)
	return &Login{Pid: Pid, Cid: Cid, Session: Ticket.Session, Answer: Out.Bytes()}, nil
}
