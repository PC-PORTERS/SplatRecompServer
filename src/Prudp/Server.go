package Prudp

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"splatrecompserver/src/Kerberos"
)

const (
	StreamKind  = 10
	ServerMinor = 4
	PingGap     = 30 * time.Second
	ResendGap   = time.Second
	ResendMax   = 10
	DropGap     = 5 * time.Second
	TicketAge   = 60 * time.Minute
)

type ConnKey struct {
	Addr netip.AddrPort
	Port uint8
	Kind uint8
}

type Options struct {
	Access string
	Secure []byte
	Port   uint8
	Idle   time.Duration
	Handle func(Value *Client)
	Send   func(Data []byte, Addr netip.AddrPort)
}

type Server struct {
	Options Options
	Signer  *Signer
	Conn    *net.UDPConn
	Emit    func(Data []byte, Addr netip.AddrPort)
	Lock    sync.Mutex
	Peers   map[ConnKey]*Client
	Wait    sync.WaitGroup
	Key     []byte
	Stop    chan struct{}
	Once    sync.Once
}

type Login struct {
	Pid     uint32
	Cid     uint32
	Session []byte
	Answer  []byte
}

func RandomByte() uint8 {
	var One [1]byte
	_, _ = rand.Read(One[:])
	return One[0]
}

func New(Opts Options) *Server {
	return &Server{Options: Opts, Signer: NewSigner(Opts.Access), Peers: map[ConnKey]*Client{},
		Key: Kerberos.RandomBytes(16), Emit: Opts.Send, Stop: make(chan struct{})}
}

func Listen(Host string, Port int, Opts Options) (*Server, error) {
	Bind := netip.IPv4Unspecified()
	if Host != "" && Host != "0.0.0.0" && Host != "::" {
		Parsed, Err := netip.ParseAddr(Host)
		if Err != nil {
			return nil, Err
		}
		Bind = Parsed
	}
	Conn, Err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(Bind, uint16(Port))))
	if Err != nil {
		return nil, Err
	}
	Out := New(Opts)
	Out.Conn = Conn
	Out.Emit = Out.Direct
	Out.Wait.Add(2)
	go Out.Read()
	go Out.Sweep()
	return Out, nil
}

func (Value *Server) Direct(Data []byte, Addr netip.AddrPort) {
	_, _ = Value.Conn.WriteToUDPAddrPort(Data, Addr)
}

func (Value *Server) LocalPort() uint8 {
	return Value.Options.Port
}

func (Value *Server) Close() {
	Value.Once.Do(func() { close(Value.Stop) })
	if Value.Conn != nil {
		_ = Value.Conn.Close()
	}
	for _, Peer := range Value.Snapshot() {
		Peer.Close()
	}
	Value.Wait.Wait()
}

func (Value *Server) Forget(Key ConnKey, Peer *Client) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Peers[Key] == Peer {
		delete(Value.Peers, Key)
	}
}

func (Value *Server) Snapshot() []*Client {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Out := make([]*Client, 0, len(Value.Peers))
	for _, Peer := range Value.Peers {
		Out = append(Out, Peer)
	}
	return Out
}

func (Value *Server) Raw(Data []byte, Addr netip.AddrPort) {
	if Value.Emit != nil {
		Value.Emit(Data, Addr)
		return
	}
	if Value.Conn != nil {
		_, _ = Value.Conn.WriteToUDPAddrPort(Data, Addr)
	}
}

func (Value *Server) ConnSig(Addr netip.AddrPort) []byte {
	Raw := Addr.Addr().As4()
	Sum := hmac.New(md5.New, Value.Key)
	Sum.Write(Raw[:])
	Sum.Write(binary.BigEndian.AppendUint16(nil, Addr.Port()))
	return Sum.Sum(nil)
}

func (Value *Server) HandleDatagram(Data []byte, Addr netip.AddrPort) {
	Packs, Err := Decode(Data)
	if Err != nil {
		return
	}
	for _, Pack := range Packs {
		if Err := Value.Route(Pack, Addr); Err != nil {
			continue
		}
	}
}

func (Value *Server) Read() {
	defer Value.Wait.Done()
	Buf := make([]byte, 2048)
	for {
		Size, Addr, Err := Value.Conn.ReadFromUDPAddrPort(Buf)
		if Err != nil {
			if errors.Is(Err, net.ErrClosed) {
				return
			}
			continue
		}
		Value.HandleDatagram(Buf[:Size], netip.AddrPortFrom(Addr.Addr().Unmap(), Addr.Port()))
	}
}

func (Value *Server) Sweep() {
	defer Value.Wait.Done()
	Tick := time.NewTicker(5 * time.Second)
	defer Tick.Stop()
	for {
		select {
		case <-Value.Stop:
			return
		case Now := <-Tick.C:
			for _, Peer := range Value.Snapshot() {
				Peer.Tick(Now)
			}
		}
	}
}

func (Value *Server) Route(Pack *Packet, Addr netip.AddrPort) error {
	if !Addr.Addr().Is4() {
		return BadPacket
	}
	if Pack.DstPort != Value.LocalPort() || Pack.DstKind != StreamKind {
		return fmt.Errorf("bad stream %d/%d", Pack.DstPort, Pack.DstKind)
	}
	Ack := Pack.Flags&FlagAck != 0
	switch {
	case Pack.Type == TypeSyn && !Ack:
		return Value.Syn(Pack, Addr)
	case Pack.Type == TypeConnect && !Ack:
		return Value.Connect(Pack, Addr)
	}
	Value.Lock.Lock()
	Peer := Value.Peers[ConnKey{Addr, Pack.SrcPort, Pack.SrcKind}]
	Value.Lock.Unlock()
	if Peer == nil {
		return errors.New("no peer")
	}
	return Peer.Handle(Pack)
}
