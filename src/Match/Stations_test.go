package Match

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"splatrecompserver/src/NexStream"
	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Station"
)

type fakeTransport struct {
	Pid    uint32
	Addr   netip.AddrPort
	Lock   sync.Mutex
	Frames [][]byte
}

func (Value *fakeTransport) Recv() ([]byte, bool) { return nil, false }
func (Value *fakeTransport) Send(Data []byte) error {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Value.Frames = append(Value.Frames, append([]byte(nil), Data...))
	return nil
}
func (Value *fakeTransport) Close()                     {}
func (Value *fakeTransport) Identity() uint32           { return Value.Pid }
func (Value *fakeTransport) Negotiated() uint8          { return 0 }
func (Value *fakeTransport) RemoteAddr() netip.AddrPort { return Value.Addr }
func (Value *fakeTransport) FirstFrame() []byte {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if len(Value.Frames) == 0 {
		return nil
	}
	return Value.Frames[0]
}

func fakeConn(Pid uint32, Addr string) (*Rmc.Conn, *fakeTransport) {
	Parsed := netip.MustParseAddrPort(Addr)
	Transport := &fakeTransport{Pid: Pid, Addr: Parsed}
	return Rmc.NewConn(Transport, nil), Transport
}

func enroll(t *testing.T, Matcher *Matchmaker, Conn *Rmc.Conn, Registered string) *Station.Url {
	t.Helper()
	Parsed, Err := Station.Parse(Registered)
	if Err != nil {
		t.Fatalf("parse registered url: %v", Err)
	}
	Out := NexStream.NewWriter(false)
	if Err := Matcher.Enroll(Conn, []*Station.Url{Parsed}, Out); Err != nil {
		t.Fatalf("Enroll: %v", Err)
	}
	Reader := NexStream.NewReader(Out.Bytes(), false)
	Reader.U32()
	Reader.U32()
	Own, Err := Station.Parse(Reader.Text())
	if Err != nil {
		t.Fatalf("parse own url: %v", Err)
	}
	return Own
}

func TestEnrollLocalPlayersGetDistinctLoopbackPublicIp(t *testing.T) {
	Matcher := New(Options{})
	Host, _ := fakeConn(0x1001, "127.0.0.1:50001")
	Joiner, _ := fakeConn(0x1002, "127.0.0.1:50002")
	OwnHost := enroll(t, Matcher, Host, "prudp:/address=10.61.244.46;port=10117;sid=15")
	OwnJoiner := enroll(t, Matcher, Joiner, "prudp:/address=10.199.252.12;port=10106;sid=15")
	if OwnHost.Get("address") == OwnJoiner.Get("address") {
		t.Fatalf("local players share public ip %s: a PIA host refuses a newcomer with its own public ip", OwnHost.Get("address"))
	}
	if OwnHost.Get("address") == "127.0.0.1" || OwnJoiner.Get("address") == "127.0.0.1" {
		t.Fatalf("public ip must be the distinct loopback, got host=%s joiner=%s", OwnHost.Get("address"), OwnJoiner.Get("address"))
	}
	Stored := Matcher.Urls[0x1001]
	if Stored[0].Get("address") != "127.0.0.1" || Stored[0].Get("port") != "10117" {
		t.Fatalf("stored peer endpoint must be loopback with real port kept, got %s", Stored[0])
	}

	Remote, _ := fakeConn(0x1003, "192.168.0.5:50003")
	OwnRemote := enroll(t, Matcher, Remote, "prudp:/address=10.1.2.3;port=10999;sid=15")
	if OwnRemote.Get("address") != "192.168.0.5" {
		t.Fatalf("remote player public ip changed: got %s", OwnRemote.Get("address"))
	}
	if Matcher.Urls[0x1003][0].Get("address") != "10.1.2.3" {
		t.Fatalf("remote player registered url changed: got %s", Matcher.Urls[0x1003][0])
	}
}

func TestProbeAndUrlsForLocalHostUseLoopback(t *testing.T) {
	Matcher := New(Options{})
	Host, HostWire := fakeConn(0x1001, "127.0.0.1:50001")
	Joiner, _ := fakeConn(0x1002, "127.0.0.1:50002")
	OwnHost := enroll(t, Matcher, Host, "prudp:/address=10.61.244.46;port=10117;sid=15")
	enroll(t, Matcher, Joiner, "prudp:/address=10.199.252.12;port=10106;sid=15")
	Room, Err := Matcher.Create(&Session{Open: true, Max: 8}, 0x1001, 0)
	if Err != nil {
		t.Fatalf("Create: %v", Err)
	}
	Matcher.Join(Room, 0x1001, 1)
	Matcher.Join(Room, 0x1002, 1)

	In := NexStream.NewWriter(false)
	WriteUrls(In, []*Station.Url{OwnHost})
	In.Text("prudp:/address=10.199.252.12;port=57492;probeinit=1;type=0")
	if Err := Matcher.Probe(Joiner, NexStream.NewReader(In.Bytes(), false), NexStream.NewWriter(false)); Err != nil {
		t.Fatalf("Probe: %v", Err)
	}
	Frame := HostWire.FirstFrame()
	for Attempts := 0; Frame == nil && Attempts != 200; Attempts++ {
		time.Sleep(10 * time.Millisecond)
		Frame = HostWire.FirstFrame()
	}
	if Frame == nil {
		t.Fatalf("no InitiateProbe forwarded to host")
	}
	FrameReader := NexStream.NewReader(Frame, false)
	InnerReader := NexStream.NewReader(FrameReader.Buffer(), false)
	InnerReader.U8()
	InnerReader.U32()
	if Method := InnerReader.U32(); Method != 2 {
		t.Fatalf("forwarded method = %d, want 2 (InitiateProbe)", Method)
	}
	Forwarded, Err := Station.Parse(InnerReader.Text())
	if Err != nil {
		t.Fatalf("parse forwarded station: %v", Err)
	}
	if Forwarded.Get("address") != "127.0.0.1" || Forwarded.Get("port") != "57492" {
		t.Fatalf("probe forwarded to %s, want 127.0.0.1:57492", Forwarded)
	}

	Matcher.Urls[0x1001][0].Set("address", "10.61.244.46")
	GidIn := NexStream.NewWriter(false)
	GidIn.U32(Room.Id)
	UrlsOut := NexStream.NewWriter(false)
	if Err := Matcher.UrlsFor(Joiner, NexStream.NewReader(GidIn.Bytes(), false), UrlsOut); Err != nil {
		t.Fatalf("UrlsFor: %v", Err)
	}
	Reader := NexStream.NewReader(UrlsOut.Bytes(), false)
	if Count := Reader.U32(); Count == 0 {
		t.Fatalf("UrlsFor returned no urls")
	}
	First, Err := Station.Parse(Reader.Text())
	if Err != nil {
		t.Fatalf("parse urls-for station: %v", Err)
	}
	if First.Get("address") != "127.0.0.1" || First.Get("port") != "10117" {
		t.Fatalf("session url for local host = %s, want 127.0.0.1:10117", First)
	}
	if Matcher.Urls[0x1001][0].Get("address") != "10.61.244.46" {
		t.Fatalf("UrlsFor mutated stored url: %s", Matcher.Urls[0x1001][0])
	}
}

func TestReplaceUpdatesPublicUrlPort(t *testing.T) {
	Matcher := New(Options{})
	Host, _ := fakeConn(0x1001, "127.0.0.1:50001")
	enroll(t, Matcher, Host, "prudp:/address=10.61.244.46;port=10117;sid=15")
	Public := Matcher.Urls[0x1001][1]
	if Public.Int("type") != 3 || Public.Get("port") != "50001" {
		t.Fatalf("precondition public url = %s", Public)
	}
	In := NexStream.NewWriter(false)
	In.Text("prudp:/address=10.61.244.46;port=10117;sid=15")
	In.Text("prudp:/address=10.61.244.46;port=10117;RVCID=4097;natf=1;natm=1;pmp=0;upnp=0")
	if Err := Matcher.Replace(Host, NexStream.NewReader(In.Bytes(), false), NexStream.NewWriter(false)); Err != nil {
		t.Fatalf("Replace: %v", Err)
	}
	Public = Matcher.Urls[0x1001][1]
	if Public.Get("port") != "10117" {
		t.Fatalf("public url port after replace = %s, want PIA port 10117", Public.Get("port"))
	}
	if Public.Get("natf") != "1" || Public.Get("natm") != "1" {
		t.Fatalf("public url nat fields not copied: %s", Public)
	}
}
