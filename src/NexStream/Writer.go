package NexStream

import (
	"encoding/binary"
)

type Writer struct {
	Data   []byte
	Header bool
}

func NewWriter(Header bool) *Writer {
	return &Writer{Header: Header}
}

func (Value *Writer) Bytes() []byte {
	return Value.Data
}

func (Value *Writer) Write(Raw []byte) {
	Value.Data = append(Value.Data, Raw...)
}

func (Value *Writer) U8(Number uint8) {
	Value.Data = append(Value.Data, Number)
}

func (Value *Writer) U16(Number uint16) {
	Value.Data = binary.LittleEndian.AppendUint16(Value.Data, Number)
}

func (Value *Writer) U32(Number uint32) {
	Value.Data = binary.LittleEndian.AppendUint32(Value.Data, Number)
}

func (Value *Writer) U64(Number uint64) {
	Value.Data = binary.LittleEndian.AppendUint64(Value.Data, Number)
}

func (Value *Writer) Pid(Number uint32) {
	Value.U32(Number)
}

func (Value *Writer) Bool(Yes bool) {
	if Yes {
		Value.U8(1)
		return
	}
	Value.U8(0)
}

func (Value *Writer) Text(Text string) {
	Value.U16(uint16(len(Text) + 1))
	Value.Data = append(Value.Data, Text...)
	Value.U8(0)
}

func (Value *Writer) Buffer(Raw []byte) {
	Value.U32(uint32(len(Raw)))
	Value.Write(Raw)
}

func (Value *Writer) Qbuf(Raw []byte) {
	Value.U16(uint16(len(Raw)))
	Value.Write(Raw)
}

func (Value *Writer) Texts(List []string) {
	Value.U32(uint32(len(List)))
	for _, Text := range List {
		Value.Text(Text)
	}
}

func (Value *Writer) U32s(List []uint32) {
	Value.U32(uint32(len(List)))
	for _, Number := range List {
		Value.U32(Number)
	}
}

func (Value *Writer) Struct(Ver uint8, Go func(Sub *Writer)) {
	if !Value.Header {
		Go(Value)
		return
	}
	Sub := NewWriter(true)
	Go(Sub)
	Value.U8(Ver)
	Value.Buffer(Sub.Data)
}
