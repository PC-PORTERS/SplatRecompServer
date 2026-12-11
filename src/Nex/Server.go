package Nex

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	AuthSvc "splatrecompserver/src/Auth"
	"splatrecompserver/src/Config"
	"splatrecompserver/src/Kerberos"
	"splatrecompserver/src/Match"
	"splatrecompserver/src/Nat"
	"splatrecompserver/src/Prudp"
	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Router"
	"splatrecompserver/src/Social"
	"splatrecompserver/src/Utils"
)

const (
	AccessKey = "6f599f81"
	MaxTotal  = 1024
	MaxPerIp  = 32
	MaxPacket = 2048
)

type Options struct {
	Cfg     Config.Config
	Keys    *AuthSvc.Service
	Matcher *Match.Matchmaker
	Router  *Router.Router
	Nat     *Nat.Server
	Friends *Social.Service
	Idle    time.Duration
}

type Server struct {
	Opts   Options
	Conn   *net.UDPConn
	AuthS  *Prudp.Server
	SecS   *Prudp.Server
	Wait   sync.WaitGroup
	Limits *Gate
}

type Gate struct {
	Max   int
	Each  int
	Lock  sync.Mutex
	Total int
	Seen  map[string]int
}

func NewGate(Max int, Each int) *Gate {
	return &Gate{Max: Max, Each: Each, Seen: map[string]int{}}
}

func (Value *Gate) Enter(Ip string) bool {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Total >= Value.Max || Value.Seen[Ip] >= Value.Each {
		return false
	}
	Value.Total++
	Value.Seen[Ip]++
	return true
}

func (Value *Gate) Leave(Ip string) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Total--
	if Value.Seen[Ip]--; Value.Seen[Ip] <= 0 {
		delete(Value.Seen, Ip)
	}
}

func Start(Opts Options) (*Server, error) {
	Secure := Kerberos.RandomBytes(16)
	Host := Opts.Cfg.StationHost()
	Out := &Server{Opts: Opts, Limits: NewGate(MaxTotal, MaxPerIp)}
	Station := ""
	if Host != "" {
		Station = fmt.Sprintf("prudps:/address=%s;port=%d;CID=1;PID=%d;sid=2;stream=10;type=2", Host, Opts.Cfg.UdpPort, SecurePid)
	}
	Backend := NewAuth(Opts.Keys, Station, Opts.Cfg.UdpPort, Secure, Opts.Cfg.MinTag, Opts.Cfg.LatestTag, Opts.Cfg.AcceptDev, Opts.Cfg.AcceptAll)
	Send := Out.Send
	Conn, Err := ListenUdp(Opts.Cfg.Listen, Opts.Cfg.UdpPort)
	if Err != nil {
		return nil, fmt.Errorf("udp %d: %w", Opts.Cfg.UdpPort, Err)
	}
	Out.Conn = Conn
	Out.AuthS = Prudp.New(Prudp.Options{Access: AccessKey, Port: 1, Idle: Opts.Idle,
		Handle: Out.Route(Rmc.Services{ProtoAuth: Backend.Methods(), Rmc.VersionProto: Backend.Version()}), Send: Send})
	Out.SecS = Prudp.New(Prudp.Options{Access: AccessKey, Secure: Secure, Port: 2, Idle: Opts.Idle,
		Handle: Out.Route(Opts.Matcher.Services()), Send: Send})
	Out.AuthS.Wait.Add(1)
	go Out.AuthS.Sweep()
	Out.SecS.Wait.Add(1)
	go Out.SecS.Sweep()
	Out.Wait.Add(1)
	go Out.Loop()
	Utils.Infof("listen %s:%d advertise %s", Opts.Cfg.Listen, Opts.Cfg.UdpPort, Host)
	return Out, nil
}

func ListenUdp(Host string, Port int) (*net.UDPConn, error) {
	Bind := netip.IPv4Unspecified()
	if Host != "" && Host != "0.0.0.0" && Host != "::" {
		Parsed, Err := netip.ParseAddr(Host)
		if Err != nil {
			return nil, Err
		}
		Bind = Parsed
	}
	return net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(Bind, uint16(Port))))
}

func (Value *Server) Send(Data []byte, Addr netip.AddrPort) {
	if Value.Conn != nil {
		_, _ = Value.Conn.WriteToUDPAddrPort(Data, Addr)
	}
}

func (Value *Server) Loop() {
	defer Value.Wait.Done()
	Buf := make([]byte, MaxPacket)
	for {
		Size, Addr, Err := Value.Conn.ReadFromUDPAddrPort(Buf)
		if Err != nil {
			if errors.Is(Err, net.ErrClosed) {
				return
			}
			continue
		}
		Fixed := netip.AddrPortFrom(Addr.Addr().Unmap(), Addr.Port())
		Frame := Buf[:Size]
		switch {
		case Prudp.IsPacket(Frame):
			if Port, Ok := Prudp.PeekPort(Frame); Ok && Port == 2 {
				Value.SecS.HandleDatagram(Frame, Fixed)
			} else {
				Value.AuthS.HandleDatagram(Frame, Fixed)
			}
		case Value.Opts.Router != nil && Router.IsPacket(Frame):
			Value.Opts.Router.Handle(Frame, Fixed)
		case Value.Opts.Friends != nil && Social.IsPacket(Frame):
			Value.Opts.Friends.Handle(Frame, Fixed, Value.Send)
		case Value.Opts.Nat != nil && Nat.IsProbe(Frame):
			Value.Opts.Nat.Handle(Frame, Fixed)
		}
	}
}

func (Value *Server) Close() {
	Value.SecS.Close()
	Value.AuthS.Close()
	if Value.Conn != nil {
		Value.Conn.Close()
	}
	Value.Wait.Wait()
}

func (Value *Server) Route(Table Rmc.Services) func(*Prudp.Client) {
	return func(Peer *Prudp.Client) {
		Ip := Peer.RemoteAddr().Addr().String()
		if !Value.Limits.Enter(Ip) {
			Utils.Warnf("conn %s refused", Ip)
			Peer.Close()
			return
		}
		defer Value.Limits.Leave(Ip)
		Link := Rmc.NewConn(Peer, Table)
		Value.Opts.Matcher.Opened(Link)
		defer Value.Opts.Matcher.Closed(Link)
		if Peer.Identity() != 0 && Value.Opts.Keys != nil {
			if Err := Value.Opts.Keys.Touch(Peer.Identity()); Err != nil {
				Utils.Warnf("seen pid=%08x: %v", Peer.Identity(), Err)
			}
		}
		Link.Run()
	}
}
