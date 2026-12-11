package Kerberos

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"errors"
	"time"

	"splatrecompserver/src/NexStream"
)

const (
	CheckSize = 16
	KeySize   = 32
)

var BadCheck = errors.New("kerberos checksum mismatch")

func Scram(Key []byte, Data []byte) ([]byte, error) {
	Cipher, Err := rc4.NewCipher(Key)
	if Err != nil {
		return nil, Err
	}
	Out := make([]byte, len(Data))
	Cipher.XORKeyStream(Out, Data)
	return Out, nil
}

func Mac(Key []byte, Data []byte) []byte {
	Sum := hmac.New(md5.New, Key)
	Sum.Write(Data)
	return Sum.Sum(nil)
}

func Encrypt(Key []byte, Data []byte) ([]byte, error) {
	Body, Err := Scram(Key, Data)
	if Err != nil {
		return nil, Err
	}
	return append(Body, Mac(Key, Body)...), nil
}

func Decrypt(Key []byte, Data []byte) ([]byte, error) {
	if len(Data) < CheckSize {
		return nil, BadCheck
	}
	Body := Data[:len(Data)-CheckSize]
	Want := Data[len(Data)-CheckSize:]
	if !hmac.Equal(Want, Mac(Key, Body)) {
		return nil, BadCheck
	}
	return Scram(Key, Body)
}

func RandomBytes(Size int) []byte {
	Out := make([]byte, Size)
	if _, Err := rand.Read(Out); Err != nil {
		panic(Err)
	}
	return Out
}

func MixKey(Key []byte, Salt []byte) []byte {
	Sum := md5.Sum(append(append([]byte(nil), Key...), Salt...))
	return Sum[:]
}

type ServerTicket struct {
	Moment  time.Time
	Source  uint32
	Session []byte
}

func (Value ServerTicket) Encrypt(Key []byte) ([]byte, error) {
	Plain := NexStream.NewWriter(false)
	Plain.U64(NexStream.DateTime(Value.Moment))
	Plain.Pid(Value.Source)
	Plain.Write(Value.Session)
	Salt := RandomBytes(16)
	Body, Err := Encrypt(MixKey(Key, Salt), Plain.Bytes())
	if Err != nil {
		return nil, Err
	}
	Out := NexStream.NewWriter(false)
	Out.Buffer(Salt)
	Out.Buffer(Body)
	return Out.Bytes(), nil
}

func DecryptServerTicket(Data []byte, Key []byte) (*ServerTicket, error) {
	In := NexStream.NewReader(Data, false)
	Salt := In.Buffer()
	Body := In.Buffer()
	if Err := In.Err; Err != nil {
		return nil, Err
	}
	Plain, Err := Decrypt(MixKey(Key, Salt), Body)
	if Err != nil {
		return nil, Err
	}
	Inner := NexStream.NewReader(Plain, false)
	Out := &ServerTicket{Moment: NexStream.Time(Inner.U64()), Source: Inner.Pid()}
	Out.Session = append([]byte(nil), Inner.Take(KeySize)...)
	if Err := Inner.Err; Err != nil {
		return nil, Err
	}
	return Out, nil
}

type ClientTicket struct {
	Session  []byte
	Target   uint32
	Internal []byte
}

func (Value ClientTicket) Encrypt(Key []byte) ([]byte, error) {
	Plain := NexStream.NewWriter(false)
	Plain.Write(Value.Session)
	Plain.Pid(Value.Target)
	Plain.Buffer(Value.Internal)
	return Encrypt(Key, Plain.Bytes())
}
