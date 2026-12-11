package NexStream

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

var Short = errors.New("nexstream truncated")

type Reader struct {
	Data   []byte
	Pos    int
	Err    error
	Header bool
}

func NewReader(Data []byte, Header bool) *Reader {
	return &Reader{Data: Data, Header: Header}
}

func (Value *Reader) Fail() {
	Value.Err = Short
}

func (Value *Reader) Left() int {
	return len(Value.Data) - Value.Pos
}

func (Value *Reader) Rest() []byte {
	return Value.Data[Value.Pos:]
}

func (Value *Reader) Take(Size int) []byte {
	if Value.Err != nil {
		return nil
	}
	if Size < 0 || Size > Value.Left() {
		Value.Fail()
		return nil
	}
	Out := Value.Data[Value.Pos : Value.Pos+Size]
	Value.Pos += Size
	return Out
}

func (Value *Reader) U8() uint8 {
	Got := Value.Take(1)
	if Got == nil {
		return 0
	}
	return Got[0]
}

func (Value *Reader) U16() uint16 {
	Got := Value.Take(2)
	if Got == nil {
		return 0
	}
	return binary.LittleEndian.Uint16(Got)
}

func (Value *Reader) U32() uint32 {
	Got := Value.Take(4)
	if Got == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(Got)
}

func (Value *Reader) U64() uint64 {
	Got := Value.Take(8)
	if Got == nil {
		return 0
	}
	return binary.LittleEndian.Uint64(Got)
}

func (Value *Reader) Bool() bool {
	return Value.U8() != 0
}

func (Value *Reader) Pid() uint32 {
	return Value.U32()
}

func (Value *Reader) Text() string {
	Size := int(Value.U16())
	if Size == 0 {
		return ""
	}
	Got := Value.Take(Size)
	if Got == nil {
		return ""
	}
	if !utf8.Valid(Got) {
		Value.Fail()
		return ""
	}
	return string(Got[:len(Got)-1])
}

func (Value *Reader) Buffer() []byte {
	return Value.Take(int(Value.U32()))
}

func (Value *Reader) Qbuf() []byte {
	return Value.Take(int(Value.U16()))
}

func (Value *Reader) Count() int {
	N := Value.U32()
	if uint64(N) > uint64(Value.Left()) {
		Value.Fail()
		return 0
	}
	return int(N)
}

func (Value *Reader) Texts() []string {
	N := Value.Count()
	Out := make([]string, 0, N)
	for I := 0; I < N && Value.Err == nil; I++ {
		Out = append(Out, Value.Text())
	}
	return Out
}

func (Value *Reader) U32s() []uint32 {
	N := Value.Count()
	Out := make([]uint32, 0, N)
	for I := 0; I < N && Value.Err == nil; I++ {
		Out = append(Out, Value.U32())
	}
	return Out
}

func (Value *Reader) Struct(Go func(Sub *Reader, Ver uint8)) {
	if !Value.Header {
		Go(Value, 0)
		return
	}
	Ver := Value.U8()
	Raw := Value.Buffer()
	if Value.Err != nil {
		return
	}
	Sub := NewReader(Raw, true)
	Go(Sub, Ver)
	if Sub.Err != nil {
		Value.Err = Sub.Err
	}
}

func (Value *Reader) Any() (string, []byte) {
	Name := Value.Text()
	Value.U32()
	return Name, Value.Buffer()
}
