package tax

import (
	"fmt"
	"testing"

	"example.com/shop/internal/cart"
)

func line(category string, unit float64, quantity int) cart.Line {
	return cart.Line{SKU: "T-" + category, Name: category, Category: category, Quantity: quantity, UnitPrice: unit}
}

func TestCompute(t *testing.T) {
	tests := []struct {
		name  string
		lines []cart.Line
		want  string
	}{
		{"general", []cart.Line{line("general", 3.50, 2)}, "0.70"},
		{"food", []cart.Line{line("food", 4.00, 3)}, "0.60"},
		{"book is free of tax", []cart.Line{line("book", 18.00, 1)}, "0.00"},
		{"mixed", []cart.Line{line("general", 3.50, 2), line("food", 4.25, 1)}, "0.91"},
		{"two general lines", []cart.Line{line("general", 3.50, 2), line("general", 8.20, 1)}, "1.52"},
		{"all categories", []cart.Line{line("general", 12.00, 1), line("food", 6.00, 2), line("book", 9.99, 1)}, "1.80"},
		{"nothing", nil, "0.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Compute(tt.lines)
			if err != nil {
				t.Fatal(err)
			}
			if s := fmt.Sprintf("%.2f", got); s != tt.want {
				t.Errorf("Compute = %s, want %s", s, tt.want)
			}
		})
	}
}

func TestUnknownCategory(t *testing.T) {
	if _, err := Compute([]cart.Line{line("toys", 1, 1)}); err == nil {
		t.Error("Compute accepted an unknown category")
	}
	if _, err := Rate("toys"); err == nil {
		t.Error("Rate accepted an unknown category")
	}
}

func TestRates(t *testing.T) {
	for category, want := range map[string]float64{"general": 0.10, "food": 0.05, "book": 0} {
		got, err := Rate(category)
		if err != nil || got != want {
			t.Errorf("Rate(%s) = %v, %v; want %v", category, got, err, want)
		}
	}
}
