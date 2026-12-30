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

// Messzeit fehlt oder hat ein anderes Format: der Wert kommt trotzdem an.
func TestObservationMeasured(t *testing.T) {
	var got Observation
	h := &Hub{onObservation: func(o Observation) { got = o }}
	for in, want := range map[string]int{
		`{"mid":"EH1","id":124,"dataType":3,"value":"11.5","timestamp":"2026-12-30T14:00:00Z"}`: 2026,
		`{"mid":"EH1","id":124,"dataType":3,"value":"11.5","timestamp":1798639200}`:             1,
		`{"mid":"EH1","id":124,"dataType":3,"value":"11.5"}`:                                    1,
	} {
		got = Observation{}
		h.handleUpdate([]byte(in))
		if got.ID != 124 || got.Value != "11.5" || got.Measured.Year() != want || got.Timestamp.IsZero() {
			t.Errorf("%s = %+v", in, got)
		}
	}
}
