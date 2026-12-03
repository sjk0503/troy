package shipping

import (
	"math"
	"testing"
)

func TestZoneOf(t *testing.T) {
	tests := []struct {
		country string
		want    Zone
	}{
		{"NZ", Domestic},
		{"nz", Domestic},
		{"AU", Neighbouring},
		{" de ", International},
		{"US", International},
	}
	for _, tt := range tests {
		got, err := ZoneOf(tt.country)
		if err != nil || got != tt.want {
			t.Errorf("ZoneOf(%q) = %v, %v; want %v", tt.country, got, err, tt.want)
		}
	}
	for _, bad := range []string{"", "NZL", "N"} {
		if _, err := ZoneOf(bad); err == nil {
			t.Errorf("ZoneOf(%q) accepted it", bad)
		}
	}
}

func TestParcelWeight(t *testing.T) {
	tests := []struct {
		items []Item
		want  float64
	}{
		{nil, 0.25},
		{[]Item{{SKU: "NB-1", Quantity: 2, WeightKg: 0.3}}, 0.85},
		{[]Item{{SKU: "NB-1", Quantity: 1, WeightKg: 0.3}, {SKU: "BK-7", Quantity: 3, WeightKg: 1.2}}, 4.15},
	}
	for _, tt := range tests {
		if got := ParcelWeight(tt.items); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("ParcelWeight(%v) = %v, want %v", tt.items, got, tt.want)
		}
	}
}
