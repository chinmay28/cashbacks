package offer

import (
	"testing"

	"github.com/chinmay28/cashbacks/internal/money"
)

// perThousand is a PointValuer for tests: the value of 1000 points of each
// program, in cents.
type perThousand map[string]int64

func (p perThousand) Value(program string, n int64) (money.Cents, bool) {
	cents, ok := p[program]
	if !ok {
		return 0, false
	}
	return money.Cents(n * cents / 1000), true
}

func TestRewardAtRisk(t *testing.T) {
	values := perThousand{"MR": 1500, "UR": 1000} // 1.5 cents and 1 cent a point

	tests := []struct {
		name      string
		reward    Reward
		valuer    PointValuer
		want      money.Cents
		wantKnown bool
	}{
		{
			name:      "fixed back is its amount",
			reward:    Reward{Kind: FixedBack, Amount: 1500, MinSpend: 7500},
			want:      1500,
			wantKnown: true,
		},
		{
			name:   "fixed back with no amount is unknown",
			reward: Reward{Kind: FixedBack},
		},
		{
			name:      "percent back is its cap",
			reward:    Reward{Kind: PercentBack, Rate: 1000, MaxReward: 2500},
			want:      2500,
			wantKnown: true,
		},
		{
			name:      "percent back prefers the cap to the minimum spend",
			reward:    Reward{Kind: PercentBack, Rate: 1000, MinSpend: 5000, MaxReward: 2000},
			want:      2000,
			wantKnown: true,
		},
		{
			name:      "percent back with no cap is the rate on the minimum spend",
			reward:    Reward{Kind: PercentBack, Rate: 500, MinSpend: 10000},
			want:      500,
			wantKnown: true,
		},
		{
			name:   "percent back with neither cap nor minimum spend is unknown",
			reward: Reward{Kind: PercentBack, Rate: 500},
		},
		{
			name:      "fixed points are valued by the program",
			reward:    Reward{Kind: FixedPoints, Points: 5000, Program: "MR"},
			valuer:    values,
			want:      7500,
			wantKnown: true,
		},
		{
			name:   "fixed points with no valuer are unknown",
			reward: Reward{Kind: FixedPoints, Points: 5000, Program: "MR"},
		},
		{
			name:   "fixed points in a program with no value are unknown",
			reward: Reward{Kind: FixedPoints, Points: 5000, Program: "XX"},
			valuer: values,
		},
		{
			name:      "points per dollar is its cap",
			reward:    Reward{Kind: PointsPerDollar, Points: 4, MaxPoints: 2000, Program: "UR"},
			valuer:    values,
			want:      2000,
			wantKnown: true,
		},
		{
			name:      "points per dollar with no cap counts whole dollars of the minimum spend",
			reward:    Reward{Kind: PointsPerDollar, Points: 5, MinSpend: 10050, Program: "UR"},
			valuer:    values,
			want:      500,
			wantKnown: true,
		},
		{
			name:   "points per dollar with neither cap nor minimum spend is unknown",
			reward: Reward{Kind: PointsPerDollar, Points: 5, Program: "UR"},
			valuer: values,
		},
		{
			name:   "an unknown kind is unknown",
			reward: Reward{Kind: "mystery", Amount: 1000},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, known := tt.reward.AtRisk(tt.valuer)
			if got != tt.want || known != tt.wantKnown {
				t.Errorf("AtRisk() = %v, %v; want %v, %v", got, known, tt.want, tt.wantKnown)
			}
		})
	}
}
