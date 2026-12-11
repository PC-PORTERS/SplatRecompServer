package Station

import (
	"errors"
	"strconv"
	"strings"
)

var Invalid = errors.New("bad station url")

type Param struct {
	Key   string
	Value string
}

type Url struct {
	Scheme string
	Params []Param
}

func New(Scheme string) *Url {
	return &Url{Scheme: Scheme}
}

func Parse(Text string) (*Url, error) {
	if Text == "" {
		return New("prudp"), nil
	}
	Scheme, Fields, Found := strings.Cut(Text, ":/")
	if !Found || strings.Contains(Fields, ":/") {
		return nil, Invalid
	}
	Out := New(Scheme)
	if Fields == "" {
		return Out, nil
	}
	for _, Field := range strings.Split(Fields, ";") {
		Key, Value, Has := strings.Cut(Field, "=")
		if !Has || strings.Contains(Value, "=") {
			return nil, Invalid
		}
		Out.Set(Key, Value)
	}
	return Out, nil
}

func (Value *Url) String() string {
	Parts := make([]string, len(Value.Params))
	for I, Item := range Value.Params {
		Parts[I] = Item.Key + "=" + Item.Value
	}
	return Value.Scheme + ":/" + strings.Join(Parts, ";")
}

func (Value *Url) Copy() *Url {
	return &Url{Scheme: Value.Scheme, Params: append([]Param(nil), Value.Params...)}
}

func (Value *Url) Get(Key string) string {
	for _, Item := range Value.Params {
		if Item.Key == Key {
			return Item.Value
		}
	}
	return ""
}

func (Value *Url) Int(Key string) int {
	Number, Err := strconv.Atoi(Value.Get(Key))
	if Err != nil {
		return 0
	}
	return Number
}

func (Value *Url) Set(Key string, Text string) {
	for I := range Value.Params {
		if Value.Params[I].Key == Key {
			Value.Params[I].Value = Text
			return
		}
	}
	Value.Params = append(Value.Params, Param{Key, Text})
}

func (Value *Url) SetInt(Key string, Number int) {
	Value.Set(Key, strconv.Itoa(Number))
}
