package Version

import "testing"

func SignOf(Value int) int {
	if Value > 0 {
		return 1
	}
	if 0 > Value {
		return -1
	}
	return 0
}

func TestCompareWithSuffixes(t *testing.T) {
	Cases := []struct {
		A, B string
		Want int
	}{
		{"1.0.11", "2.0.0a", -1},
		{"2.0.0a", "2.0.0b", -1},
		{"2.0.0b", "2.0.0", -1},
		{"2.0.0b2", "2.0.0b", 1},
		{"2.0.0-beta", "2.0.0b", 0},
		{"v1.2", "1.2.0", 0},
		{"2.0.0", "2.0.0a9", 1},
		{"1.0", "2.0", -1},
		{"2.0.0-alpha1", "2.0.0a", 1},
	}
	for _, Case := range Cases {
		Got, Ok := Compare(Case.A, Case.B)
		if !Ok {
			t.Fatalf("Compare(%q, %q) not comparable", Case.A, Case.B)
		}
		if SignOf(Got) != Case.Want {
			t.Fatalf("Compare(%q, %q) sign = %d, want %d", Case.A, Case.B, SignOf(Got), Case.Want)
		}
	}
	if _, Ok := Compare("dev-build", "1.0.0"); Ok {
		t.Fatalf("malformed tag must not compare")
	}
}

func TestCheckAcceptDevAndAll(t *testing.T) {
	Cases := []struct {
		Tag    string
		Min    string
		Latest string
		Dev    bool
		All    bool
		Want   bool
		Detail string
	}{
		{"2.0.0b", "1.0.11", "2.0.0b", false, false, false, "bad tag, update the game"},
		{"2.0.0b", "1.0.11", "2.0.0b", true, false, true, "2.0.0b"},
		{"1.0.10", "1.0.11", "2.0.0b", true, false, false, "outdated 1.0.10, latest is 2.0.0b"},
		{"2.0.0a", "2.0.0b", "2.0.0b", true, false, false, "outdated 2.0.0a, latest is 2.0.0b"},
		{"0.0.0", "1.0.11", "2.0.0b", true, false, false, "outdated 0.0.0, latest is 2.0.0b"},
		{"0.0.0", "1.0.11", "2.0.0b", false, true, true, "2.0.0b"},
		{"dev-build", "1.0.11", "2.0.0b", false, true, true, "2.0.0b"},
		{"dev-build", "1.0.11", "2.0.0b", true, false, false, "bad tag, update the game"},
		{"1.0.11", "", "", false, false, true, ""},
	}
	for _, Case := range Cases {
		Ok, Detail := Check(Case.Tag, Case.Min, Case.Latest, Case.Dev, Case.All)
		if Ok != Case.Want || Detail != Case.Detail {
			t.Fatalf("Check(%q, min=%q, latest=%q, dev=%t, all=%t) = (%t, %q), want (%t, %q)",
				Case.Tag, Case.Min, Case.Latest, Case.Dev, Case.All, Ok, Detail, Case.Want, Case.Detail)
		}
	}
}
