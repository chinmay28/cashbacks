package date

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in      string
		want    Date
		wantErr bool
	}{
		{in: "2027-01-31", want: Date{2027, time.January, 31}},
		{in: "2028-02-29", want: Date{2028, time.February, 29}},
		{in: "2027-02-29", wantErr: true}, // 2027 is not a leap year
		{in: "2027-13-01", wantErr: true},
		{in: "01/31/2027", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tt := range tests {
		got, err := Parse(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("Parse(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			continue
		}
		if got != tt.want {
			t.Errorf("Parse(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestString(t *testing.T) {
	if got, want := New(2027, time.March, 5).String(), "2027-03-05"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if got := (Date{}).String(); got != "" {
		t.Errorf("zero Date String() = %q, want empty", got)
	}
}

func TestNewNormalises(t *testing.T) {
	if got, want := New(2027, time.January, 32), New(2027, time.February, 1); got != want {
		t.Errorf("New(2027, January, 32) = %v, want %v", got, want)
	}
}

func TestAddDays(t *testing.T) {
	tests := []struct {
		from Date
		n    int
		want Date
	}{
		{New(2027, time.January, 31), 1, New(2027, time.February, 1)},
		{New(2027, time.December, 31), 1, New(2028, time.January, 1)},
		{New(2028, time.February, 28), 1, New(2028, time.February, 29)},
		{New(2027, time.February, 28), 1, New(2027, time.March, 1)},
		{New(2027, time.March, 1), -1, New(2027, time.February, 28)},
		{New(2027, time.June, 15), 0, New(2027, time.June, 15)},
		{New(2027, time.June, 15), 365, New(2028, time.June, 14)}, // 2028 has a 29 February
	}
	for _, tt := range tests {
		if got := tt.from.AddDays(tt.n); got != tt.want {
			t.Errorf("%v.AddDays(%d) = %v, want %v", tt.from, tt.n, got, tt.want)
		}
	}
}

func TestDaysSince(t *testing.T) {
	tests := []struct {
		d, e Date
		want int
	}{
		{New(2027, time.January, 10), New(2027, time.January, 10), 0},
		{New(2027, time.January, 11), New(2027, time.January, 10), 1},
		{New(2027, time.January, 10), New(2027, time.January, 11), -1},
		{New(2027, time.March, 15), New(2027, time.March, 13), 2}, // spans the US clock change on 14 March 2027
		{New(2028, time.January, 1), New(2027, time.January, 1), 365},
		{New(2029, time.January, 1), New(2028, time.January, 1), 366},
	}
	for _, tt := range tests {
		if got := tt.d.DaysSince(tt.e); got != tt.want {
			t.Errorf("%v.DaysSince(%v) = %d, want %d", tt.d, tt.e, got, tt.want)
		}
	}
}

func TestBeforeAfter(t *testing.T) {
	early, late := New(2027, time.January, 31), New(2027, time.February, 1)
	if !early.Before(late) || early.After(late) {
		t.Errorf("%v should be before %v", early, late)
	}
	if !late.After(early) || late.Before(early) {
		t.Errorf("%v should be after %v", late, early)
	}
	if early.Before(early) || early.After(early) {
		t.Errorf("%v is neither before nor after itself", early)
	}
}

func TestOfUsesTheTimesOwnZone(t *testing.T) {
	pst := time.FixedZone("PST", -8*60*60)
	// 23:30 on 31 December in California is already 1 January in UTC.
	at := time.Date(2026, time.December, 31, 23, 30, 0, 0, pst)
	if got, want := Of(at), New(2026, time.December, 31); got != want {
		t.Errorf("Of(local) = %v, want %v", got, want)
	}
	if got, want := Of(at.UTC()), New(2027, time.January, 1); got != want {
		t.Errorf("Of(utc) = %v, want %v", got, want)
	}
}

func TestJSON(t *testing.T) {
	type wire struct {
		Expires Date `json:"expires"`
	}

	b, err := json.Marshal(wire{Expires: New(2027, time.January, 31)})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if got, want := string(b), `{"expires":"2027-01-31"}`; got != want {
		t.Errorf("Marshal = %s, want %s", got, want)
	}

	var got wire
	if err := json.Unmarshal([]byte(`{"expires":"2027-01-31"}`), &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if want := New(2027, time.January, 31); got.Expires != want {
		t.Errorf("Unmarshal = %v, want %v", got.Expires, want)
	}

	if err := json.Unmarshal([]byte(`{"expires":""}`), &got); err != nil {
		t.Fatalf("Unmarshal of empty date: %v", err)
	}
	if !got.Expires.IsZero() {
		t.Errorf("Unmarshal of empty date = %v, want zero", got.Expires)
	}

	if err := json.Unmarshal([]byte(`{"expires":"tomorrow"}`), &got); err == nil {
		t.Error("Unmarshal of a bad date: want an error")
	}
}

func TestAddMonths(t *testing.T) {
	cases := []struct {
		from Date
		n    int
		want Date
	}{
		{New(2027, time.January, 15), 1, New(2027, time.February, 15)},
		{New(2027, time.January, 31), 1, New(2027, time.February, 28)},
		{New(2028, time.January, 31), 1, New(2028, time.February, 29)},
		{New(2027, time.January, 31), 2, New(2027, time.March, 31)},
		{New(2027, time.November, 30), 3, New(2028, time.February, 29)},
		{New(2027, time.March, 31), -1, New(2027, time.February, 28)},
		{New(2027, time.January, 10), -13, New(2025, time.December, 10)},
		{New(2028, time.February, 29), 12, New(2029, time.February, 28)},
		{New(2027, time.May, 5), 0, New(2027, time.May, 5)},
	}
	for _, c := range cases {
		if got := c.from.AddMonths(c.n); got != c.want {
			t.Errorf("%v.AddMonths(%d) = %v, want %v", c.from, c.n, got, c.want)
		}
	}
	if DaysIn(2028, time.February) != 29 || DaysIn(2027, time.February) != 28 || DaysIn(2027, time.December) != 31 {
		t.Error("DaysIn is wrong")
	}
	a, b := New(2027, time.January, 1), New(2027, time.January, 2)
	if a.Compare(b) != -1 || b.Compare(a) != 1 || a.Compare(a) != 0 {
		t.Error("Compare is wrong")
	}
}
