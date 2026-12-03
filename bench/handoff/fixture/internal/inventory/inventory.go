// Package inventory holds the stock level of each product.
package inventory

import (
	"encoding/json"
	"fmt"
	"os"
)

// Stock is the number of units on hand per SKU.
type Stock struct {
	levels map[string]int
}

// Parse reads stock levels from a JSON object such as {"NB-1": 12, "TEA-2": 0}.
// Levels may not be negative.
func Parse(data []byte) (*Stock, error) {
	levels := make(map[string]int)
	if err := json.Unmarshal(data, &levels); err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	for sku, n := range levels {
		if sku == "" {
			return nil, fmt.Errorf("inventory: empty SKU")
		}
		if n < 0 {
			return nil, fmt.Errorf("inventory: %s has a negative level %d", sku, n)
		}
	}
	return &Stock{levels: levels}, nil
}

// Load reads the stock file at path.
func Load(path string) (*Stock, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	return Parse(data)
}

// Level returns the units on hand of a SKU, and false when the file does not list it.
func (s *Stock) Level(sku string) (int, bool) {
	n, ok := s.levels[sku]
	return n, ok
}
