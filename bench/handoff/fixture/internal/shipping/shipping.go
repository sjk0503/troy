// Package shipping works out parcel weights and the delivery zone of a country.
package shipping

import (
	"fmt"
	"strings"
)

// Zone is a delivery zone. Carriers price parcels by zone and weight band.
type Zone string

const (
	Domestic      Zone = "domestic"
	Neighbouring  Zone = "neighbouring"
	International Zone = "international"
)

// HomeCountry is where the shop ships from.
const HomeCountry = "NZ"

var neighbours = map[string]bool{"AU": true}

// ZoneOf returns the delivery zone of an ISO country code such as "NZ" or "de".
func ZoneOf(country string) (Zone, error) {
	code := strings.ToUpper(strings.TrimSpace(country))
	if len(code) != 2 {
		return "", fmt.Errorf("shipping: %q is not a two-letter country code", country)
	}
	switch {
	case code == HomeCountry:
		return Domestic, nil
	case neighbours[code]:
		return Neighbouring, nil
	}
	return International, nil
}

// Item is one product in a parcel with its unit weight in kilograms.
type Item struct {
	SKU      string
	Quantity int
	WeightKg float64
}

// PackagingKg is the weight of the box and filling added to every parcel.
const PackagingKg = 0.25

// ParcelWeight is the weight in kilograms of a parcel holding the items.
func ParcelWeight(items []Item) float64 {
	total := PackagingKg
	for _, it := range items {
		total += it.WeightKg * float64(it.Quantity)
	}
	return total
}
