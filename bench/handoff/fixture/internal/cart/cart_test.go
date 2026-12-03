package cart

import (
	"fmt"
	"strings"
	"testing"

	"example.com/shop/internal/catalog"
	"example.com/shop/internal/orders"
)

func testCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	c, err := catalog.New(
		catalog.Product{SKU: "NB-1", Name: "Notebook", Category: "general", Price: 350},
		catalog.Product{SKU: "TEA-2", Name: "Green tea", Category: "food", Price: 425},
		catalog.Product{SKU: "BK-7", Name: "Field guide", Category: "book", Price: 1800},
	)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBuild(t *testing.T) {
	c, err := Build(testCatalog(t), []orders.Line{{SKU: "NB-1", Quantity: 2}, {SKU: "TEA-2", Quantity: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(c.Lines))
	}
	first := c.Lines[0]
	if first.Name != "Notebook" || first.Category != "general" || first.Quantity != 2 {
		t.Errorf("first line = %+v", first)
	}
	if got := fmt.Sprintf("%.2f", first.Total()); got != "7.00" {
		t.Errorf("first line total = %s, want 7.00", got)
	}
	if got := fmt.Sprintf("%.2f", c.Subtotal()); got != "11.25" {
		t.Errorf("Subtotal = %s, want 11.25", got)
	}
}

func TestSubtotal(t *testing.T) {
	tests := []struct {
		lines []orders.Line
		want  string
	}{
		{[]orders.Line{{SKU: "BK-7", Quantity: 1}}, "18.00"},
		{[]orders.Line{{SKU: "NB-1", Quantity: 4}, {SKU: "BK-7", Quantity: 2}}, "50.00"},
		{[]orders.Line{{SKU: "TEA-2", Quantity: 3}}, "12.75"},
		{[]orders.Line{{SKU: "NB-1", Quantity: 1}, {SKU: "NB-1", Quantity: 1}}, "7.00"},
	}
	for _, tt := range tests {
		c, err := Build(testCatalog(t), tt.lines)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%.2f", c.Subtotal()); got != tt.want {
			t.Errorf("Subtotal(%v) = %s, want %s", tt.lines, got, tt.want)
		}
	}
}

func TestBuildErrors(t *testing.T) {
	if _, err := Build(testCatalog(t), []orders.Line{{SKU: "XX-9", Quantity: 1}}); err == nil || !strings.Contains(err.Error(), "unknown SKU XX-9") {
		t.Errorf("unknown SKU: %v", err)
	}
	if _, err := Build(testCatalog(t), []orders.Line{{SKU: "NB-1", Quantity: 0}}); err == nil {
		t.Error("quantity 0 was accepted")
	}
}
