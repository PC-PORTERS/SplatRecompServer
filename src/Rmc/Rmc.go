package Rmc

import (
	"fmt"
	"net/netip"
	"sync/atomic"

	"splatrecompserver/src/NexStream"
)

const (
	Ok             = 0x00010001
	NotImplemented = 0x80010002
	Failure        = 0x80010005
	BadUser        = 0x80030064
	SessionVoid    = 0x80030073
	SessionFull    = 0x800300C8
	Denied         = 0x800300D9
	SessionShut    = 0x800300DB
	CallFlag       = 0x80
	AnswerFlag     = 0x8000
	WideId         = 0x7F
	MaxDump        = 256
	VersionProto   = 100
	VersionCheck   = 1
	SignupProto    = 10
	SignupMethod   = 10
)

type Error struct {
	Code uint32
}

func (Value *Error) Error() string {
	return fmt.Sprintf("rmc %08x", Value.Code)
}

func Refuse(Code uint32) error {
	return &Error{Code: Code}
}

type Transport interface {
	Recv() ([]byte, bool)
	Send(Data []byte) error
	Close()
	Identity() uint32
	Negotiated() uint8
	RemoteAddr() netip.AddrPort
}

type Handler func(Conn *Conn, In *NexStream.Reader, Out *NexStream.Writer) error

type Methods map[uint32]Handler

type Services map[uint16]Methods

var ErrBad = BadError{}

type BadError struct{}

func (Value BadError) Error() string {
	return "bad rmc frame"
}

var Total atomic.Uint64

func Failures() uint64 {
	return Total.Load()
}
