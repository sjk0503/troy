// Package invoice builds the invoice of an order: its priced lines, subtotal, discount, tax
// and total.
package invoice

import (
	"fmt"
	"math"

	"example.com/shop/internal/cart"
	"example.com/shop/internal/catalog"
	"example.com/shop/internal/discount"
	"example.com/shop/internal/money"
	"example.com/shop/internal/orders"
	"example.com/shop/internal/tax"
)

// Line is one line of an invoice. Amounts are in dollars.
type Line struct {
	SKU       string
	Name      string
	Quantity  int
	UnitPrice float64
	Total     float64
}

// Invoice is the bill for one order. Amounts are in dollars.
type Invoice struct {
	OrderID  string
	Customer string
	Lines    []Line
	Subtotal float64
	Coupon   string // empty when the order has no coupon
	Discount float64
	Tax      float64
	Total    float64
}

// Build prices an order. The discount is taken from the subtotal; tax is computed on the
// line totals before the discount; the total is subtotal - discount + tax.
func Build(order orders.Order, cat *catalog.Catalog, coupons *discount.Set) (Invoice, error) {
	if err := order.Validate(); err != nil {
		return Invoice{}, err
	}
	c, err := cart.Build(cat, order.Lines)
	if err != nil {
		return Invoice{}, fmt.Errorf("invoice %s: %w", order.ID, err)
	}
	inv := Invoice{OrderID: order.ID, Customer: order.Customer, Subtotal: c.Subtotal()}
	for _, l := range c.Lines {
		inv.Lines = append(inv.Lines, Line{
			SKU:       l.SKU,
			Name:      l.Name,
			Quantity:  l.Quantity,
			UnitPrice: l.UnitPrice,
			Total:     l.Total(),
		})
	}
	if order.Coupon != "" {
		coupon, ok := coupons.Lookup(order.Coupon)
		if !ok {
			return Invoice{}, fmt.Errorf("invoice %s: unknown coupon %s", order.ID, order.Coupon)
		}
		off := coupon.Apply(money.Cents(math.Round(inv.Subtotal * 100)))
		inv.Coupon = coupon.Code
		inv.Discount = float64(off) / 100
	}
	inv.Tax, err = tax.Compute(c.Lines)
	if err != nil {
		return Invoice{}, fmt.Errorf("invoice %s: %w", order.ID, err)
	}
	inv.Total = inv.Subtotal - inv.Discount + inv.Tax
	return inv, nil
}
