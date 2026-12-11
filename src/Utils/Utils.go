package Utils

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func SplitTag(Tag string) []string {
	Tag = strings.TrimSpace(Tag)
	Tag = strings.TrimPrefix(Tag, "v")
	Tag = strings.TrimPrefix(Tag, "V")
	if Tag == "" {
		return nil
	}
	return strings.Split(Tag, ".")
}

func RandomHex(Size int) string {
	Raw := make([]byte, Size)
	_, _ = rand.Read(Raw)
	return hex.EncodeToString(Raw)
}

func HashText(Text string) string {
	Sum := sha256.Sum256([]byte(Text))
	return hex.EncodeToString(Sum[:])
}

func Clamp(Value int, Low int, High int) int {
	if Value < Low {
		return Low
	}
	if Value > High {
		return High
	}
	return Value
}

func Min(A int, B int) int {
	if A < B {
		return A
	}
	return B
}

func Max(A int, B int) int {
	if A > B {
		return A
	}
	return B
}
