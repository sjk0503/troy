// Package catalog holds the products the shop sells and their prices.
package catalog

import (
	"encoding/json"
	"fmt"
	"os"

	"example.com/shop/internal/money"
)

// Product is one thing the shop sells. Category decides its tax rate.
type Product struct {
	SKU      string
	Name     string
	Category string
	Price    money.Cents
}

// Catalog is the set of products, looked up by SKU.
type Catalog struct {
	bySKU map[string]Product
	order []string
}

// entry is a product as the JSON file writes it; the price is a dollar string like "3.50".
type entry struct {
	SKU      string `json:"sku"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Price    string `json:"price"`
}

// New makes a catalog of the given products. SKUs must be unique and non-empty.
func New(products ...Product) (*Catalog, error) {
	c := &Catalog{bySKU: make(map[string]Product, len(products))}
	for _, p := range products {
		if p.SKU == "" {
			return nil, fmt.Errorf("catalog: product %q has no SKU", p.Name)
		}
		if p.Category == "" {
			return nil, fmt.Errorf("catalog: product %s has no category", p.SKU)
		}
		if p.Price < 0 {
			return nil, fmt.Errorf("catalog: product %s has a negative price", p.SKU)
		}
		if _, dup := c.bySKU[p.SKU]; dup {
			return nil, fmt.Errorf("catalog: SKU %s appears twice", p.SKU)
		}
		c.bySKU[p.SKU] = p
		c.order = append(c.order, p.SKU)
	}
	return c, nil
}

// Parse reads a catalog from JSON: an array of {"sku", "name", "category", "price"}.
func Parse(data []byte) (*Catalog, error) {
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	products := make([]Product, 0, len(entries))
	for _, e := range entries {
		price, err := money.ParseDollars(e.Price)
		if err != nil {
			return nil, fmt.Errorf("catalog: price of %s: %w", e.SKU, err)
		}
		products = append(products, Product{SKU: e.SKU, Name: e.Name, Category: e.Category, Price: price})
	}
	return New(products...)
}

// Load reads the catalog file at path.
func Load(path string) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	return Parse(data)
}

// Lookup finds a product by SKU.
func (c *Catalog) Lookup(sku string) (Product, bool) {
	p, ok := c.bySKU[sku]
	return p, ok
}

// Products returns every product in file order.
func (c *Catalog) Products() []Product {
	out := make([]Product, 0, len(c.order))
	for _, sku := range c.order {
		out = append(out, c.bySKU[sku])
	}
	return out
}
