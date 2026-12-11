package Rmc

import (
	"errors"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Utils"
)

type Conn struct {
	Transport
	Services Services
	Head     bool
	Next     atomic.Uint32
	Lock     sync.Mutex
}

func NewConn(Link Transport, Table Services) *Conn {
	Out := &Conn{Transport: Link, Services: Table, Head: Link.Negotiated() >= 3}
	Out.Next.Store(1)
	return Out
}

func (Value *Conn) Run() {
	for {
		Msg, Alive := Value.Recv()
		if !Alive {
			return
		}
		if Err := Value.Dispatch(Msg); Err != nil {
			Utils.Warnf("rmc %s: %v", Value.RemoteAddr(), Err)
			Total.Add(1)
			Value.Close()
			return
		}
	}
}

func (Value *Conn) Dispatch(Msg []byte) error {
	In := NexStream.NewReader(Msg, Value.Head)
	Size := In.U32()
	if In.Err != nil || int(Size) != In.Left() {
		return ErrBad
	}
	First := In.U8()
	Call := First&CallFlag != 0
	Proto := uint16(First &^ CallFlag)
	if Proto == WideId {
		Proto = In.U16()
	}
	if In.Err != nil {
		return ErrBad
	}
	if !Call {
		return nil
	}
	Id := In.U32()
	Method := In.U32()
	if In.Err != nil {
		return ErrBad
	}
	Utils.Debugf("rmc proto=%d method=%d left=%d", Proto, Method, In.Left())
	Out := NexStream.NewWriter(Value.Head)
	Code := Value.Invoke(Proto, Method, In, Out)
	return Value.Reply(Proto, Id, Method, Code, Out.Bytes())
}

func (Value *Conn) Invoke(Proto uint16, Method uint32, In *NexStream.Reader, Out *NexStream.Writer) (Code uint32) {
	Go := Value.Services[Proto][Method]
	if Go == nil {
		Utils.Debugf("rmc proto=%d method=%d missing", Proto, Method)
		return NotImplemented
	}
	defer func() {
		if Panic := recover(); Panic != nil {
			Utils.Errorf("rmc %d/%d panic: %v %s", Proto, Method, Panic, debug.Stack())
			Total.Add(1)
			Code = Failure
		}
	}()
	Raw := In.Rest()
	Err := Go(Value, In, Out)
	var Denied *Error
	switch {
	case Err == nil:
		return 0
	case errors.As(Err, &Denied):
		return Denied.Code
	default:
		Utils.Warnf("rmc %d/%d %s: %v dump=%x", Proto, Method, Value.RemoteAddr(), Err, Raw[:Min(len(Raw), MaxDump)])
		Total.Add(1)
		return Failure
	}
}

func ProtoHead(Out *NexStream.Writer, Proto uint16, Flag uint8) {
	if Proto < WideId {
		Out.U8(uint8(Proto) | Flag)
		return
	}
	Out.U8(WideId | Flag)
	Out.U16(Proto)
}

func (Value *Conn) Reply(Proto uint16, Id uint32, Method uint32, Code uint32, Body []byte) error {
	Inner := NexStream.NewWriter(false)
	ProtoHead(Inner, Proto, 0)
	if Code == 0 {
		Inner.Bool(true)
		Inner.U32(Id)
		Inner.U32(Method | AnswerFlag)
		Inner.Write(Body)
	} else {
		Inner.Bool(false)
		Inner.U32(Code)
		Inner.U32(Id)
	}
	return Value.Emit(Inner.Bytes())
}

func (Value *Conn) Emit(Inner []byte) error {
	Out := NexStream.NewWriter(false)
	Out.Buffer(Inner)
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	return Value.Send(Out.Bytes())
}

func (Value *Conn) Request(Proto uint16, Method uint32, Fill func(Out *NexStream.Writer)) error {
	Inner := NexStream.NewWriter(false)
	ProtoHead(Inner, Proto, CallFlag)
	Inner.U32(Value.Next.Add(1) - 1)
	Inner.U32(Method)
	Body := NexStream.NewWriter(Value.Head)
	Fill(Body)
	Inner.Write(Body.Bytes())
	return Value.Emit(Inner.Bytes())
}

func Min(A int, B int) int {
	if A < B {
		return A
	}
	return B
}
