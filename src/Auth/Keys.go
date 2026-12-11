package Auth

import (
	"crypto/md5"
	"errors"
	"strconv"
	"strings"
)

const MaxPid = 0x7FFFFFFF

var BadIdentity = errors.New("bad pid or password")

func DeriveKey(Password string, Pid uint32) []byte {
	Sum := md5.Sum([]byte(Password))
	Total := 65000 + Pid%1024
	for I := uint32(1); I < Total; I++ {
		Sum = md5.Sum(Sum[:])
	}
	Out := make([]byte, len(Sum))
	copy(Out, Sum[:])
	return Out
}

func ParsePid(Text string) (uint32, error) {
	Clean := strings.ToLower(strings.TrimSpace(Text))
	var Number uint64
	var Err error
	if Digits, Has := strings.CutPrefix(Clean, "0x"); Has {
		Number, Err = strconv.ParseUint(Digits, 16, 64)
	} else {
		Number, Err = strconv.ParseUint(strings.TrimPrefix(Clean, "+"), 10, 64)
		if IsSyntax(Err) {
			Number, Err = strconv.ParseUint(Clean, 16, 64)
		}
	}
	if IsSyntax(Err) {
		return 0, BadIdentity
	}
	if Err != nil || Number == 0 || Number > MaxPid {
		return 0, BadIdentity
	}
	return uint32(Number), nil
}

func IsSyntax(Err error) bool {
	return errors.Is(Err, strconv.ErrSyntax)
}

func CheckPassword(Password string) error {
	if len(Password) != 16 {
		return BadIdentity
	}
	for I := 0; I < len(Password); I++ {
		C := Password[I]
		Ok := C >= '0' && C <= '9' || C >= 'a' && C <= 'z' || C >= 'A' && C <= 'Z'
		if !Ok {
			return BadIdentity
		}
	}
	return nil
}
