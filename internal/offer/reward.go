package offer

import "github.com/chinmay28/cashbacks/internal/money"

// RewardKind says how an offer pays.
type RewardKind string

const (
	PercentBack     RewardKind = "percent_back"      // Rate of the purchase comes back as a statement credit
	FixedBack       RewardKind = "fixed_back"        // Amount comes back once MinSpend is met
	PointsPerDollar RewardKind = "points_per_dollar" // Points extra points are earned on every dollar spent
	FixedPoints     RewardKind = "fixed_points"      // Points are earned once MinSpend is met
)

// Reward is an offer's terms in numbers. Which fields apply depends on Kind.
type Reward struct {
	Kind RewardKind `json:"kind"`
	// Rate applies to PercentBack.
	Rate money.BasisPoints `json:"rate_bp,omitempty"`
	// Amount applies to FixedBack.
	Amount money.Cents `json:"amount_cents,omitempty"`
	// Points is a lump sum for FixedPoints and a number per dollar for
	// PointsPerDollar.
	Points int64 `json:"points,omitempty"`
	// Program names the points currency for the two points kinds.
	Program string `json:"program,omitempty"`
	// MinSpend is the purchase needed to earn the reward. Zero means none.
	MinSpend money.Cents `json:"min_spend_cents,omitempty"`
	// MaxReward caps PercentBack. Zero means the offer states no cap.
	MaxReward money.Cents `json:"max_reward_cents,omitempty"`
	// MaxPoints caps PointsPerDollar. Zero means the offer states no cap.
	MaxPoints int64 `json:"max_points,omitempty"`
}

// PointValuer turns points into dollars. Phase 3 supplies one from the owner's
// points value table. Until then callers pass nil.
type PointValuer interface {
	// Value returns what n points of a program are worth. It returns false
	// for a program that has no value set.
	Value(program string, n int64) (money.Cents, bool)
}

// AtRisk returns the dollars lost if the offer lapses unused, and whether that
// figure is known.
//
// Where the terms state the most the offer can pay, that is the figure.
// Otherwise it is the least the offer pays when it is used at all:
//
//	FixedBack        Amount
//	PercentBack      MaxReward if stated, else Rate of MinSpend if stated
//	FixedPoints      the value of Points
//	PointsPerDollar  the value of MaxPoints if stated, else of Points on
//	                 each whole dollar of MinSpend if stated
//
// Points are valued by v. The figure is unknown when the terms give no basis
// for it, when v is nil, or when v has no value for the program.
func (r Reward) AtRisk(v PointValuer) (money.Cents, bool) {
	switch r.Kind {
	case FixedBack:
		return r.Amount, r.Amount > 0
	case PercentBack:
		if r.MaxReward > 0 {
			return r.MaxReward, true
		}
		if r.MinSpend > 0 && r.Rate > 0 {
			return r.Rate.Of(r.MinSpend), true
		}
		return 0, false
	case FixedPoints:
		return valueOf(v, r.Program, r.Points)
	case PointsPerDollar:
		if r.MaxPoints > 0 {
			return valueOf(v, r.Program, r.MaxPoints)
		}
		if r.MinSpend > 0 {
			return valueOf(v, r.Program, r.Points*(int64(r.MinSpend)/100))
		}
		return 0, false
	default:
		return 0, false
	}
}

func valueOf(v PointValuer, program string, n int64) (money.Cents, bool) {
	if v == nil || n <= 0 {
		return 0, false
	}
	return v.Value(program, n)
}
