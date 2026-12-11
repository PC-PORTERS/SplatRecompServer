package Match

import (
	"fmt"
	"strings"

	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Router"
	"splatrecompserver/src/Station"
	"splatrecompserver/src/Utils"
)

const (
	ProtoSecure = 11
	UrlPublic   = 3
)

func ReadUrls(In *NexStream.Reader) []*Station.Url {
	Texts := In.Texts()
	Out := make([]*Station.Url, 0, len(Texts))
	for _, Text := range Texts {
		if In.Err != nil {
			break
		}
		Url, Err := Station.Parse(Text)
		if Err != nil {
			In.Fail()
			break
		}
		Out = append(Out, Url)
	}
	return Out
}

func ReadUrl(In *NexStream.Reader) *Station.Url {
	Url, Err := Station.Parse(In.Text())
	if Err != nil {
		In.Fail()
	}
	return Url
}

func WriteUrls(Out *NexStream.Writer, Urls []*Station.Url) {
	Out.U32(uint32(len(Urls)))
	for _, Url := range Urls {
		Out.Text(Url.String())
	}
}

func (Value *Matchmaker) Secure() Rmc.Methods {
	return Rmc.Methods{
		1: Value.Register,
		4: Value.RegisterEx,
		7: Value.Replace,
		8: Value.Report,
	}
}

func (Value *Matchmaker) Register(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Urls := ReadUrls(In)
	if Err := In.Err; Err != nil {
		return Err
	}
	return Value.Enroll(Conn, Urls, Out)
}

func (Value *Matchmaker) RegisterEx(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Urls := ReadUrls(In)
	In.Any()
	if Err := In.Err; Err != nil {
		return Err
	}
	return Value.Enroll(Conn, Urls, Out)
}

func (Value *Matchmaker) Enroll(Conn *Rmc.Conn, Urls []*Station.Url, Out *NexStream.Writer) error {
	Pid := Conn.Identity()
	From := Conn.RemoteAddr()
	Host, Port := From.Addr().String(), int(From.Port())
	Utils.Infof("register pid=%08x urls=%v", Pid, Urls)
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Cid++
	Own := Station.New("prudp")
	if len(Urls) > 0 {
		Own = Urls[0].Copy()
	}
	PubHost := Host
	Local := From.Addr().IsLoopback()
	if Value.Opts.Active() {
		PubHost, Port = Router.Virtual(Pid)
	} else if Local {
		// Same-host players: every game socket is on loopback, but a PIA host refuses a
		// newcomer sharing its own public IP. Give each player its own loopback IP as
		// public address, and point peer-facing endpoints at 127.0.0.1 (real bind), port kept.
		PubHost = Value.AssignLocalIp(Pid)
	} else if Value.Opts.LanPub != "" && Private(Host) {
		PubHost = Value.Opts.LanPub
	}
	Own.Set("address", PubHost)
	Own.SetInt("port", Port)
	Own.SetInt("type", UrlPublic)
	Own.SetInt("RVCID", int(Value.Cid))
	delete(Value.NatPort, Pid)
	Value.DropUrls(Pid)
	if Value.Live[Pid] != nil {
		Value.Live[Pid] = map[*Rmc.Conn]bool{Conn: true}
	}
	Value.Rvc[Value.Cid] = Pid
	Value.Conns[Pid] = Conn
	if Value.Opts.Active() {
		Value.Urls[Pid] = []*Station.Url{Own}
	} else {
		Keep := make([]*Station.Url, 0, len(Urls)+1)
		for _, Url := range Urls {
			Dup := Url.Copy()
			Addr := Dup.Get("address")
			if Local {
				Dup.Set("address", "127.0.0.1")
			} else if Addr == "" || Addr == "0.0.0.0" || strings.HasPrefix(Addr, "127.") {
				Dup.Set("address", Host)
			}
			Keep = append(Keep, Dup)
		}
		Value.Urls[Pid] = append(Keep, Own)
	}
	Out.U32(Rmc.Ok)
	Out.U32(Value.Cid)
	Out.Text(Own.String())
	return nil
}

func (Value *Matchmaker) Replace(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	Old := ReadUrl(In)
	Next := ReadUrl(In)
	if Err := In.Err; Err != nil {
		return Err
	}
	Pid := Conn.Identity()
	Utils.Infof("replace pid=%08x %s -> %s", Pid, Old, Next)
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	List := Value.Urls[Pid]
	Done := false
	for I, Have := range List {
		if Value.Opts.Active() || (Have.Int("port") == Old.Int("port") && Have.Int("type") == Old.Int("type")) {
			Fresh := Next.Copy()
			if Value.Opts.Active() {
				Host, Port := Router.Virtual(Pid)
				Fresh.Set("address", Host)
				Fresh.SetInt("port", Port)
				Fresh.SetInt("type", UrlPublic)
			} else if _, IsLocal := Value.LocalIp(Pid); IsLocal {
				Fresh.Set("address", "127.0.0.1")
			}
			List[I] = Fresh
			Done = true
			break
		}
	}
	if !Done && len(List) < 2 {
		Fresh := Next.Copy()
		if _, IsLocal := Value.LocalIp(Pid); IsLocal {
			Fresh.Set("address", "127.0.0.1")
		}
		List = append(List, Fresh)
	}
	if Done && !Value.Opts.Active() {
		// The public URL still names the NEX socket from login; peers must reach the PIA
		// socket instead. Port = measured NAT port if known, else the replacement (PIA) port.
		for _, Item := range List {
			if Item.Int("type") != UrlPublic {
				continue
			}
			Port := Next.Int("port")
			if Measured, Known := Value.NatPort[Pid]; Known {
				Port = Measured
			}
			Item.SetInt("port", Port)
			for _, Field := range []string{"natf", "natm", "pmp", "upnp"} {
				Item.SetInt(Field, Next.Int(Field))
			}
		}
	}
	Value.Urls[Pid] = List
	return nil
}

func (Value *Matchmaker) Report(Conn *Rmc.Conn, In *NexStream.Reader, _ *NexStream.Writer) error {
	ReportId := In.U32()
	Bin := In.Qbuf()
	if Err := In.Err; Err != nil {
		return Err
	}
	Shown := Bin
	if len(Shown) > 32 {
		Shown = Shown[:32]
	}
	Utils.Infof("report pid=%08x id=%d %x", Conn.Identity(), ReportId, Shown)
	return nil
}

func (Value *Matchmaker) LocalIp(Pid uint32) (string, bool) {
	Ip, Ok := Value.PubIp[Pid]
	return Ip, Ok
}

func (Value *Matchmaker) AssignLocalIp(Pid uint32) string {
	if Ip, Ok := Value.PubIp[Pid]; Ok {
		return Ip
	}
	Ip := fmt.Sprintf("127.0.0.%d", 10+len(Value.PubIp))
	Value.PubIp[Pid] = Ip
	Value.Fake[Ip] = true
	return Ip
}

func Private(Host string) bool {
	if strings.HasPrefix(Host, "10.") || strings.HasPrefix(Host, "192.168.") {
		return true
	}
	if strings.HasPrefix(Host, "172.") {
		return true
	}
	if strings.HasPrefix(Host, "127.") || strings.HasPrefix(Host, "fd") || strings.HasPrefix(Host, "fe80") {
		return true
	}
	return Host == "::1"
}
