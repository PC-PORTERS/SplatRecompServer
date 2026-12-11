package Router

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"sync"
	"time"

	"splatrecompserver/src/Limit"
	"splatrecompserver/src/Utils"
)

const (
	PeerTtl  = 2 * time.Minute
	MaxPeers = 8192
)

type Lookup interface {
	Resolve(Uuid string) (netip.AddrPort, bool)
}

type Options struct {
	Send    func(Data []byte, Addr netip.AddrPort)
	Allow   func(Pid uint32) bool
	Relay   func(A uint32, B uint32) bool
	Members func(Gid uint32) []uint32
	UuidOf  func(Pid uint32) (string, bool)
	Lookup  Lookup
	Ttl     time.Duration
}

type Peer struct {
	Addr netip.AddrPort
	Uuid string
	Seen time.Time
}

type Router struct {
	Opts  Options
	Ttl   time.Duration
	Rate  *Limit.Limiter
	Lock  sync.Mutex
	Peers map[uint32]Peer
}

func New(Opts Options) *Router {
	Ttl := Opts.Ttl
	if Ttl <= 0 {
		Ttl = PeerTtl
	}
	return &Router{Opts: Opts, Ttl: Ttl, Rate: Limit.New(60, 60, nil), Peers: map[uint32]Peer{}}
}

func (Value *Router) Remove(Pid uint32) {
	Value.Lock.Lock()
	delete(Value.Peers, Pid)
	Value.Lock.Unlock()
}

func (Value *Router) Endpoint(Pid uint32) (netip.AddrPort, bool) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Got, Known := Value.Peers[Pid]
	if !Known || time.Since(Got.Seen) > Value.Ttl {
		return netip.AddrPort{}, false
	}
	return Got.Addr, true
}

func (Value *Router) Identity(Pid uint32) (string, bool) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Got, Known := Value.Peers[Pid]
	if !Known {
		return "", false
	}
	return Got.Uuid, Got.Uuid != ""
}

func (Value *Router) Handle(Data []byte, From netip.AddrPort) {
	if !IsPacket(Data) || !From.Addr().Is4() {
		return
	}
	switch Data[4] {
	case KindRegister:
		Value.Register(Data, From)
	case KindPing:
		Value.Ping(Data, From)
	case KindPeer:
		Value.Peer(Data, From)
	case KindRoom:
		Value.Room(Data, From)
	}
}

func (Value *Router) Register(Data []byte, From netip.AddrPort) {
	if len(Data) < CtrlLen || !Value.Rate.Allow(From.Addr().String()) {
		return
	}
	Pid := binary.BigEndian.Uint32(Data[5:9])
	if Pid == 0 {
		return
	}
	if Value.Opts.Allow != nil && !Value.Opts.Allow(Pid) {
		return
	}
	Uuid := ""
	if Value.Opts.UuidOf != nil {
		Uuid, _ = Value.Opts.UuidOf(Pid)
	}
	Now := time.Now()
	Value.Lock.Lock()
	if len(Value.Peers) >= MaxPeers {
		Value.Prune(Now)
	}
	Value.Peers[Pid] = Peer{Addr: From, Uuid: Uuid, Seen: Now}
	Value.Lock.Unlock()
	Utils.Debugf("router pid=%08x -> %s", Pid, From)
	if Value.Opts.Send != nil {
		Ack := make([]byte, CtrlLen)
		copy(Ack[:4], Magic[:])
		Ack[4] = KindAck
		binary.BigEndian.PutUint32(Ack[5:9], Pid)
		Value.Opts.Send(Ack, From)
	}
}

func (Value *Router) Ping(Data []byte, From netip.AddrPort) {
	if len(Data) < CtrlLen {
		return
	}
	Pid := binary.BigEndian.Uint32(Data[5:9])
	Now := time.Now()
	Value.Lock.Lock()
	Got, Known := Value.Peers[Pid]
	if Known && Got.Addr == From {
		Got.Seen = Now
		Value.Peers[Pid] = Got
	}
	Value.Lock.Unlock()
	if !Known || Got.Addr != From {
		return
	}
	if Value.Opts.Send != nil {
		Back := make([]byte, CtrlLen)
		copy(Back[:4], Magic[:])
		Back[4] = KindPing
		binary.BigEndian.PutUint32(Back[5:9], Pid)
		Value.Opts.Send(Back, From)
	}
}

func (Value *Router) Peer(Data []byte, From netip.AddrPort) {
	if len(Data) < PeerLen {
		return
	}
	A := binary.BigEndian.Uint32(Data[5:9])
	B := binary.BigEndian.Uint32(Data[9:13])
	if A == 0 || B == 0 || A == B {
		return
	}
	if Value.Opts.Relay != nil && !Value.Opts.Relay(A, B) {
		return
	}
	Now := time.Now()
	Value.Lock.Lock()
	Src, OkS := Value.Peers[A]
	Dst, OkD := Value.Peers[B]
	if OkS && Src.Addr == From {
		Src.Seen = Now
		Value.Peers[A] = Src
	}
	Value.Lock.Unlock()
	if !OkS || Src.Addr != From || !OkD || Now.Sub(Dst.Seen) > Value.Ttl {
		return
	}
	if Dst.Addr == From {
		return
	}
	if Value.Opts.Send != nil {
		Value.Opts.Send(Data, Dst.Addr)
	}
}

func (Value *Router) Room(Data []byte, From netip.AddrPort) {
	if len(Data) < RoomLen || Value.Opts.Members == nil {
		return
	}
	A := binary.BigEndian.Uint32(Data[5:9])
	Gid := binary.BigEndian.Uint32(Data[9:13])
	if A == 0 || Gid == 0 {
		return
	}
	List := Value.Opts.Members(Gid)
	if !slices.Contains(List, A) {
		return
	}
	Now := time.Now()
	Value.Lock.Lock()
	Src, Known := Value.Peers[A]
	if !Known || Src.Addr != From {
		Value.Lock.Unlock()
		return
	}
	Src.Seen = Now
	Value.Peers[A] = Src
	Targets := make([]netip.AddrPort, 0, len(List))
	for _, Pid := range List {
		if Pid == A {
			continue
		}
		if Got, Has := Value.Peers[Pid]; Has && Now.Sub(Got.Seen) <= Value.Ttl && Got.Addr != From {
			Targets = append(Targets, Got.Addr)
		}
	}
	Value.Lock.Unlock()
	if Value.Opts.Send != nil {
		for _, Addr := range Targets {
			Value.Opts.Send(Data, Addr)
		}
	}
}

func (Value *Router) Prune(Now time.Time) {
	for Pid, Got := range Value.Peers {
		if Now.Sub(Got.Seen) > Value.Ttl {
			delete(Value.Peers, Pid)
		}
	}
}
