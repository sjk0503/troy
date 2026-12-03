package orders

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	o, err := Parse([]byte(`{"id": "ORD-1", "customer": "Dana Park",
		"lines": [{"sku": "NB-1", "quantity": 2}], "coupon": "SPRING10"}`))
	if err != nil {
		t.Fatal(err)
	}
	if o.ID != "ORD-1" || o.Customer != "Dana Park" || o.Coupon != "SPRING10" {
		t.Errorf("Parse = %+v", o)
	}
	if len(o.Lines) != 1 || o.Lines[0] != (Line{SKU: "NB-1", Quantity: 2}) {
		t.Errorf("lines = %+v", o.Lines)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name  string
		order Order
		want  string
	}{
		{"no id", Order{Customer: "A", Lines: []Line{{"NB-1", 1}}}, "without an id"},
		{"no customer", Order{ID: "O", Lines: []Line{{"NB-1", 1}}}, "no customer"},
		{"no lines", Order{ID: "O", Customer: "A"}, "no lines"},
		{"no sku", Order{ID: "O", Customer: "A", Lines: []Line{{"", 1}}}, "no SKU"},
		{"zero quantity", Order{ID: "O", Customer: "A", Lines: []Line{{"NB-1", 0}}}, "quantity 0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.order.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Validate() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseAll(t *testing.T) {
	list, err := ParseAll([]byte(`[
		{"id": "A", "customer": "X", "lines": [{"sku": "NB-1", "quantity": 1}]},
		{"id": "B", "customer": "Y", "lines": [{"sku": "TEA-2", "quantity": 3}]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1].ID != "B" {
		t.Errorf("ParseAll = %+v", list)
	}
	if _, err := ParseAll([]byte(`[{"id": "A"}]`)); err == nil {
		t.Error("ParseAll accepted an order without a customer")
	}
}

func TestLoadSample(t *testing.T) {
	o, err := Load(filepath.Join("..", "..", "data", "order-1001.json"))
	if err != nil {
		t.Fatal(err)
	}
	if o.ID != "ORD-1001" {
		t.Errorf("sample order id = %s", o.ID)
	}
}
