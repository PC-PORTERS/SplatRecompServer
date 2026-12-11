package Match

import (
	"testing"
	"time"
)

func TestSizeUsesMaxNotCurrentMembers(t *testing.T) {
	if Got := Size(&Session{Max: 8, Members: 1}); Got != 8 {
		t.Fatalf("Size with Max=8 Members=1: got %d, want 8", Got)
	}
	if Got := Size(&Session{Max: 0, Members: 1}); Got != MaxPlayers {
		t.Fatalf("Size with Max=0 Members=1: got %d, want %d", Got, MaxPlayers)
	}
}

func TestFindOpenReusesNonFullRoom(t *testing.T) {
	Matcher := New(Options{Fill: 20})
	First := &Session{Game: 0x10162b00, Open: true, Max: 8, Members: 1}
	Created, Err := Matcher.Create(First, 0x1001, 20*time.Second)
	if Err != nil {
		t.Fatalf("Create: %v", Err)
	}
	Matcher.Join(Created, 0x1001, 1)
	if Matcher.Full(Created) {
		t.Fatalf("room with 1/8 players should not be full")
	}

	Found := Matcher.FindOpen(&Session{Game: 0x10162b00, Open: true, Max: 8, Members: 1})
	if Found == nil || Found.Id != Created.Id {
		t.Fatalf("expected FindOpen to return existing room %08x, got %+v", Created.Id, Found)
	}
	Matcher.Join(Found, 0x1002, 1)
	if len(Matcher.RoomMembers(Found.Id)) != 2 {
		t.Fatalf("expected 2 members in room, got %d", len(Matcher.RoomMembers(Found.Id)))
	}
}

func TestFillWindowCoversSecondPlayerStagger(t *testing.T) {
	Matcher := New(Options{})
	Created, Err := Matcher.Create(&Session{Game: 0x10162b00, Open: true, Max: 8}, 0x1001, Matcher.Fill)
	if Err != nil {
		t.Fatalf("Create: %v", Err)
	}
	Matcher.Join(Created, 0x1001, 1)
	// Observed stagger between the two players' AutoMatchmake: 24-27s.
	if Matcher.Old(Created, time.Now().Add(30*time.Second)) {
		t.Fatalf("room expired after 30s: second player arrives too late and gets a new room")
	}
	if !Matcher.Old(Created, time.Now().Add(Matcher.Fill+time.Second)) {
		t.Fatalf("room should expire once the fill window ends")
	}
}
