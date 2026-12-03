package export

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"example.com/shop/internal/catalog"
	"example.com/shop/internal/discount"
	"example.com/shop/internal/invoice"
	"example.com/shop/internal/orders"
)

func TestGolden(t *testing.T) {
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
	list := []orders.Order{
		{ID: "ORD-1001", Customer: "Dana Park", Lines: []orders.Line{{SKU: "NB-1", Quantity: 2}, {SKU: "TEA-2", Quantity: 1}}, Coupon: "SPRING10"},
		{ID: "ORD-1002", Customer: "Lee, Sam", Lines: []orders.Line{{SKU: "BK-7", Quantity: 1}, {SKU: "NB-1", Quantity: 2}}, Coupon: "FIVEOFF"},
		{ID: "ORD-1003", Customer: "Ari Moss", Lines: []orders.Line{{SKU: "NB-1", Quantity: 4}}},
	}
	var invoices []invoice.Invoice
	for _, o := range list {
		inv, err := invoice.Build(o, cat, coupons)
		if err != nil {
			t.Fatal(err)
		}
		invoices = append(invoices, inv)
	}
	var got bytes.Buffer
	if err := Write(&got, invoices); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "orders.golden.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("CSV:\n%s\nwant:\n%s", got.Bytes(), want)
	}
}

func TestEmpty(t *testing.T) {
	var got bytes.Buffer
	if err := Write(&got, nil); err != nil {
		t.Fatal(err)
	}
	if got.String() != "order_id,customer,subtotal,discount,tax,total\n" {
		t.Errorf("empty export = %q", got.String())
	}
}
