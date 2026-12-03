// Package cart turns the lines of an order into priced lines and their totals.
package cart

import (
	"fmt"

	"example.com/shop/internal/catalog"
	"example.com/shop/internal/orders"
)

// Line is one priced line: a product, how many, and the unit price in dollars.
type Line struct {
	SKU       string
	Name      string
	Category  string
	Quantity  int
	UnitPrice float64
}

// Total is the unit price times the quantity.
func (l Line) Total() float64 {
	return l.UnitPrice * float64(l.Quantity)
}

// Cart is the priced lines of one order, in order.
type Cart struct {
	Lines []Line
}

// Build prices the lines of an order from the catalog. Every SKU must be in the catalog
// and every quantity must be at least one.
func Build(cat *catalog.Catalog, lines []orders.Line) (*Cart, error) {
	c := &Cart{Lines: make([]Line, 0, len(lines))}
	for _, l := range lines {
		if err := c.Add(cat, l.SKU, l.Quantity); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// Add prices one line and appends it. The same SKU may appear on several lines.
func (c *Cart) Add(cat *catalog.Catalog, sku string, quantity int) error {
	p, ok := cat.Lookup(sku)
	if !ok {
		return fmt.Errorf("cart: unknown SKU %s", sku)
	}
	if quantity < 1 {
		return fmt.Errorf("cart: %s: quantity %d", sku, quantity)
	}
	c.Lines = append(c.Lines, Line{
		SKU:       p.SKU,
		Name:      p.Name,
		Category:  p.Category,
		Quantity:  quantity,
		UnitPrice: float64(p.Price) / 100,
	})
	return nil
}

// Subtotal is the sum of the line totals.
func (c *Cart) Subtotal() float64 {
	var sum float64
	for _, l := range c.Lines {
		sum += l.Total()
	}
	return sum
}
