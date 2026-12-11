package Limit

import (
	"container/list"
	"sync"
	"time"
)

const (
	SweepAbove = 4096
	MaxKeys    = 8192
)

type Clock func() float64

type Item struct {
	Key    string
	Events []float64
}

type Limiter struct {
	Limit     int
	Window    float64
	Clock     Clock
	Lock      sync.Mutex
	Entries   map[string]*list.Element
	Order     *list.List
	NextSweep float64
}

func Monotonic() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}

func New(Limit int, Window float64, Timer Clock) *Limiter {
	if Timer == nil {
		Timer = Monotonic
	}
	return &Limiter{
		Limit:   Limit,
		Window:  Window,
		Clock:   Timer,
		Entries: map[string]*list.Element{},
		Order:   list.New(),
	}
}

func (Value *Limiter) Allow(Key string) bool {
	Now := Value.Clock()
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	Element, Known := Value.Entries[Key]
	if !Known {
		Element = Value.Order.PushBack(&Item{Key: Key})
		Value.Entries[Key] = Element
	}
	Current := Element.Value.(*Item)
	Kept := Current.Events[:0]
	for _, At := range Current.Events {
		if Now-At < Value.Window {
			Kept = append(Kept, At)
		}
	}
	Current.Events = Kept
	if len(Kept) >= Value.Limit {
		return false
	}
	Current.Events = append(Current.Events, Now)
	Value.Bound(Now)
	return true
}

func (Value *Limiter) Bound(Now float64) {
	if len(Value.Entries) > SweepAbove && Now >= Value.NextSweep {
		Value.NextSweep = Now + 1
		for Element := Value.Order.Front(); Element != nil; {
			Next := Element.Next()
			Current := Element.Value.(*Item)
			if len(Current.Events) == 0 || Now-Current.Events[len(Current.Events)-1] >= Value.Window {
				Value.Remove(Element)
			}
			Element = Next
		}
	}
	for len(Value.Entries) > MaxKeys {
		Value.Remove(Value.Order.Front())
	}
}

func (Value *Limiter) Remove(Element *list.Element) {
	delete(Value.Entries, Element.Value.(*Item).Key)
	Value.Order.Remove(Element)
}
