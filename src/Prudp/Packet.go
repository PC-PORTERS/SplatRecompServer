package Prudp

import (
	"crypto/hmac"
	"crypto/md5"
	"encoding/binary"
	"errors"
)

const (
	TypeSyn        = 0
	TypeConnect    = 1
	TypeData       = 2
	TypeDisconnect = 3
	TypePing       = 4

	FlagAck      = 0x001
	FlagReliable = 0x002
	FlagNeedAck  = 0x004
	FlagHasSize  = 0x008
	FlagMultiAck = 0x200

	OptSupport   = 0
	OptConnSig   = 1
	OptFragId    = 2
	OptUnrelSeq  = 3
	OptMaxStream = 4

	HeadSize = 2 + 12 + 16
	SigSize  = 16
)

var (
	BadPacket = errors.New("bad prudp packet")
	Magic     = []byte{0xEA, 0xD0}
)

type Packet struct {
	SrcPort uint8
	SrcKind uint8
	DstPort uint8
	DstKind uint8
	Type    uint8
	Flags   uint16
	Session uint8
	Sub     uint8
	Seq     uint16
	Sig     []byte
	Frag    uint8
	Minor   uint8
	Funcs   uint32
	MaxSub  uint8
	ConnSig []byte
	Unrel   uint16
	Payload []byte
}

func (Value *Packet) Head(OptSize int) []byte {
	Head := make([]byte, 12)
	Head[0] = 1
	Head[1] = uint8(OptSize)
	binary.LittleEndian.PutUint16(Head[2:], uint16(len(Value.Payload)))
	Head[4] = Value.SrcPort | Value.SrcKind<<4
	Head[5] = Value.DstPort | Value.DstKind<<4
	binary.LittleEndian.PutUint16(Head[6:], uint16(Value.Type)|Value.Flags<<4)
	Head[8] = Value.Session
	Head[9] = Value.Sub
	binary.LittleEndian.PutUint16(Head[10:], Value.Seq)
	return Head
}

func (Value *Packet) Opts() []byte {
	var Out []byte
	Add := func(Id uint8, Body ...byte) {
		Out = append(Out, Id, uint8(len(Body)))
		Out = append(Out, Body...)
	}
	switch Value.Type {
	case TypeSyn, TypeConnect:
		Add(OptSupport, binary.LittleEndian.AppendUint32(nil, uint32(Value.Minor)|Value.Funcs<<8)...)
		Add(OptConnSig, Value.ConnSig...)
		if Value.Type == TypeConnect {
			Add(OptUnrelSeq, binary.LittleEndian.AppendUint16(nil, Value.Unrel)...)
		}
		Add(OptMaxStream, Value.MaxSub)
	case TypeData:
		Add(OptFragId, Value.Frag)
	}
	return Out
}

func (Value *Packet) Encode() []byte {
	Opts := Value.Opts()
	Out := make([]byte, 0, HeadSize+len(Opts)+len(Value.Payload))
	Out = append(Out, Magic...)
	Out = append(Out, Value.Head(len(Opts))...)
	Out = append(Out, Value.Sig...)
	Out = append(Out, Opts...)
	return append(Out, Value.Payload...)
}

type Signer struct {
	Key []byte
	Sum []byte
}

func NewSigner(Access string) *Signer {
	Digest := md5.Sum([]byte(Access))
	var Total uint32
	for _, C := range []byte(Access) {
		Total += uint32(C)
	}
	return &Signer{Key: Digest[:], Sum: binary.LittleEndian.AppendUint32(nil, Total)}
}

func (Value *Signer) Sign(Pack *Packet, Session []byte, ConnSig []byte) []byte {
	Opts := Pack.Opts()
	Sum := hmac.New(md5.New, Value.Key)
	Sum.Write(Pack.Head(len(Opts))[4:])
	Sum.Write(Session)
	Sum.Write(Value.Sum)
	Sum.Write(ConnSig)
	Sum.Write(Opts)
	Sum.Write(Pack.Payload)
	return Sum.Sum(nil)
}

func DecodeOpts(Raw []byte, Pack *Packet) error {
	Seen := map[uint8]bool{}
	for len(Raw) > 0 {
		if len(Raw) < 2 || len(Raw) < 2+int(Raw[1]) {
			return BadPacket
		}
		Id := Raw[0]
		Body := Raw[2 : 2+int(Raw[1])]
		Raw = Raw[2+int(Raw[1]):]
		if Seen[Id] {
			return BadPacket
		}
		Seen[Id] = true
		switch {
		case Id == OptSupport && len(Body) == 4:
			Support := binary.LittleEndian.Uint32(Body)
			Pack.Minor, Pack.Funcs = uint8(Support), Support>>8
		case Id == OptConnSig && len(Body) == SigSize:
			Pack.ConnSig = Body
		case Id == OptFragId && len(Body) == 1:
			Pack.Frag = Body[0]
		case Id == OptUnrelSeq && len(Body) == 2:
			Pack.Unrel = binary.LittleEndian.Uint16(Body)
		case Id == OptMaxStream && len(Body) == 1:
			Pack.MaxSub = Body[0]
		default:
			return BadPacket
		}
	}
	var Want []uint8
	switch Pack.Type {
	case TypeSyn:
		Want = []uint8{OptSupport, OptConnSig, OptMaxStream}
	case TypeConnect:
		Want = []uint8{OptSupport, OptConnSig, OptUnrelSeq, OptMaxStream}
	case TypeData:
		Want = []uint8{OptFragId}
	}
	if len(Seen) != len(Want) {
		return BadPacket
	}
	for _, Id := range Want {
		if !Seen[Id] {
			return BadPacket
		}
	}
	return nil
}

func Decode(Raw []byte) ([]*Packet, error) {
	var Out []*Packet
	for len(Raw) > 0 {
		if len(Raw) < HeadSize || Raw[0] != Magic[0] || Raw[1] != Magic[1] || Raw[2] != 1 {
			return nil, BadPacket
		}
		OptSize := int(Raw[3])
		PaySize := int(binary.LittleEndian.Uint16(Raw[4:]))
		if len(Raw) < HeadSize+OptSize+PaySize {
			return nil, BadPacket
		}
		Kind := binary.LittleEndian.Uint16(Raw[8:])
		Pack := &Packet{
			SrcPort: Raw[6] & 0xF, SrcKind: Raw[6] >> 4,
			DstPort: Raw[7] & 0xF, DstKind: Raw[7] >> 4,
			Type: uint8(Kind & 0xF), Flags: Kind >> 4,
			Session: Raw[10], Sub: Raw[11],
			Seq:     binary.LittleEndian.Uint16(Raw[12:]),
			Sig:     Raw[14:30],
			Payload: Raw[HeadSize+OptSize : HeadSize+OptSize+PaySize],
		}
		if Err := DecodeOpts(Raw[HeadSize:HeadSize+OptSize], Pack); Err != nil {
			return nil, Err
		}
		Out = append(Out, Pack)
		Raw = Raw[HeadSize+OptSize+PaySize:]
	}
	return Out, nil
}

func IsPacket(Raw []byte) bool {
	return len(Raw) >= HeadSize && Raw[0] == Magic[0] && Raw[1] == Magic[1] && Raw[2] == 1
}

func PeekPort(Raw []byte) (uint8, bool) {
	Packs, Err := Decode(Raw)
	if Err != nil || len(Packs) == 0 {
		return 0, false
	}
	return Packs[0].DstPort, true
}
