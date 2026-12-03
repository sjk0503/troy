// Package orders reads customer orders: who ordered which products, and an optional coupon.
package orders

import (
	"encoding/json"
	"fmt"
	"os"
)

// Line is one product of an order and how many of it.
type Line struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

// Order is what a customer asked for.
type Order struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Lines    []Line `json:"lines"`
	Coupon   string `json:"coupon,omitempty"`
}

// Validate checks that the order has an id, a customer and at least one line with a
// positive quantity.
func (o Order) Validate() error {
	if o.ID == "" {
		return fmt.Errorf("orders: order without an id")
	}
	if o.Customer == "" {
		return fmt.Errorf("orders: %s: no customer", o.ID)
	}
	if len(o.Lines) == 0 {
		return fmt.Errorf("orders: %s: no lines", o.ID)
	}
	for i, l := range o.Lines {
		if l.SKU == "" {
			return fmt.Errorf("orders: %s: line %d has no SKU", o.ID, i+1)
		}
		if l.Quantity < 1 {
			return fmt.Errorf("orders: %s: line %d (%s) has quantity %d", o.ID, i+1, l.SKU, l.Quantity)
		}
	}
	return nil
}

// Parse reads one order from JSON and validates it.
func Parse(data []byte) (Order, error) {
	var o Order
	if err := json.Unmarshal(data, &o); err != nil {
		return Order{}, fmt.Errorf("orders: %w", err)
	}
	return o, o.Validate()
}

// ParseAll reads a JSON array of orders and validates each one.
func ParseAll(data []byte) ([]Order, error) {
	var list []Order
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("orders: %w", err)
	}
	for _, o := range list {
		if err := o.Validate(); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// Load reads one order from a file.
func Load(path string) (Order, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Order{}, fmt.Errorf("orders: %w", err)
	}
	return Parse(data)
}

// LoadAll reads a file holding a JSON array of orders.
func LoadAll(path string) ([]Order, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("orders: %w", err)
	}
	return ParseAll(data)
}
