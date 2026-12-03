// Package tax works out the sales tax of an order from the tax rate of each product category.
package tax

import (
	"fmt"
	"math"
	"sort"

	"example.com/shop/internal/cart"
)

// Rates is the tax rate of each product category.
var Rates = map[string]float64{
	"general": 0.10,
	"food":    0.05,
	"book":    0.00,
}

// Rate returns the tax rate of a category.
func Rate(category string) (float64, error) {
	rate, ok := Rates[category]
	if !ok {
		return 0, fmt.Errorf("tax: unknown category %q", category)
	}
	return rate, nil
}

// Compute returns the tax of the given lines. The line totals of each category are added
// up, the sum is multiplied by the category's rate and rounded to the cent, and the
// categories' amounts are added together.
func Compute(lines []cart.Line) (float64, error) {
	sums := make(map[string]float64)
	for _, l := range lines {
		if _, err := Rate(l.Category); err != nil {
			return 0, err
		}
		sums[l.Category] += l.Total()
	}
	categories := make([]string, 0, len(sums))
	for category := range sums {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	var total float64
	for _, category := range categories {
		total += roundCents(sums[category] * Rates[category])
	}
	return total, nil
}

func roundCents(x float64) float64 {
	return math.Round(x*100) / 100
}
