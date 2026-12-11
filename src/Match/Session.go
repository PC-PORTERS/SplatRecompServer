package Match

import (
	"bytes"
	"time"

	"splatrecompserver/src/NexStream"
)

type Session struct {
	Id        uint32
	Owner     uint32
	Host      uint32
	Min       uint16
	Max       uint16
	Policy    uint32
	PolicyArg uint32
	Flags     uint32
	State     uint32
	Desc      string
	Game      uint32
	Attribs   []uint32
	Open      bool
	System    uint32
	AppData   []byte
	Members   uint32
	Score     uint8
	Key       []byte
	Option    uint32
	Param     []byte
	Started   uint64
	PassUser  string
	Refer     uint32
	PassOn    bool
	SystemOn  bool
}

func DecodeSession(In *NexStream.Reader) *Session {
	Out := &Session{Param: []byte{0, 0, 0, 0}}
	In.Struct(func(Sub *NexStream.Reader, _ uint8) {
		Out.Id = Sub.U32()
		Out.Owner = Sub.Pid()
		Out.Host = Sub.Pid()
		Out.Min = Sub.U16()
		Out.Max = Sub.U16()
		Out.Policy = Sub.U32()
		Out.PolicyArg = Sub.U32()
		Out.Flags = Sub.U32()
		Out.State = Sub.U32()
		Out.Desc = Sub.Text()
	})
	In.Struct(func(Sub *NexStream.Reader, Ver uint8) {
		Out.Game = Sub.U32()
		Out.Attribs = Sub.U32s()
		Out.Open = Sub.Bool()
		Out.System = Sub.U32()
		Out.AppData = bytes.Clone(Sub.Buffer())
		Out.Members = Sub.U32()
		Out.Score = Sub.U8()
		Out.Key = bytes.Clone(Sub.Buffer())
		Out.Option = Sub.U32()
		if Ver >= 1 {
			Out.Param = DecodeParam(Sub)
			Out.Started = Sub.U64()
		}
		if Ver >= 2 {
			Out.PassUser = Sub.Text()
		}
		if Ver >= 3 {
			Out.Refer = Sub.U32()
			Out.PassOn = Sub.Bool()
			Out.SystemOn = Sub.Bool()
		}
	})
	return Out
}

func (Value *Session) Encode(Out *NexStream.Writer) {
	Out.Struct(0, func(Sub *NexStream.Writer) {
		Sub.U32(Value.Id)
		Sub.Pid(Value.Owner)
		Sub.Pid(Value.Host)
		Sub.U16(Value.Min)
		Sub.U16(Value.Max)
		Sub.U32(Value.Policy)
		Sub.U32(Value.PolicyArg)
		Sub.U32(Value.Flags)
		Sub.U32(Value.State)
		Sub.Text(Value.Desc)
	})
	Out.Struct(3, func(Sub *NexStream.Writer) {
		Sub.U32(Value.Game)
		Sub.U32s(Value.Attribs)
		Sub.Bool(Value.Open)
		Sub.U32(Value.System)
		Sub.Buffer(Value.AppData)
		Sub.U32(Value.Members)
		Sub.U8(Value.Score)
		Sub.Buffer(Value.Key)
		Sub.U32(Value.Option)
		if !Sub.Header {
			return
		}
		Sub.Struct(0, func(P *NexStream.Writer) { P.Write(Value.Param) })
		Sub.U64(Value.Started)
		Sub.Text(Value.PassUser)
		Sub.U32(Value.Refer)
		Sub.Bool(Value.PassOn)
		Sub.Bool(Value.SystemOn)
	})
}

func DecodeParam(In *NexStream.Reader) []byte {
	Out := NexStream.NewWriter(In.Header)
	In.Struct(func(Sub *NexStream.Reader, _ uint8) {
		N := Sub.Count()
		Out.U32(uint32(N))
		for I := 0; I < N; I++ {
			Out.Text(Sub.Text())
			CopyVariant(Sub, Out)
		}
	})
	return Out.Bytes()
}

func CopyVariant(In *NexStream.Reader, Out *NexStream.Writer) {
	Kind := In.U8()
	switch Kind {
	case 0:
		Out.U8(Kind)
	case 1:
		Got := In.U64()
		if int64(Got) >= 0 {
			Kind = 6
		}
		Out.U8(Kind)
		Out.U64(Got)
	case 2, 5, 6:
		Out.U8(Kind)
		Out.U64(In.U64())
	case 3:
		Out.U8(Kind)
		Out.Bool(In.Bool())
	case 4:
		Out.U8(Kind)
		Out.Text(In.Text())
	default:
		In.Fail()
	}
}

func SkipCriteria(In *NexStream.Reader) {
	In.Struct(func(Sub *NexStream.Reader, _ uint8) {
		Sub.Texts()
		Sub.Text()
		Sub.Text()
		Sub.Text()
		Sub.Text()
		Sub.Bool()
		Sub.Bool()
		Sub.Bool()
		Sub.U32()
		Sub.U16()
	})
}

type Ask struct {
	Room    *Session
	Gid     uint32
	Message string
	Count   uint16
}

func DecodeAuto(In *NexStream.Reader) *Ask {
	Out := &Ask{}
	In.Struct(func(Sub *NexStream.Reader, _ uint8) {
		Out.Room = DecodeSession(Sub)
		Sub.U32s()
		Sub.U32()
		Sub.U32()
		Out.Message = Sub.Text()
		Out.Count = Sub.U16()
		N := Sub.Count()
		for I := 0; I < N && Sub.Err == nil; I++ {
			SkipCriteria(Sub)
		}
		Sub.U32s()
	})
	return Out
}

func DecodeCreate(In *NexStream.Reader) *Ask {
	Out := &Ask{Count: 1}
	In.Struct(func(Sub *NexStream.Reader, _ uint8) {
		Out.Room = DecodeSession(Sub)
		Sub.U32s()
		Sub.U32()
		Sub.U32()
		Out.Message = Sub.Text()
		if Sub.Left() >= 2 {
			Out.Count = Sub.U16()
		}
	})
	return Out
}

func DecodeJoin(In *NexStream.Reader) *Ask {
	Out := &Ask{}
	In.Struct(func(Sub *NexStream.Reader, _ uint8) {
		Out.Gid = Sub.U32()
		Sub.U32s()
		Sub.U32()
		Sub.U32()
		Sub.U8()
		Sub.Text()
		Sub.Text()
		Out.Message = Sub.Text()
	})
	return Out
}

type Event struct {
	Pid  uint32
	Kind uint32
	A    uint32
	B    uint32
	C    uint32
	Text string
}

func (Value Event) Encode(Out *NexStream.Writer) {
	Out.Struct(0, func(Sub *NexStream.Writer) {
		Sub.Pid(Value.Pid)
		Sub.U32(Value.Kind)
		Sub.Pid(Value.A)
		Sub.Pid(Value.B)
		Sub.Text(Value.Text)
		Sub.Pid(Value.C)
	})
}

func Stamp() uint64 {
	return NexStream.DateTime(time.Now())
}
