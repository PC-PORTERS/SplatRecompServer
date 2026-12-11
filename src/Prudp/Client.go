package Prudp

import (
	"bytes"
	"crypto/rc4"
	"errors"
	"net/netip"
	"sync"
	"time"
)

const (
	FragSize   = 1300
	WinSize    = 1024
	QueueSize  = 256
	MaxMessage = 1 << 20
	Rc4Key     = "CD&ML"
)

type WaitKey struct {
	Kind uint8
	Id   uint16
}

type Wait struct {
	Data   []byte
	Next   time.Time
	Resent int
}

type Client struct {
	Server   *Server
	Key      ConnKey
	Local    uint8
	Remote   uint8
	RemoteS  []byte
	Minor    uint8
	Pid      uint32
	Cid      uint32
	SessKey  []byte
	FirstPay []byte
	FirstRes []byte
	Queue    chan []byte
	Closed   chan struct{}
	Lock     sync.Mutex
	Dead     bool
	Leaving  bool
	Enc      *rc4.Cipher
	Dec      *rc4.Cipher
	NextId   uint16
	Want     uint16
	Window   map[uint16]*Packet
	Waiting  map[WaitKey]*Wait
	Frags    []byte
	Seen     time.Time
	PingAt   time.Time
	GiveUp   time.Time
}

func NewClient(Host *Server, Key ConnKey, Hello *Packet, Pid uint32, Cid uint32, SessKey []byte, Answer []byte) *Client {
	Now := time.Now()
	Rc4 := SessKey
	if Rc4 == nil {
		Rc4 = []byte(Rc4Key)
	}
	Enc, _ := rc4.NewCipher(Rc4)
	Dec, _ := rc4.NewCipher(Rc4)
	return &Client{
		Server: Host, Key: Key, Local: RandomByte(), Remote: Hello.Session,
		RemoteS: bytes.Clone(Hello.ConnSig), Minor: Hello.Minor,
		Pid: Pid, Cid: Cid, SessKey: SessKey,
		FirstPay: bytes.Clone(Hello.Payload), FirstRes: Answer,
		Queue: make(chan []byte, QueueSize), Closed: make(chan struct{}),
		Enc: Enc, Dec: Dec, NextId: 1, Want: 2,
		Window: map[uint16]*Packet{}, Waiting: map[WaitKey]*Wait{},
		Seen: Now, PingAt: Now.Add(PingGap),
	}
}

func (Value *Client) SameHello(Pack *Packet) bool {
	return bytes.Equal(Value.FirstPay, Pack.Payload)
}

func (Value *Client) Identity() uint32 {
	return Value.Pid
}

func (Value *Client) ConnId() uint32 {
	return Value.Cid
}

func (Value *Client) Negotiated() uint8 {
	return Value.Minor
}

func (Value *Client) RemoteAddr() netip.AddrPort {
	return Value.Key.Addr
}

func (Value *Client) Recv() ([]byte, bool) {
	select {
	case Msg := <-Value.Queue:
		return Msg, true
	default:
	}
	select {
	case Msg := <-Value.Queue:
		return Msg, true
	case <-Value.Closed:
		select {
		case Msg := <-Value.Queue:
			return Msg, true
		default:
			return nil, false
		}
	}
}

func (Value *Client) Done() <-chan struct{} {
	return Value.Closed
}

func (Value *Client) Send(Data []byte) error {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Dead || Value.Leaving {
		return errors.New("prudp closed")
	}
	Frag := uint8(1)
	for len(Data) > 0 {
		Part := Data
		if len(Part) <= FragSize {
			Frag = 0
		} else {
			Part = Data[:FragSize]
		}
		Clear := make([]byte, len(Part))
		Value.Enc.XORKeyStream(Clear, Part)
		Value.Push(&Packet{Type: TypeData, Flags: FlagReliable | FlagNeedAck | FlagHasSize, Frag: Frag, Payload: Clear})
		Data = Data[len(Part):]
		if Frag++; Frag == 0 {
			Frag = 1
		}
	}
	return nil
}

func (Value *Client) Stamp(Pack *Packet) {
	Pack.SrcPort, Pack.SrcKind = Value.Server.LocalPort(), StreamKind
	Pack.DstPort, Pack.DstKind = Value.Key.Port, Value.Key.Kind
	Pack.Session = Value.Local
	Pack.Sig = Value.Server.Signer.Sign(Pack, Value.SessKey, Value.RemoteS)
}

func (Value *Client) Push(Pack *Packet) {
	Pack.Seq = Value.NextId
	Value.NextId++
	Value.Stamp(Pack)
	Raw := Pack.Encode()
	Value.Waiting[WaitKey{Pack.Type, Pack.Seq}] = &Wait{Data: Raw, Next: time.Now().Add(ResendGap)}
	Value.Server.Raw(Raw, Value.Key.Addr)
}

func (Value *Client) Plain(Pack *Packet) {
	Value.Stamp(Pack)
	Value.Server.Raw(Pack.Encode(), Value.Key.Addr)
}

func (Value *Client) Close() {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Dead {
		return
	}
	for I := 0; I < 3; I++ {
		Value.Plain(&Packet{Type: TypeDisconnect})
	}
	Value.Drop()
}

func (Value *Client) Finish() {
	Value.Lock.Lock()
	if Value.Dead {
		Value.Lock.Unlock()
		return
	}
	Value.Leaving = true
	Value.GiveUp = time.Now().Add(DropGap)
	Value.Lock.Unlock()
	<-Value.Closed
}

func (Value *Client) Drop() {
	if Value.Dead {
		return
	}
	Value.Dead = true
	Value.Waiting = nil
	close(Value.Closed)
}
