// Package money holds amounts of money as a whole number of cents, so that adding and
// multiplying amounts never loses a cent to binary fractions.
package money

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Cents is an amount of money in cents. 1250 is 12.50.
type Cents int64

// ErrSyntax is returned by ParseDollars for text that is not a dollar amount.
var ErrSyntax = errors.New("not a dollar amount")

// ParseDollars reads an amount written in dollars, such as "12.30", "12.3", "12" or
// "-0.75". At most two decimals are allowed: "1.005" is an error rather than a rounded value.
func ParseDollars(text string) (Cents, error) {
	s := strings.TrimSpace(text)
	negative := false
	if strings.HasPrefix(s, "-") {
		negative = true
		s = s[1:]
	}
	whole, fraction, hasPoint := strings.Cut(s, ".")
	if whole == "" || !digitsOnly(whole) || !digitsOnly(fraction) || len(fraction) > 2 || (hasPoint && fraction == "") {
		return 0, fmt.Errorf("%w: %q", ErrSyntax, text)
	}
	for len(fraction) < 2 {
		fraction += "0"
	}
	dollars, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || dollars > (1<<62)/100 {
		return 0, fmt.Errorf("%w: %q is too large", ErrSyntax, text)
	}
	cents, _ := strconv.ParseInt(fraction, 10, 64)
	amount := Cents(dollars*100 + cents)
	if negative {
		amount = -amount
	}
	return amount, nil
}

// MustParse is ParseDollars for amounts written in code; it panics on a malformed amount.
func MustParse(text string) Cents {
	amount, err := ParseDollars(text)
	if err != nil {
		panic(err)
	}
	return amount
}

// String writes the amount in dollars with two decimals: "12.30", "0.05", "-1.12".
func (c Cents) String() string {
	sign := ""
	value := int64(c)
	if value < 0 {
		sign = "-"
		value = -value
	}
	return fmt.Sprintf("%s%d.%02d", sign, value/100, value%100)
}

// Times multiplies the amount by a quantity.
func (c Cents) Times(quantity int) Cents {
	return c * Cents(quantity)
}

// Min returns the smaller of two amounts.
func Min(a, b Cents) Cents {
	if a < b {
		return a
	}
	return b
}

// Sum adds amounts up.
func Sum(amounts ...Cents) Cents {
	var total Cents
	for _, amount := range amounts {
		total += amount
	}
	return total
}

func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
