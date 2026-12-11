package Version

import (
	"regexp"
	"strconv"
	"strings"
)

var Shape = regexp.MustCompile(`^[vV]?\d{1,4}\.\d{1,4}(\.\d{1,4})?$`)

func Normalize(Tag string) string {
	Tag = strings.TrimSpace(Tag)
	Tag = strings.TrimPrefix(Tag, "v")
	return strings.TrimPrefix(Tag, "V")
}

func Valid(Tag string) bool {
	return Shape.MatchString(strings.TrimSpace(Tag))
}

func Parts(Tag string) ([]int, bool) {
	Tag = Normalize(Tag)
	if !Valid(Tag) {
		return nil, false
	}
	Fields := strings.Split(Tag, ".")
	Out := make([]int, len(Fields))
	for I, Field := range Fields {
		N, Err := strconv.Atoi(Field)
		if Err != nil {
			return nil, false
		}
		Out[I] = N
	}
	return Out, true
}

func Compare(A string, B string) (int, bool) {
	Pa, OkA := Parts(A)
	Pb, OkB := Parts(B)
	if !OkA || !OkB {
		return 0, false
	}
	for I := 0; I < len(Pa) && I < len(Pb); I++ {
		if Pa[I] != Pb[I] {
			if Pa[I] < Pb[I] {
				return -1, true
			}
			return 1, true
		}
	}
	if len(Pa) < len(Pb) {
		return -1, true
	}
	if len(Pa) > len(Pb) {
		return 1, true
	}
	return 0, true
}

func Check(Tag string, Min string, Latest string) (bool, string) {
	Got := Normalize(Tag)
	if !Valid(Got) {
		return false, "bad tag, update the game"
	}
	Want := Latest
	if Want == "" {
		Want = Min
	}
	if Min != "" {
		Cmp, Ok := Compare(Got, Min)
		if Ok && Cmp < 0 {
			return false, "outdated " + Got + ", latest is " + Want
		}
	}
	return true, Want
}
