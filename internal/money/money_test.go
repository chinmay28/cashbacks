package money

import "testing"

func TestCentsString(t *testing.T) {
	tests := []struct {
		in   Cents
		want string
	}{
		{0, "$0.00"},
		{5, "$0.05"},
		{1234, "$12.34"},
		{Dollars(10), "$10.00"},
		{100000, "$1000.00"},
		{-5, "-$0.05"},
		{-1234, "-$12.34"},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("Cents(%d).String() = %q, want %q", int64(tt.in), got, tt.want)
		}
	}
}

func TestBasisPointsOf(t *testing.T) {
	tests := []struct {
		name string
		rate BasisPoints
		of   Cents
		want Cents
	}{
		{"ten percent of fifty dollars", 1000, 5000, 500},
		{"49.975 cents rounds up", 250, 1999, 50},
		{"0.0049 cents rounds down", 1, 49, 0},
		{"a half cent rounds away from zero", 50, 100, 1},
		{"a negative half cent rounds away from zero", 50, -100, -1},
		{"a negative amount", 1000, -5000, -500},
		{"a zero rate", 0, 5000, 0},
		{"the full amount", 10000, 1234, 1234},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rate.Of(tt.of); got != tt.want {
				t.Errorf("BasisPoints(%d).Of(%d) = %d, want %d", tt.rate, tt.of, got, tt.want)
			}
		})
	}
}
