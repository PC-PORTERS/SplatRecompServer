package Nex

import (
	"fmt"
	"strconv"
	"time"

	AuthSvc "splatrecompserver/src/Auth"
	"splatrecompserver/src/Kerberos"
	"splatrecompserver/src/Limit"
	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Utils"
	"splatrecompserver/src/Version"
)

const (
	ProtoAuth  = 10
	SecurePid  = 2
	ServerName = "branch:origin/project/wup-agmj build:3_8_15_2004_0"
	MaxName    = 10
)

type Auth struct {
	Keys      *AuthSvc.Service
	Station   string
	Port      int
	Secure    []byte
	MinTag    string
	AcceptDev bool
	AcceptAll bool
	Latest    string
	IpRate    *Limit.Limiter
	PidRate   *Limit.Limiter
}

func NewAuth(Keys *AuthSvc.Service, Station string, Port int, Secure []byte, MinTag string, Latest string, AcceptDev bool, AcceptAll bool) *Auth {
	return &Auth{Keys: Keys, Station: Station, Port: Port, Secure: Secure, MinTag: MinTag, Latest: Latest,
		AcceptDev: AcceptDev, AcceptAll: AcceptAll,
		IpRate: Limit.New(60, 60, nil), PidRate: Limit.New(20, 60, nil)}
}

func (Value *Auth) Methods() Rmc.Methods {
	return Rmc.Methods{1: Value.Login, 2: Value.LoginEx, 3: Value.Ticket, 10: Value.Signup}
}

func (Value *Auth) Version() Rmc.Methods {
	return Rmc.Methods{1: Value.Check}
}

func ParseName(Name string) (uint32, error) {
	if Name == "" || len(Name) > MaxName {
		return 0, Rmc.Refuse(Rmc.BadUser)
	}
	for I := 0; I < len(Name); I++ {
		if Name[I] < '0' || Name[I] > '9' {
			return 0, Rmc.Refuse(Rmc.BadUser)
		}
	}
	Pid, Err := strconv.ParseUint(Name, 10, 64)
	if Err != nil || Pid == 0 || Pid > AuthSvc.MaxPid {
		return 0, Rmc.Refuse(Rmc.BadUser)
	}
	return uint32(Pid), nil
}

func (Value *Auth) Lookup(Pid uint32, From string) ([]byte, error) {
	Deny := Rmc.Refuse(Rmc.BadUser)
	if !Value.IpRate.Allow(From) {
		Utils.Warnf("auth %s throttled", From)
		return nil, Deny
	}
	if !Value.PidRate.Allow(fmt.Sprintf("%d/%s", Pid, From)) {
		Utils.Warnf("auth pid=%08x throttled", Pid)
		return nil, Deny
	}
	Bad, Err := Value.Keys.Banned(Pid)
	if Err != nil {
		return nil, Err
	}
	if Bad {
		Utils.Warnf("auth pid=%08x banned", Pid)
		return nil, Deny
	}
	Key, Found, Err := Value.Keys.Key(Pid)
	if Err != nil {
		return nil, Err
	}
	if !Found || Key == nil {
		Utils.Warnf("auth pid=%08x unknown", Pid)
		return nil, Deny
	}
	return Key, nil
}

func (Value *Auth) Seal(Pid uint32, Key []byte) ([]byte, error) {
	Session := Kerberos.RandomBytes(Kerberos.KeySize)
	Inner, Err := Kerberos.ServerTicket{Moment: time.Now(), Source: Pid, Session: Session}.Encrypt(Value.Secure)
	if Err != nil {
		return nil, Err
	}
	return Kerberos.ClientTicket{Session: Session, Target: SecurePid, Internal: Inner}.Encrypt(Key)
}

func (Value *Auth) Answer(Conn *Rmc.Conn, Name string, Out *NexStream.Writer) error {
	Pid, Err := ParseName(Name)
	if Err != nil {
		return Err
	}
	From := Conn.RemoteAddr().Addr().String()
	Key, Err := Value.Lookup(Pid, From)
	if Err != nil {
		return Err
	}
	Ticket, Err := Value.Seal(Pid, Key)
	if Err != nil {
		return Err
	}
	Station := Value.Station
	if Station == "" {
		Host := ""
		if Conn.RemoteAddr().Addr().IsLoopback() {
			Host = "127.0.0.1"
		}
		Station = fmt.Sprintf("prudps:/address=%s;port=%d;CID=1;PID=%d;sid=2;stream=10;type=2", Host, Value.Port, SecurePid)
	}
	Out.U32(Rmc.Ok)
	Out.Pid(Pid)
	Out.Buffer(Ticket)
	Out.Struct(1, func(Sub *NexStream.Writer) {
		Sub.Text(Station)
		Sub.U32(0)
		Sub.Text("prudp:/")
		if Sub.Header {
			Sub.U64(NexStream.DateTime(time.Now()))
		}
	})
	Out.Text(ServerName)
	Utils.Infof("auth pid=%08x ticket", Pid)
	return nil
}

func (Value *Auth) Login(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Name := In.Text()
	if Err := In.Err; Err != nil {
		return Err
	}
	return Value.Answer(Conn, Name, Out)
}

func (Value *Auth) LoginEx(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Name := In.Text()
	In.Any()
	if Err := In.Err; Err != nil {
		return Err
	}
	return Value.Answer(Conn, Name, Out)
}

func (Value *Auth) Ticket(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	From := In.Pid()
	To := In.Pid()
	if Err := In.Err; Err != nil {
		return Err
	}
	if To != SecurePid {
		return Rmc.Refuse(Rmc.BadUser)
	}
	Key, Err := Value.Lookup(From, Conn.RemoteAddr().Addr().String())
	if Err != nil {
		return Err
	}
	Sealed, Err := Value.Seal(From, Key)
	if Err != nil {
		return Err
	}
	Out.U32(Rmc.Ok)
	Out.Buffer(Sealed)
	return nil
}

func (Value *Auth) Signup(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Pid := In.U32()
	Password := In.Text()
	if Err := In.Err; Err != nil {
		return Err
	}
	Uuid, Token, Err := Value.Keys.Signup(Pid, Password)
	if Err != nil {
		return Rmc.Refuse(Rmc.BadUser)
	}
	Out.U32(Rmc.Ok)
	Out.Text(Uuid)
	Out.Text(Token)
	Utils.Infof("auth pid=%08x signed up", Pid)
	return nil
}

func (Value *Auth) Check(Conn *Rmc.Conn, In *NexStream.Reader, Out *NexStream.Writer) error {
	Tag := In.Text()
	if Err := In.Err; Err != nil {
		return Err
	}
	Ok, Detail := Version.Check(Tag, Value.MinTag, Value.Latest, Value.AcceptDev, Value.AcceptAll)
	Out.U32(Rmc.Ok)
	Out.Bool(Ok)
	Out.Text(Detail)
	Utils.Infof("version tag=%q ok=%t", Tag, Ok)
	return nil
}
