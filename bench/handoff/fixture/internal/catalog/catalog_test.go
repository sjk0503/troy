package catalog

import (
	"path/filepath"
	"strings"
	"testing"

	"example.com/shop/internal/money"
)

func TestParse(t *testing.T) {
	data := []byte(`[
		{"sku": "NB-1", "name": "Notebook", "category": "general", "price": "3.50"},
		{"sku": "TEA-2", "name": "Green tea", "category": "food", "price": "4.25"}
	]`)
	c, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Lookup("TEA-2")
	if !ok {
		t.Fatal("TEA-2 not found")
	}
	want := Product{SKU: "TEA-2", Name: "Green tea", Category: "food", Price: 425}
	if p != want {
		t.Errorf("Lookup(TEA-2) = %+v, want %+v", p, want)
	}
	if _, ok := c.Lookup("XX-9"); ok {
		t.Error("Lookup(XX-9) found a product")
	}
	if got := len(c.Products()); got != 2 {
		t.Errorf("len(Products()) = %d, want 2", got)
	}
	if first := c.Products()[0].SKU; first != "NB-1" {
		t.Errorf("first product = %s, want NB-1 (file order)", first)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, json, want string
	}{
		{"bad price", `[{"sku":"A","name":"a","category":"general","price":"3.5.0"}]`, "price of A"},
		{"duplicate", `[{"sku":"A","name":"a","category":"general","price":"1"},{"sku":"A","name":"b","category":"general","price":"2"}]`, "twice"},
		{"no sku", `[{"name":"a","category":"general","price":"1"}]`, "no SKU"},
		{"no category", `[{"sku":"A","name":"a","price":"1"}]`, "no category"},
		{"negative", `[{"sku":"A","name":"a","category":"general","price":"-1"}]`, "negative"},
		{"not json", `{`, "catalog"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestLoadShippedCatalog(t *testing.T) {
	c, err := Load(filepath.Join("..", "..", "data", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range c.Products() {
		switch p.Category {
		case "general", "food", "book":
		default:
			t.Errorf("%s has unknown category %q", p.SKU, p.Category)
		}
	}
	if p, _ := c.Lookup("NB-1"); p.Price != money.MustParse("3.50") {
		t.Errorf("NB-1 price = %v, want 3.50", p.Price)
	}
}
