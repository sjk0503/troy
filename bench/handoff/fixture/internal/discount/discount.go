// Package discount holds the shop's coupons and works out what a coupon takes off an order.
package discount

import (
	"encoding/json"
	"fmt"
	"os"

	"example.com/shop/internal/money"
)

// Kind says how a coupon works out its discount.
type Kind string

const (
	// Percent takes a whole percent of the subtotal.
	Percent Kind = "percent"
	// Fixed takes a fixed amount.
	Fixed Kind = "fixed"
)

// Coupon is one discount code.
type Coupon struct {
	Code    string
	Kind    Kind
	Percent int         // for Percent coupons, 1 to 100
	Amount  money.Cents // for Fixed coupons
}

// Apply returns what the coupon takes off a subtotal. A percent coupon takes its percent of
// the subtotal rounded down to a whole cent, so the shop never gives away a fraction of a
// cent; a fixed coupon takes its amount but never more than the subtotal.
func (c Coupon) Apply(subtotal money.Cents) money.Cents {
	if subtotal <= 0 {
		return 0
	}
	switch c.Kind {
	case Percent:
		return subtotal * money.Cents(c.Percent) / 100
	case Fixed:
		return money.Min(c.Amount, subtotal)
	}
	return 0
}

// Set is the shop's coupons by code.
type Set struct {
	byCode map[string]Coupon
}

type entry struct {
	Code    string `json:"code"`
	Kind    Kind   `json:"kind"`
	Percent int    `json:"percent,omitempty"`
	Amount  string `json:"amount,omitempty"`
}

// NewSet makes a set of coupons, checking each one.
func NewSet(coupons ...Coupon) (*Set, error) {
	s := &Set{byCode: make(map[string]Coupon, len(coupons))}
	for _, c := range coupons {
		if c.Code == "" {
			return nil, fmt.Errorf("discount: coupon without a code")
		}
		switch c.Kind {
		case Percent:
			if c.Percent < 1 || c.Percent > 100 {
				return nil, fmt.Errorf("discount: %s: percent %d out of range", c.Code, c.Percent)
			}
		case Fixed:
			if c.Amount <= 0 {
				return nil, fmt.Errorf("discount: %s: amount must be positive", c.Code)
			}
		default:
			return nil, fmt.Errorf("discount: %s: unknown kind %q", c.Code, c.Kind)
		}
		if _, dup := s.byCode[c.Code]; dup {
			return nil, fmt.Errorf("discount: code %s appears twice", c.Code)
		}
		s.byCode[c.Code] = c
	}
	return s, nil
}

// Parse reads coupons from JSON: an array of {"code", "kind", "percent"} or
// {"code", "kind", "amount"} where the amount is a dollar string.
func Parse(data []byte) (*Set, error) {
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("discount: %w", err)
	}
	coupons := make([]Coupon, 0, len(entries))
	for _, e := range entries {
		c := Coupon{Code: e.Code, Kind: e.Kind, Percent: e.Percent}
		if e.Kind == Fixed {
			amount, err := money.ParseDollars(e.Amount)
			if err != nil {
				return nil, fmt.Errorf("discount: amount of %s: %w", e.Code, err)
			}
			c.Amount = amount
		}
		coupons = append(coupons, c)
	}
	return NewSet(coupons...)
}

// Load reads the coupon file at path.
func Load(path string) (*Set, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("discount: %w", err)
	}
	return Parse(data)
}

// Lookup finds a coupon by code.
func (s *Set) Lookup(code string) (Coupon, bool) {
	c, ok := s.byCode[code]
	return c, ok
}
