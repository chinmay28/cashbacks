// Package money holds dollar amounts as whole cents and rates as basis points.
// No float carries money anywhere in this module.
package money

import "fmt"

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
