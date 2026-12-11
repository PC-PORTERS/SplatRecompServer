package Social

import (
	"encoding/binary"
	"net/netip"
	"sort"
	"strings"
	"testing"

	"splatrecompserver/src/Store"
)

type fakeAccounts struct {
	Passwords map[uint32]string
	BannedMap map[uint32]bool
	Pseudos   map[uint32]string
	Requests  map[[2]uint32]Store.FriendRequest
	Edges     map[[2]uint32]int64
}

func newFake() *fakeAccounts {
	return &fakeAccounts{Passwords: map[uint32]string{0x11111111: "passwordpass1234", 0x22222222: "passwordpass5678", 0x33333333: "passwordpass9999"},
		BannedMap: map[uint32]bool{}, Pseudos: map[uint32]string{}, Requests: map[[2]uint32]Store.FriendRequest{},
		Edges: map[[2]uint32]int64{}}
}

func (Value *fakeAccounts) Verify(Pid uint32, Password string) (bool, error) {
	Want, Known := Value.Passwords[Pid]
	return Known && Want == Password, nil
}
func (Value *fakeAccounts) Banned(Pid uint32) (bool, error) { return Value.BannedMap[Pid], nil }
func (Value *fakeAccounts) ClaimPseudo(Pid uint32, Pseudo string) (bool, error) {
	for Other, Name := range Value.Pseudos {
		if Other != Pid && strings.EqualFold(Name, Pseudo) {
			return false, nil
		}
	}
	Value.Pseudos[Pid] = Pseudo
	return true, nil
}
func (Value *fakeAccounts) PseudoOf(Pid uint32) (string, error) { return Value.Pseudos[Pid], nil }
func (Value *fakeAccounts) PIDForPseudo(Pseudo string) (uint32, error) {
	for Pid, Name := range Value.Pseudos {
		if strings.EqualFold(Name, Pseudo) {
			return Pid, nil
		}
	}
	return 0, nil
}
func (Value *fakeAccounts) PseudosFor(Pids []uint32) (map[uint32]string, error) {
	Out := map[uint32]string{}
	for _, Pid := range Pids {
		if Name, Known := Value.Pseudos[Pid]; Known {
			Out[Pid] = Name
		}
	}
	return Out, nil
}
func (Value *fakeAccounts) GetRequest(From uint32, To uint32) (Store.FriendRequest, bool, error) {
	Req, Known := Value.Requests[[2]uint32{From, To}]
	return Req, Known, nil
}
func (Value *fakeAccounts) SetRequest(From uint32, To uint32, State string, Created int64) error {
	Value.Requests[[2]uint32{From, To}] = Store.FriendRequest{From: From, To: To, Created: Created, State: State}
	return nil
}
func (Value *fakeAccounts) DeleteRequest(From uint32, To uint32, States ...string) error {
	Key := [2]uint32{From, To}
	if Req, Known := Value.Requests[Key]; Known {
		for _, State := range States {
			if Req.State == State {
				delete(Value.Requests, Key)
			}
		}
	}
	return nil
}
func (Value *fakeAccounts) CountPending(Pid uint32, Sent bool) (int, error) {
	Count := 0
	for Key, Req := range Value.Requests {
		if Req.State != Store.RequestPending {
			continue
		}
		if Sent && Key[0] == Pid {
			Count++
		}
		if !Sent && Key[1] == Pid {
			Count++
		}
	}
	return Count, nil
}
func (Value *fakeAccounts) ListFriends(Pid uint32) ([]uint32, error) {
	type row struct {
		Friend  uint32
		Created int64
	}
	var Rows []row
	for Key, Created := range Value.Edges {
		if Key[0] == Pid {
			Rows = append(Rows, row{Key[1], Created})
		}
	}
	sort.Slice(Rows, func(A int, B int) bool {
		if Rows[A].Created != Rows[B].Created {
			return Rows[B].Created > Rows[A].Created
		}
		return Rows[B].Friend > Rows[A].Friend
	})
	Out := []uint32{}
	for _, Row := range Rows {
		Out = append(Out, Row.Friend)
	}
	return Out, nil
}
func (Value *fakeAccounts) HasEdge(Pid uint32, Friend uint32) (bool, error) {
	_, Known := Value.Edges[[2]uint32{Pid, Friend}]
	return Known, nil
}
func (Value *fakeAccounts) AddEdge(Pid uint32, Friend uint32, Created int64) error {
	Value.Edges[[2]uint32{Pid, Friend}] = Created
	return nil
}
func (Value *fakeAccounts) DeleteEdge(Pid uint32, Friend uint32) error {
	delete(Value.Edges, [2]uint32{Pid, Friend})
	return nil
}
func (Value *fakeAccounts) PendingFor(Pid uint32, Limit int) ([]uint32, error) {
	var Rows []Store.FriendRequest
	for _, Req := range Value.Requests {
		if Req.To == Pid && Req.State == Store.RequestPending {
			Rows = append(Rows, Req)
		}
	}
	sort.Slice(Rows, func(A int, B int) bool {
		if Rows[A].Created != Rows[B].Created {
			return Rows[B].Created > Rows[A].Created
		}
		return Rows[B].From > Rows[A].From
	})
	Out := []uint32{}
	for _, Req := range Rows {
		if len(Out) >= Limit {
			break
		}
		Out = append(Out, Req.From)
	}
	return Out, nil
}

func testService() (*Service, *fakeAccounts, *int64) {
	Now := int64(1000000)
	Fake := newFake()
	Svc := New(Fake)
	Svc.Clock = func() int64 { return Now }
	return Svc, Fake, &Now
}

func TestSessionPseudoLookupPresence(t *testing.T) {
	Svc, _, _ := testService()
	if _, Err := Svc.OpenSession(0x11111111, "wrongpassword123"); Err == nil {
		t.Fatalf("wrong password must be refused")
	}
	Token1, Err := Svc.OpenSession(0x11111111, "passwordpass1234")
	if Err != nil {
		t.Fatalf("OpenSession: %v", Err)
	}
	Token2, Err := Svc.OpenSession(0x22222222, "passwordpass5678")
	if Err != nil {
		t.Fatalf("OpenSession2: %v", Err)
	}
	if _, Err := Svc.ClaimPseudo(0x11111111, "passwordpass1234", "Totocs"); Err != nil {
		t.Fatalf("ClaimPseudo: %v", Err)
	}
	if _, Err := Svc.ClaimPseudo(0x22222222, "passwordpass5678", "totocs"); Err == nil {
		t.Fatalf("case-insensitive duplicate pseudo must be refused")
	}
	if _, Err := Svc.ClaimPseudo(0x22222222, "passwordpass5678", "Mio"); Err != nil {
		t.Fatalf("ClaimPseudo2: %v", Err)
	}
	Found, Err := Svc.Lookup(Token1, "MIO", "192.0.2.1")
	if Err != nil || Found["found"] != true || Found["pid"] != "22222222" || Found["self"] != false {
		t.Fatalf("Lookup: %v %v", Found, Err)
	}
	Mode := strings.Repeat("ab", 44)
	Mutual, Full, Err := Svc.Heartbeat(Token1, Mode)
	if Err != nil || len(Mutual) != 0 || len(Full) != 0 {
		t.Fatalf("empty server list expected: %+v %+v %v", Mutual, Full, Err)
	}
	State, Err := Svc.SendRequest(Token1, "22222222")
	if Err != nil || State["state"] != "sent" {
		t.Fatalf("SendRequest: %v %v", State, Err)
	}
	Mutual, Full, Err = Svc.Heartbeat(Token1, Mode)
	if Err != nil || len(Full) != 1 || Full[0].PID != "22222222" || Full[0].Online || Full[0].Mutual || len(Mutual) != 0 {
		t.Fatalf("sent request must list the target offline non-mutual: %+v %+v %v", Mutual, Full, Err)
	}
	if _, _, Err := Svc.Heartbeat(Token2, Mode); Err != nil {
		t.Fatalf("Heartbeat2: %v", Err)
	}
	Mutual, Full, Err = Svc.Heartbeat(Token1, Mode)
	if Err != nil || len(Full) != 1 || !Full[0].Online || Full[0].Mutual || len(Mutual) != 0 {
		t.Fatalf("pending target online but not mutual yet: %+v %+v %v", Mutual, Full, Err)
	}
	if Err := Svc.AnswerRequest(Token2, "11111111", true); Err != nil {
		t.Fatalf("AnswerRequest: %v", Err)
	}
	Mutual, Full, Err = Svc.Heartbeat(Token1, Mode)
	if Err != nil || len(Mutual) != 1 || Mutual[0].PID != "22222222" || Mutual[0].Name != "Mio" || Mutual[0].Mode != Mode || !Full[0].Mutual {
		t.Fatalf("mutual presence wrong: %+v %+v %v", Mutual, Full, Err)
	}
}

func TestFriendRequests(t *testing.T) {
	Svc, Fake, _ := testService()
	Token1, _ := Svc.OpenSession(0x11111111, "passwordpass1234")
	Token2, _ := Svc.OpenSession(0x22222222, "passwordpass5678")
	Token3, _ := Svc.OpenSession(0x33333333, "passwordpass9999")
	Svc.ClaimPseudo(0x11111111, "passwordpass1234", "Totocs")
	Svc.ClaimPseudo(0x22222222, "passwordpass5678", "Mio")
	Svc.ClaimPseudo(0x33333333, "passwordpass9999", "Third")

	State, Err := Svc.SendRequest(Token1, "22222222")
	if Err != nil || State["state"] != "sent" {
		t.Fatalf("SendRequest: %v %v", State, Err)
	}
	if Ok, _ := Fake.HasEdge(0x11111111, 0x22222222); !Ok {
		t.Fatalf("sending a request must create the outgoing server edge")
	}
	if Ok, _ := Fake.HasEdge(0x22222222, 0x11111111); Ok {
		t.Fatalf("reverse edge must not exist before accept")
	}
	Pending, Err := Svc.PendingRequests(Token2)
	if Err != nil || len(Pending) != 1 || Pending[0].PID != "11111111" || Pending[0].Name != "Totocs" {
		t.Fatalf("PendingRequests: %+v %v", Pending, Err)
	}
	if Err := Svc.AnswerRequest(Token2, "11111111", true); Err != nil {
		t.Fatalf("AnswerRequest: %v", Err)
	}
	if Ok, _ := Fake.HasEdge(0x22222222, 0x11111111); !Ok {
		t.Fatalf("accepting must create the reverse server edge")
	}
	State, Err = Svc.SendRequest(Token1, "22222222")
	if Err != nil || State["state"] != "friends" {
		t.Fatalf("accepted request must read friends: %v %v", State, Err)
	}

	State, Err = Svc.SendRequest(Token3, "11111111")
	if Err != nil || State["state"] != "sent" {
		t.Fatalf("SendRequest3: %v %v", State, Err)
	}
	if Err := Svc.AnswerRequest(Token1, "33333333", false); Err != nil {
		t.Fatalf("decline: %v", Err)
	}
	State, Err = Svc.SendRequest(Token3, "11111111")
	if Err != nil || State["state"] != "sent" {
		t.Fatalf("re-request after decline: %v %v", State, Err)
	}
	Pending, _ = Svc.PendingRequests(Token1)
	if len(Pending) != 0 {
		t.Fatalf("declined request must stay silent, got %+v", Pending)
	}
	if Err := Svc.AnswerRequest(Token1, "33333333", true); Err == nil {
		t.Fatalf("answering a declined request must 404")
	}
	if Err := Svc.CancelRequest(Token1, "22222222"); Err != nil {
		t.Fatalf("CancelRequest: %v", Err)
	}
	if Ok, _ := Fake.HasEdge(0x11111111, 0x22222222); Ok {
		t.Fatalf("cancel must delete the outgoing server edge")
	}
	if Ok, _ := Fake.HasEdge(0x22222222, 0x11111111); !Ok {
		t.Fatalf("cancel must keep the other side edge until they remove too")
	}
}

func replyParts(t *testing.T, Data []byte) (uint8, []byte) {
	t.Helper()
	if !IsPacket(Data) {
		t.Fatalf("reply is not a friends frame: %x", Data)
	}
	Kind := Data[4]
	Header := 9
	if Kind >= KindPresence {
		Header = 41
	}
	if Header > len(Data) {
		t.Fatalf("short reply frame")
	}
	return Kind, Data[Header:]
}

func TestWireFlow(t *testing.T) {
	Svc, Fake, _ := testService()
	From := netip.MustParseAddrPort("127.0.0.1:50001")
	var Replies [][]byte
	Send := func(Data []byte, Addr netip.AddrPort) {
		Replies = append(Replies, append([]byte(nil), Data...))
	}
	Call := func(Kind uint8, Pid uint32, Token string, Payload []byte) (uint8, []byte) {
		Replies = nil
		Svc.Handle(frame(Kind, Pid, Token, Payload), From, Send)
		if len(Replies) != 1 {
			t.Fatalf("kind %d: got %d replies", Kind, len(Replies))
		}
		return replyParts(t, Replies[0])
	}

	Kind, Payload := Call(KindLogin, 0x11111111, "", append([]byte("passwordpass1234"), []byte("Totocs")...))
	if Kind != KindLoginOk {
		t.Fatalf("login kind %d", Kind)
	}
	Token1 := string(Payload)
	if len(Token1) != 32 {
		t.Fatalf("token len %d", len(Token1))
	}
	if Fake.Pseudos[0x11111111] != "Totocs" {
		t.Fatalf("pseudo not claimed on login: %v", Fake.Pseudos)
	}
	Kind, Payload = Call(KindLogin, 0x22222222, "", append([]byte("passwordpass5678"), []byte("Mio")...))
	if Kind != KindLoginOk {
		t.Fatalf("login2 kind %d", Kind)
	}
	Token2 := string(Payload)

	Kind, Payload = Call(KindLookup, 0x11111111, Token1, []byte("mio"))
	if Kind != KindLookupOk || Payload[0] != 1 {
		t.Fatalf("lookup: kind=%d payload=%x", Kind, Payload)
	}
	if Got := binary.LittleEndian.Uint32(Payload[1:5]); Got != 0x22222222 {
		t.Fatalf("lookup pid %08x", Got)
	}
	Kind, Payload = Call(KindLookup, 0x11111111, "deadbeefdeadbeefdeadbeefdeadbeef", []byte("Mio"))
	if Kind != KindError || binary.LittleEndian.Uint16(Payload[0:2]) != 401 {
		t.Fatalf("bad token: kind=%d payload=%x", Kind, Payload)
	}

	Kind, _ = Call(KindPresence, 0x22222222, Token2, nil)
	if Kind != KindPresenceOk {
		t.Fatalf("presence2 kind %d", Kind)
	}
	Req := binary.LittleEndian.AppendUint32(nil, 0x22222222)
	Kind, Payload = Call(KindRequest, 0x11111111, Token1, Req)
	if Kind != KindRequestOk || Payload[0] != 0 {
		t.Fatalf("request: kind=%d payload=%x", Kind, Payload)
	}
	Kind, Payload = Call(KindPresence, 0x22222222, Token2, nil)
	if Kind != KindPresenceOk {
		t.Fatalf("presence2b kind %d", Kind)
	}
	if binary.LittleEndian.Uint16(Payload[2:4]) != 1 || binary.LittleEndian.Uint32(Payload[4:8]) != 0x11111111 {
		t.Fatalf("pending request not in presence: %x", Payload)
	}

	Ans := binary.LittleEndian.AppendUint32(nil, 0x11111111)
	Ans = append(Ans, 1)
	Kind, _ = Call(KindAnswer, 0x22222222, Token2, Ans)
	if Kind != KindOk {
		t.Fatalf("answer kind %d", Kind)
	}
	Kind, Payload = Call(KindPresence, 0x11111111, Token1, nil)
	if Kind != KindPresenceOk {
		t.Fatalf("presence1 kind %d", Kind)
	}
	if binary.LittleEndian.Uint16(Payload[0:2]) != 1 {
		t.Fatalf("list count: %x", Payload)
	}
	if binary.LittleEndian.Uint32(Payload[2:6]) != 0x22222222 {
		t.Fatalf("list pid: %x", Payload)
	}
	NameLen := int(Payload[6])
	Name := string(Payload[7 : 7+NameLen])
	Off := 7 + NameLen
	ModeLen := int(Payload[Off])
	Flags := Payload[Off+1+ModeLen]
	if Name != "Mio" || Flags != 3 {
		t.Fatalf("list entry name=%q flags=%d payload=%x", Name, Flags, Payload)
	}
}
