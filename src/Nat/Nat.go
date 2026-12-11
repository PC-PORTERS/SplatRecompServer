package Nat

import (
	"encoding/binary"
	"net/netip"
	"sync"
	"time"

	"splatrecompserver/src/Limit"
)

const (
	MsgSize = 16
	SeeMax  = 16
	SeeOld  = 120 * time.Second
)

type Seen struct {
	Port int
	At   time.Time
}

type Server struct {
	Host  string
	Send  func(Data []byte, Addr netip.AddrPort)
	Rate  *Limit.Limiter
	Lock  sync.Mutex
	Notes map[string][]Seen
}

func IsProbe(Data []byte) bool {
	if len(Data) < MsgSize {
		return false
	}
	switch binary.BigEndian.Uint32(Data) {
	case 1, 2, 3, 4, 5, 101, 102, 103:
		return true
	}
	return false
}

func NewShared(Host string, Send func(Data []byte, Addr netip.AddrPort)) *Server {
	return &Server{Host: Host, Send: Send, Rate: Limit.New(100, 10, nil), Notes: map[string][]Seen{}}
}

func (Value *Server) Handle(Data []byte, From netip.AddrPort) {
	if len(Data) < MsgSize || !From.Addr().Is4() {
		return
	}
	if !Value.Rate.Allow(From.Addr().String()) {
		return
	}
	Kind := binary.BigEndian.Uint32(Data)
	switch Kind {
	case 1, 2, 3, 4, 5, 101, 102, 103:
	default:
		return
	}
	Value.See(From.Addr().String(), int(From.Port()))
	Own, Err := netip.ParseAddr(Value.Host)
	if (Err != nil || !Own.Is4()) && From.Addr().IsLoopback() {
		Own = netip.AddrFrom4([4]byte{127, 0, 0, 1})
		Err = nil
	}
	if Err != nil || !Own.Is4() {
		return
	}
	Src := From.Addr().As4()
	Mine := Own.As4()
	Back := binary.BigEndian.AppendUint32(nil, Kind)
	Back = binary.BigEndian.AppendUint32(Back, uint32(From.Port()))
	Back = append(Back, Src[:]...)
	Back = append(Back, Mine[:]...)
	if Value.Send != nil {
		Value.Send(Back, From)
	}
}

func (Value *Server) See(Host string, Port int) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	List, Known := Value.Notes[Host]
	if !Known && len(Value.Notes) >= 65536 {
		for Other := range Value.Notes {
			delete(Value.Notes, Other)
			break
		}
	}
	List = append(List, Seen{Port, time.Now()})
	if len(List) > SeeMax {
		List = List[len(List)-SeeMax:]
	}
	Value.Notes[Host] = List
}

func (Value *Server) Consume(Host string) (int, bool) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	List := Value.Notes[Host]
	Now := time.Now()
	for len(List) > 0 && Now.Sub(List[len(List)-1].At) > SeeOld {
		List = List[:len(List)-1]
	}
	if len(List) == 0 {
		delete(Value.Notes, Host)
		return 0, false
	}
	Port := List[len(List)-1].Port
	List = List[:len(List)-1]
	if len(List) == 0 {
		delete(Value.Notes, Host)
	} else {
		Value.Notes[Host] = List
	}
	return Port, true
}
