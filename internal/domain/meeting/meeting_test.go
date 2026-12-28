package meeting

import "testing"

func TestUtteranceLabel(t *testing.T) {
	tests := []struct {
		name string
		u    Utterance
		want string
	}{
		{"diarized label only", Utterance{Speaker: "A", Text: "hello"}, "Speaker A"},
		{"recognised identity wins", Utterance{Speaker: "A", Identity: "Fernando", Text: "hello"}, "Fernando"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.u.Label(); got != tt.want {
				t.Errorf("Label() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUtteranceCarriesMillisecondTimestamps(t *testing.T) {
	u := Utterance{Speaker: "A", Start: 1200, End: 8400}
	if u.Start != 1200 {
		t.Errorf("Start = %d, want 1200", u.Start)
	}
	if u.End != 8400 {
		t.Errorf("End = %d, want 8400", u.End)
	}
}
