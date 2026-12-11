package Version

import (
	"regexp"
	"strconv"
	"strings"
)

// Tag shape
var Shape = regexp.MustCompile(`(?i)^[vV]?(\d{1,4}(?:\.\d{1,4})+)(?:-?(alpha|beta|a|b)(\d*))?$`)

const (
	StageAlpha = iota
	StageBeta
	StageRelease
)

type Parsed struct {
	Core     []int
	Stage    int
	StageNum int
	Suffix   bool
}

func Normalize(Tag string) string {
	Tag = strings.TrimSpace(Tag)
	Tag = strings.TrimPrefix(Tag, "v")
	return strings.TrimPrefix(Tag, "V")
}

func Parse(Tag string) (Parsed, bool) {
	Match := Shape.FindStringSubmatch(Normalize(Tag))
	if Match == nil {
		return Parsed{}, false
	}
	Fields := strings.Split(Match[1], ".")
	Core := make([]int, len(Fields))
	for I, Field := range Fields {
		Number, Err := strconv.Atoi(Field)
		if Err != nil {
			return Parsed{}, false
		}
		Core[I] = Number
	}
	Out := Parsed{Core: Core, Stage: StageRelease}
	if Match[2] != "" {
		Out.Suffix = true
		StageName := strings.ToLower(Match[2])
		if StageName == "a" || StageName == "alpha" {
			Out.Stage = StageAlpha
		} else {
			Out.Stage = StageBeta
		}
		if Match[3] != "" {
			Number, Err := strconv.Atoi(Match[3])
			if Err != nil {
				return Parsed{}, false
			}
			Out.StageNum = Number
		}
	}
	return Out, true
}

func Valid(Tag string) bool {
	_, Ok := Parse(Tag)
	return Ok
}

func CompareParsed(A Parsed, B Parsed) int {
	Len := len(A.Core)
	if len(B.Core) > Len {
		Len = len(B.Core)
	}
	for I := 0; Len > I; I++ {
		Left, Right := 0, 0
		if len(A.Core) > I {
			Left = A.Core[I]
		}
		if len(B.Core) > I {
			Right = B.Core[I]
		}
		if Left != Right {
			if Right > Left {
				return -1
			}
			return 1
		}
	}
	if A.Stage != B.Stage {
		if B.Stage > A.Stage {
			return -1
		}
		return 1
	}
	if A.StageNum != B.StageNum {
		if B.StageNum > A.StageNum {
			return -1
		}
		return 1
	}
	return 0
}

func Compare(A string, B string) (int, bool) {
	Pa, OkA := Parse(A)
	Pb, OkB := Parse(B)
	if !OkA || !OkB {
		return 0, false
	}
	return CompareParsed(Pa, Pb), true
}

// Check decides whether a client tag may sign in. AcceptAll skips the check entirely
// (local dev builds). AcceptDev additionally accepts alpha/beta suffixed tags; suffixed
// tags are still subject to Min. Latest is display text only ("latest is ...").
func Check(Tag string, Min string, Latest string, AcceptDev bool, AcceptAll bool) (bool, string) {
	Want := Normalize(Latest)
	if Want == "" {
		Want = Normalize(Min)
	}
	if AcceptAll {
		return true, Want
	}
	Got, Ok := Parse(Tag)
	if !Ok {
		return false, "bad tag, update the game"
	}
	if Got.Suffix && !AcceptDev {
		return false, "bad tag, update the game"
	}
	if MinParsed, MinOk := Parse(Min); MinOk {
		if 0 > CompareParsed(Got, MinParsed) {
			return false, "outdated " + Normalize(Tag) + ", latest is " + Want
		}
	}
	return true, Want
}
