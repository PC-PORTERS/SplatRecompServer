package Match

import (
	"crypto/rand"
	"encoding/binary"
	"slices"
	"sync"
	"time"

	"splatrecompserver/src/Rmc"
	"splatrecompserver/src/Station"
	"splatrecompserver/src/Utils"
)

const (
	FillDefault  = 90 * time.Second
	MaxPlayers   = 8
	MaxOwn       = 3
	MaxRooms     = 512
	RoomTtl      = 600 * time.Second
	MaxMsg       = 200
	NotifyGap    = 200 * time.Millisecond
	JoinKind     = 3001
	FirstGid     = 0x1000
	MaxGid       = 0x7FFFFFFF
	FirstCid     = 0x1000
	KeySize      = 32
	ProtoNotify  = 14
	NotifyMethod = 1
)

type NatFace interface {
	Consume(Host string) (int, bool)
}

type Options struct {
	Fill   float64
	LanPub string
	Host   string
	Port   int
	Nat    NatFace
}

func (Value *Options) Active() bool {
	return Value.Host != "" && Value.Port > 0
}

type Spot struct {
	Host string
	Port int
}

type Matchmaker struct {
	Opts    Options
	Fill    time.Duration
	Lock    sync.Mutex
	Stopped bool
	Next    uint32
	Order   []uint32
	Rooms   map[uint32]*Session
	Members map[uint32][]uint32
	Ends    map[uint32]time.Time
	Timers  map[uint32]*time.Timer
	Gone    map[uint32]time.Time
	Urls    map[uint32][]*Station.Url
	Conns   map[uint32]*Rmc.Conn
	Live    map[uint32]map[*Rmc.Conn]bool
	Peers   map[uint32]Spot
	NatPort map[uint32]int
	Rvc     map[uint32]uint32
	Fake    map[string]bool
	PubIp   map[uint32]string
	Cid     uint32
}

func New(Opts Options) *Matchmaker {
	Fill := FillDefault
	if Opts.Fill > 0 {
		Fill = time.Duration(Opts.Fill * float64(time.Second))
	}
	return &Matchmaker{Opts: Opts, Fill: Fill, Next: FirstGid,
		Rooms: map[uint32]*Session{}, Members: map[uint32][]uint32{},
		Ends: map[uint32]time.Time{}, Timers: map[uint32]*time.Timer{}, Gone: map[uint32]time.Time{},
		Urls: map[uint32][]*Station.Url{}, Conns: map[uint32]*Rmc.Conn{},
		Live: map[uint32]map[*Rmc.Conn]bool{}, Peers: map[uint32]Spot{}, NatPort: map[uint32]int{},
		Rvc: map[uint32]uint32{}, Fake: map[string]bool{}, PubIp: map[uint32]string{},
		Cid: FirstCid}
}

func Size(Room *Session) int {
	Want := int(Room.Max)
	if Want == 0 {
		Want = MaxPlayers
	}
	return Utils.Clamp(Want, 1, MaxPlayers)
}

func (Value *Matchmaker) Full(Room *Session) bool {
	return len(Value.Members[Room.Id]) >= Size(Room)
}

func (Value *Matchmaker) Old(Room *Session, At time.Time) bool {
	End, Known := Value.Ends[Room.Id]
	return Known && !At.Before(End)
}

func (Value *Matchmaker) Sweep(At time.Time) {
	for Gid, Died := range Value.Gone {
		if At.Sub(Died) >= RoomTtl {
			Value.Forget(Gid)
		}
	}
}

func (Value *Matchmaker) Forget(Gid uint32) {
	if Timer := Value.Timers[Gid]; Timer != nil {
		Timer.Stop()
	}
	delete(Value.Timers, Gid)
	delete(Value.Ends, Gid)
	delete(Value.Gone, Gid)
	delete(Value.Rooms, Gid)
	delete(Value.Members, Gid)
	if I := slices.Index(Value.Order, Gid); I >= 0 {
		Value.Order = slices.Delete(Value.Order, I, I+1)
	}
}

func (Value *Matchmaker) FindOpen(Want *Session) *Session {
	At := time.Now()
	Value.Sweep(At)
	for _, Gid := range slices.Clone(Value.Order) {
		Room := Value.Rooms[Gid]
		if !Room.Open || Room.Game != Want.Game {
			continue
		}
		if Value.Full(Room) {
			Value.Shut(Room, "full")
			continue
		}
		if Value.Old(Room, At) {
			Value.Shut(Room, "fill over")
			continue
		}
		return Room
	}
	return nil
}

func RandomGid() uint32 {
	var Raw [4]byte
	if _, Err := rand.Read(Raw[:]); Err != nil {
		panic(Err)
	}
	return binary.LittleEndian.Uint32(Raw[:])
}

func (Value *Matchmaker) MakeId() uint32 {
	for {
		Gid := FirstGid + RandomGid()%(MaxGid-FirstGid)
		if Value.Rooms[Gid] == nil {
			return Gid
		}
	}
}

func (Value *Matchmaker) Create(Room *Session, Pid uint32, Fill time.Duration) (*Session, error) {
	Value.Sweep(time.Now())
	if len(Value.Rooms) >= MaxRooms {
		return nil, Rmc.Refuse(Rmc.SessionFull)
	}
	Owned := 0
	for _, Other := range Value.Rooms {
		if Other.Owner == Pid {
			Owned++
		}
	}
	if Owned >= MaxOwn {
		return nil, Rmc.Refuse(Rmc.SessionFull)
	}
	Room.Id = Value.MakeId()
	Room.Owner, Room.Host = Pid, Pid
	Room.Started = Stamp()
	Room.Key = make([]byte, KeySize)
	Value.Rooms[Room.Id] = Room
	Value.Members[Room.Id] = nil
	Value.Order = append(Value.Order, Room.Id)
	if Fill > 0 {
		Value.Ends[Room.Id] = time.Now().Add(Fill)
	}
	return Room, nil
}
