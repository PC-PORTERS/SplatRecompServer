package Prudp

import (
	"bytes"
	"crypto/hmac"
	"encoding/binary"
	"errors"
	"time"

	"splatrecompserver/src/Utils"
)

func (Value *Client) Tick(Now time.Time) {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Dead {
		return
	}
	if Value.Leaving && Now.After(Value.GiveUp) {
		Value.Drop()
		return
	}
	Idle := Value.Server.Options.Idle
	if Idle > 0 && Now.Sub(Value.Seen) > Idle {
		Utils.Warnf("idle %s dropped", Value.Key.Addr)
		Value.Drop()
		return
	}
	if !Value.Leaving && Now.After(Value.PingAt) {
		Value.PingAt = Now.Add(PingGap)
		Value.Push(&Packet{Type: TypePing, Flags: FlagReliable | FlagNeedAck})
	}
	for _, Item := range Value.Waiting {
		if Now.Before(Item.Next) {
			continue
		}
		if Item.Resent >= ResendMax {
			Utils.Warnf("conn %s lost", Value.Key.Addr)
			Value.Drop()
			return
		}
		Item.Resent++
		Item.Next = Now.Add(ResendGap)
		Value.Server.Raw(Item.Data, Value.Key.Addr)
	}
}

func (Value *Client) Handle(Pack *Packet) error {
	Value.Lock.Lock()
	defer Value.Lock.Unlock()
	if Value.Dead {
		return nil
	}
	Want := Value.Server.ConnSig(Value.Key.Addr)
	if !hmac.Equal(Pack.Sig, Value.Server.Signer.Sign(Pack, Value.SessKey, Want)) {
		return errors.New("bad sig")
	}
	Value.Seen = time.Now()
	Value.PingAt = Value.Seen.Add(PingGap)
	if Pack.Flags&FlagMultiAck != 0 {
		return Value.Multi(Pack)
	}
	if Pack.Sub != 0 {
		return errors.New("bad sub")
	}
	if Pack.Session != Value.Remote {
		return errors.New("bad session")
	}
	if Pack.Flags&FlagAck != 0 {
		delete(Value.Waiting, WaitKey{Pack.Type, Pack.Seq})
		if Pack.Type == TypeDisconnect {
			Utils.Warnf("peer %s disconnect (ack)", Value.Key.Addr)
			Value.Drop()
		}
		return nil
	}
	if Pack.Flags&FlagReliable != 0 && int16(Pack.Seq-Value.Want) >= WinSize {
		return errors.New("ahead of window")
	}
	if Pack.Flags&FlagNeedAck != 0 {
		Ack := &Packet{Type: Pack.Type, Flags: FlagAck, Seq: Pack.Seq, Frag: Pack.Frag, Sub: Pack.Sub}
		Value.Plain(Ack)
		if Pack.Type == TypeDisconnect {
			Value.Plain(Ack)
			Value.Plain(Ack)
		}
	}
	if Pack.Flags&FlagReliable != 0 {
		Value.Ordered(Pack)
	} else if Pack.Type == TypeDisconnect {
		Value.Drop()
	}
	return nil
}

func (Value *Client) Ordered(Pack *Packet) {
	if int16(Pack.Seq-Value.Want) < 0 || Value.Window[Pack.Seq] != nil {
		return
	}
	Copy := *Pack
	Copy.Payload = bytes.Clone(Pack.Payload)
	Value.Window[Pack.Seq] = &Copy
	for {
		Next := Value.Window[Value.Want]
		if Next == nil {
			return
		}
		delete(Value.Window, Value.Want)
		Value.Want++
		switch Next.Type {
		case TypeData:
			if !Value.Deliver(Next) {
				return
			}
		case TypeDisconnect:
			Utils.Warnf("peer %s disconnect (data)", Value.Key.Addr)
			Value.Drop()
			return
		}
	}
}

func (Value *Client) Deliver(Pack *Packet) bool {
	Clear := make([]byte, len(Pack.Payload))
	Value.Dec.XORKeyStream(Clear, Pack.Payload)
	Value.Frags = append(Value.Frags, Clear...)
	if len(Value.Frags) > MaxMessage {
		Utils.Warnf("conn %s message too large", Value.Key.Addr)
		Value.Frags = nil
		Value.Drop()
		return false
	}
	if Pack.Frag != 0 {
		return true
	}
	Msg := Value.Frags
	Value.Frags = nil
	select {
	case Value.Queue <- Msg:
		return true
	default:
		Utils.Warnf("conn %s overloaded", Value.Key.Addr)
		Value.Drop()
		return false
	}
}

func (Value *Client) Multi(Pack *Packet) error {
	Body := Pack.Payload
	if Pack.Type != TypeData || len(Body)%2 != 0 || Pack.Sub > 1 {
		return errors.New("bad multiack")
	}
	var Base uint16
	var Extra []byte
	if Pack.Sub == 1 {
		if len(Body) < 4 || len(Body) != 4+int(Body[1])*2 {
			return errors.New("bad multiack")
		}
		if Body[0] != 0 {
			return nil
		}
		Base, Extra = binary.LittleEndian.Uint16(Body[2:]), Body[4:]
	} else {
		if len(Body) < 4 {
			return errors.New("bad multiack")
		}
		Base, Extra = Pack.Seq, Body
	}
	for Key := range Value.Waiting {
		if Key.Kind == TypeData && int16(Key.Id-Base) <= 0 {
			delete(Value.Waiting, Key)
		}
	}
	for ; len(Extra) >= 2; Extra = Extra[2:] {
		delete(Value.Waiting, WaitKey{TypeData, binary.LittleEndian.Uint16(Extra)})
	}
	return nil
}
