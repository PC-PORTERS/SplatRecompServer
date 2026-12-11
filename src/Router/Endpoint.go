package Router

import (
	"net/netip"
)

const (
	KindRegister uint8 = 0x01
	KindAck      uint8 = 0x02
	KindPeer     uint8 = 0x03
	KindRoom     uint8 = 0x04
	KindPing     uint8 = 0x05
	HeadLen            = 5
	PeerLen            = 13
	RoomLen            = 13
	CtrlLen            = 9
	PortBase           = 10000
	PortSpan           = 256
)

var Magic = [4]byte{'S', 'P', 'R', 'T'}

func IsPacket(Data []byte) bool {
	return len(Data) >= HeadLen && Data[0] == Magic[0] && Data[1] == Magic[1] && Data[2] == Magic[2] && Data[3] == Magic[3]
}

func Virtual(Pid uint32) (string, int) {
	Ip := netip.AddrFrom4([4]byte{
		10,
		byte((Pid >> 15) & 0xFF),
		byte((Pid >> 7) & 0xFF),
		byte(1 + (Pid & 0x7F)),
	})
	return Ip.String(), PortBase + int((Pid>>23)&0xFF)
}

func ParseVirtual(Host string, Port int) (uint32, bool) {
	if Port < PortBase || Port >= PortBase+PortSpan {
		return 0, false
	}
	Addr, Err := netip.ParseAddr(Host)
	if Err != nil || !Addr.Is4() {
		return 0, false
	}
	B := Addr.As4()
	if B[0] != 10 || B[3] < 1 || B[3] > 128 {
		return 0, false
	}
	Pid := (uint32(Port-PortBase) << 23) | (uint32(B[1]) << 15) | (uint32(B[2]) << 7) | uint32(B[3]-1)
	if Pid == 0 {
		return 0, false
	}
	return Pid, true
}
