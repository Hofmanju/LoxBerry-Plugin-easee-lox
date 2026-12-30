package easee

import "testing"

func TestParseTime(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-30T07:01:02Z":        "2026-12-30T07:01:02Z",
		"2026-12-30T07:01:02.123":     "2026-12-30T07:01:02Z",
		"2026-12-30T08:01:02.5+01:00": "2026-12-30T07:01:02Z",
		"0001-01-01T00:00:00":         "0001-01-01T00:00:00Z",
		"":                            "0001-01-01T00:00:00Z",
	} {
		if got := parseTime(in).UTC().Format("2006-01-02T15:04:05Z"); got != want {
			t.Errorf("%q = %s, want %s", in, got, want)
		}
	}
}
