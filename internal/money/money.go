// Package money holds dollar amounts as whole cents and rates as basis points.
// No float carries money anywhere in this module.
package money

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Cents is an amount of US dollars in cents.
type Cents int64

// Dollars returns n whole dollars as Cents.
func Dollars(n int64) Cents { return Cents(n * 100) }

// String formats c as dollars and cents, for example "$12.34" or "-$0.05".
func (c Cents) String() string {
	sign := ""
	n := int64(c)
	if n < 0 {
		sign = "-"
		n = -n
	}
	return fmt.Sprintf("%s$%d.%02d", sign, n/100, n%100)
}

// BasisPoints is a rate in hundredths of a percent: 100 is 1% and 10000 is
// 100%.
type BasisPoints int64

// Of returns the rate applied to c, rounded to the nearest cent. A half cent
// rounds away from zero.
func (b BasisPoints) Of(c Cents) Cents {
	n := int64(b) * int64(c)
	if n < 0 {
		return Cents((n - 5000) / 10000)
	}
	return Cents((n + 5000) / 10000)
}

// Parse reads an amount of dollars as a person types it: "15", "15.5",
// "$1,234.56" or "-0.05". It refuses more than two decimal places, so that
// nothing is rounded silently.
func Parse(s string) (Cents, error) {
	orig := s
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimSpace(s), "$")
	s = strings.ReplaceAll(s, ",", "")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return 0, fmt.Errorf("money: %q is not an amount", orig)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("money: %q has more than two decimal places", orig)
	}
	frac += strings.Repeat("0", 2-len(frac))
	if whole == "" {
		whole = "0"
	}
	d, err1 := strconv.ParseInt(whole, 10, 64)
	c, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil || d < 0 || c < 0 || d > math.MaxInt64/100-1 {
		return 0, fmt.Errorf("money: %q is not an amount", orig)
	}
	n := d*100 + c
	if neg {
		n = -n
	}
	return Cents(n), nil
}
