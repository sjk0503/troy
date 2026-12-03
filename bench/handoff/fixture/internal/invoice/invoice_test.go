package invoice

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/shop/internal/catalog"
	"example.com/shop/internal/discount"
	"example.com/shop/internal/orders"
)

func fixtures(t *testing.T) (*catalog.Catalog, *discount.Set) {
	t.Helper()
	cat, err := catalog.New(
		catalog.Product{SKU: "NB-1", Name: "Notebook", Category: "general", Price: 350},
		catalog.Product{SKU: "TEA-2", Name: "Green tea", Category: "food", Price: 425},
		catalog.Product{SKU: "BK-7", Name: "Field guide", Category: "book", Price: 1800},
	)
	if err != nil {
		t.Fatal(err)
	}
	coupons, err := discount.NewSet(
		discount.Coupon{Code: "SPRING10", Kind: discount.Percent, Percent: 10},
		discount.Coupon{Code: "FIVEOFF", Kind: discount.Fixed, Amount: 500},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat, coupons
}

func TestGolden(t *testing.T) {
	cat, coupons := fixtures(t)
	order := orders.Order{
		ID:       "ORD-1001",
		Customer: "Dana Park",
		Lines:    []orders.Line{{SKU: "NB-1", Quantity: 2}, {SKU: "TEA-2", Quantity: 1}},
		Coupon:   "SPRING10",
	}
	inv, err := Build(order, cat, coupons)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "ORD-1001.golden"))
	if err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	if err := inv.Render(&got); err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Errorf("rendered invoice:\n%s\nwant:\n%s", got.String(), want)
	}
}

func TestAmounts(t *testing.T) {
	cat, coupons := fixtures(t)
	tests := []struct {
		name                           string
		lines                          []orders.Line
		coupon                         string
		subtotal, discount, tax, total string
	}{
		{"no coupon", []orders.Line{{SKU: "NB-1", Quantity: 4}}, "", "14.00", "0.00", "1.40", "15.40"},
		{"book only", []orders.Line{{SKU: "BK-7", Quantity: 1}}, "SPRING10", "18.00", "1.80", "0.00", "16.20"},
		{"fixed coupon", []orders.Line{{SKU: "NB-1", Quantity: 2}, {SKU: "BK-7", Quantity: 1}}, "FIVEOFF", "25.00", "5.00", "0.70", "20.70"},
		{"fixed coupon capped", []orders.Line{{SKU: "NB-1", Quantity: 1}}, "FIVEOFF", "3.50", "3.50", "0.35", "0.35"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv, err := Build(orders.Order{ID: "T", Customer: "C", Lines: tt.lines, Coupon: tt.coupon}, cat, coupons)
			if err != nil {
				t.Fatal(err)
			}
			got := [4]string{dollars(inv.Subtotal), dollars(inv.Discount), dollars(inv.Tax), dollars(inv.Total)}
			want := [4]string{tt.subtotal, tt.discount, tt.tax, tt.total}
			if got != want {
				t.Errorf("subtotal, discount, tax, total = %v, want %v", got, want)
			}
		})
	}
}

func TestNoCouponLeavesOutDiscountLine(t *testing.T) {
	cat, coupons := fixtures(t)
	inv, err := Build(orders.Order{ID: "O", Customer: "C", Lines: []orders.Line{{SKU: "NB-1", Quantity: 1}}}, cat, coupons)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(inv.Text(), "Discount") {
		t.Errorf("invoice without a coupon has a Discount line:\n%s", inv.Text())
	}
}

func TestBuildErrors(t *testing.T) {
	cat, coupons := fixtures(t)
	_, err := Build(orders.Order{ID: "O", Customer: "C", Lines: []orders.Line{{SKU: "NB-1", Quantity: 1}}, Coupon: "NOPE"}, cat, coupons)
	if err == nil || !strings.Contains(err.Error(), "unknown coupon NOPE") {
		t.Errorf("unknown coupon: %v", err)
	}
	_, err = Build(orders.Order{ID: "O", Customer: "C", Lines: []orders.Line{{SKU: "XX-9", Quantity: 1}}}, cat, coupons)
	if err == nil || !strings.Contains(err.Error(), "XX-9") {
		t.Errorf("unknown SKU: %v", err)
	}
}

func dollars(x float64) string {
	return fmt.Sprintf("%.2f", x)
}
