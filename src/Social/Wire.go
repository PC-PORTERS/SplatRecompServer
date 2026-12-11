package Social

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"splatrecompserver/src/Utils"
)

// Friends wire protocol over the single server UDP port (same demux as PRUDP/SPRT).
// Frame: magic "SFRD" | kind u8 | pid u32 LE | token[32] bytes (authenticated kinds only) | payload.
// Login payload: password[16] bytes + pseudo (rest, may be empty).
// Presence payload: mode hex text (0 or 88 chars).
// Lookup payload: pseudo text. Request/Answer payload: target pid u32 LE (+ accept u8 for Answer).
// Responses share the header (pid = the caller's pid): LoginOk payload is the 32-char hex token,
// PresenceOk payload is the binary list below, LookupOk starts with a found byte, RequestOk has one
// state byte (0 sent, 1 friends), Ok is empty, Error payload is status u16 LE + len u8 + message.
// PresenceOk payload: u16 count, then per friend pid u32, nameLen u8, name, modeLen u8, mode,
// flags u8 (bit0 online, bit1 mutual); then u16 count and per request pid u32, nameLen u8, name.
const (
	KindLogin      = 1
	KindLoginOk    = 2
	KindPresence   = 10
	KindPresenceOk = 11
	KindLookup     = 12
	KindLookupOk   = 13
	KindRequest    = 14
	KindRequestOk  = 15
	KindAnswer     = 16
	KindCancel     = 17
	KindOk         = 18
	KindError      = 99
)

var Magic = [4]byte{'S', 'F', 'R', 'D'}

func IsPacket(Data []byte) bool {
	return len(Data) >= 9 && Data[0] == Magic[0] && Data[1] == Magic[1] && Data[2] == Magic[2] && Data[3] == Magic[3]
}

func frame(Kind uint8, Pid uint32, Token string, Payload []byte) []byte {
	Out := make([]byte, 0, 41+len(Payload))
	Out = append(Out, Magic[:]...)
	Out = append(Out, Kind)
	Out = binary.LittleEndian.AppendUint32(Out, Pid)
	if Kind >= KindPresence {
		Raw := []byte(Token)
		for len(Raw) > 32 {
			Raw = Raw[:31]
		}
		for len(Raw) != 32 {
			Raw = append(Raw, 0)
		}
		Out = append(Out, Raw...)
	}
	Out = append(Out, Payload...)
	return Out
}

func errorFrame(Pid uint32, Token string, Err error) []byte {
	Status := 500
	Message := "internal error"
	var Refused *Error
	if errors.As(Err, &Refused) {
		Status, Message = Refused.Status, Refused.Message
	} else {
		Utils.Errorf("friends wire: %v", Err)
	}
	Raw := []byte(Message)
	if len(Raw) > 200 {
		Raw = Raw[:200]
	}
	Payload := binary.LittleEndian.AppendUint16(nil, uint16(Status))
	Payload = append(Payload, byte(len(Raw)))
	Payload = append(Payload, Raw...)
	return frame(KindError, Pid, Token, Payload)
}

func (Value *Service) replyError(Send func([]byte, netip.AddrPort), From netip.AddrPort, Pid uint32, Token string, Err error) {
	Send(errorFrame(Pid, Token, Err), From)
}

// Handle processes one friends datagram and replies on Send.
func (Value *Service) Handle(Data []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	if !IsPacket(Data) {
		return
	}
	Kind := Data[4]
	Pid := binary.LittleEndian.Uint32(Data[5:9])
	Rest := Data[9:]
	if Kind == KindLogin {
		Value.handleLogin(Pid, Rest, From, Send)
		return
	}
	if 32 > len(Rest) {
		Value.replyError(Send, From, Pid, "", Refuse(401, "session expired"))
		return
	}
	Token := string(Rest[:32])
	Payload := Rest[32:]
	if Value.PIDOf(Token) != Pid || Pid == 0 {
		Value.replyError(Send, From, Pid, Token, Refuse(401, "session expired"))
		return
	}
	switch Kind {
	case KindPresence:
		Value.handlePresence(Pid, Token, Payload, From, Send)
	case KindLookup:
		Value.handleLookup(Pid, Token, Payload, From, Send)
	case KindRequest:
		Value.handleRequest(Pid, Token, Payload, From, Send)
	case KindAnswer:
		Value.handleAnswer(Pid, Token, Payload, From, Send)
	case KindCancel:
		Value.handleCancel(Pid, Token, Payload, From, Send)
	default:
		Value.replyError(Send, From, Pid, Token, Refuse(400, "unknown friends request"))
	}
}

func (Value *Service) handleLogin(Pid uint32, Payload []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	if 16 > len(Payload) {
		Value.replyError(Send, From, Pid, "", Refuse(401, "unknown player or wrong password"))
		return
	}
	if !Value.AllowAuth(From.Addr().String()) {
		Value.replyError(Send, From, Pid, "", Refuse(429, "too many attempts, try again later"))
		return
	}
	Password := string(Payload[:16])
	Token, Err := Value.OpenSession(Pid, Password)
	if Err != nil {
		Value.replyError(Send, From, Pid, "", Err)
		return
	}
	if len(Payload) > 16 {
		Pseudo := string(Payload[16:])
		if Clean, Valid := CleanPseudo(Pseudo); Valid && !Reserved[strings.ToLower(Clean)] {
			if _, Err := Value.Accounts.ClaimPseudo(Pid, Clean); Err != nil {
				Utils.Errorf("pseudo claim on login failed: %v", Err)
			}
		}
	}
	Send(frame(KindLoginOk, Pid, "", []byte(Token)), From)
}

func (Value *Service) handlePresence(Pid uint32, Token string, Payload []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	_, Full, Err := Value.Heartbeat(Token, string(Payload))
	if Err != nil {
		Value.replyError(Send, From, Pid, Token, Err)
		return
	}
	Requests, Err := Value.PendingRequests(Token)
	if Err != nil {
		Value.replyError(Send, From, Pid, Token, Err)
		return
	}
	Out := binary.LittleEndian.AppendUint16(nil, uint16(len(Full)))
	for _, Entry := range Full {
		Out = binary.LittleEndian.AppendUint32(Out, mustPid(Entry.PID))
		Out = appendName(Out, Entry.Name)
		Out = appendName(Out, Entry.Mode)
		var Flags byte
		if Entry.Online {
			Flags |= 1
		}
		if Entry.Mutual {
			Flags |= 2
		}
		Out = append(Out, Flags)
	}
	Out = binary.LittleEndian.AppendUint16(Out, uint16(len(Requests)))
	for _, Req := range Requests {
		Out = binary.LittleEndian.AppendUint32(Out, mustPid(Req.PID))
		Out = appendName(Out, Req.Name)
	}
	Send(frame(KindPresenceOk, Pid, Token, Out), From)
}

func appendName(Out []byte, Text string) []byte {
	Raw := []byte(Text)
	if len(Raw) > 200 {
		Raw = Raw[:200]
	}
	Out = append(Out, byte(len(Raw)))
	return append(Out, Raw...)
}

func mustPid(Hex string) uint32 {
	Number, Err := strconv.ParseUint(Hex, 16, 32)
	if Err != nil {
		return 0
	}
	return uint32(Number)
}

func (Value *Service) handleLookup(Pid uint32, Token string, Payload []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	Found, Err := Value.Lookup(Token, string(Payload), From.Addr().String())
	if Err != nil {
		Value.replyError(Send, From, Pid, Token, Err)
		return
	}
	if Found["found"] != true {
		Send(frame(KindLookupOk, Pid, Token, []byte{0}), From)
		return
	}
	PayloadOut := []byte{1}
	Target := uint32(0)
	if Text, IsText := Found["pid"].(string); IsText {
		Target = mustPid(Text)
	}
	PayloadOut = binary.LittleEndian.AppendUint32(PayloadOut, Target)
	Name, _ := Found["pseudo"].(string)
	PayloadOut = appendName(PayloadOut, Name)
	var Flags byte
	if Found["online"] == true {
		Flags |= 1
	}
	if Found["self"] == true {
		Flags |= 2
	}
	PayloadOut = append(PayloadOut, Flags)
	Send(frame(KindLookupOk, Pid, Token, PayloadOut), From)
}

func targetPid(Payload []byte) (uint32, bool) {
	if 4 > len(Payload) {
		return 0, false
	}
	return binary.LittleEndian.Uint32(Payload[:4]), true
}

func (Value *Service) handleRequest(Pid uint32, Token string, Payload []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	Target, Ok := targetPid(Payload)
	if !Ok {
		Value.replyError(Send, From, Pid, Token, Refuse(400, "invalid player"))
		return
	}
	Result, Err := Value.SendRequest(Token, HexPid(Target))
	if Err != nil {
		Value.replyError(Send, From, Pid, Token, Err)
		return
	}
	State := byte(0)
	if Result["state"] == "friends" {
		State = 1
	}
	Send(frame(KindRequestOk, Pid, Token, []byte{State}), From)
}

func (Value *Service) handleAnswer(Pid uint32, Token string, Payload []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	Target, Ok := targetPid(Payload)
	if !Ok || 5 > len(Payload) {
		Value.replyError(Send, From, Pid, Token, Refuse(400, "invalid player"))
		return
	}
	Err := Value.AnswerRequest(Token, HexPid(Target), Payload[4] != 0)
	if Err != nil {
		Value.replyError(Send, From, Pid, Token, Err)
		return
	}
	Send(frame(KindOk, Pid, Token, nil), From)
}

func (Value *Service) handleCancel(Pid uint32, Token string, Payload []byte, From netip.AddrPort, Send func([]byte, netip.AddrPort)) {
	Target, Ok := targetPid(Payload)
	if !Ok {
		Value.replyError(Send, From, Pid, Token, Refuse(400, "invalid player"))
		return
	}
	if Err := Value.CancelRequest(Token, HexPid(Target)); Err != nil {
		Value.replyError(Send, From, Pid, Token, Err)
		return
	}
	Send(frame(KindOk, Pid, Token, nil), From)
}
