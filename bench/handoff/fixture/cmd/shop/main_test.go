package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var dataDir = filepath.Join("..", "..", "data")

func TestInvoiceCommand(t *testing.T) {
	var out, errs bytes.Buffer
	code := run([]string{"--data", dataDir, "invoice", filepath.Join(dataDir, "order-1001.json")}, &out, &errs)
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errs.String())
	}
	want := `Invoice ORD-1001 for Dana Park
  2 x Notebook (NB-1) @ 3.50 = 7.00
  1 x Green tea (TEA-2) @ 4.25 = 4.25
Subtotal: 11.25
Discount (SPRING10): -1.12
Tax: 0.91
Total: 11.04
`
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestExportCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orders.json")
	list := `[
		{"id": "A-1", "customer": "Ari Moss", "lines": [{"sku": "NB-1", "quantity": 4}]},
		{"id": "A-2", "customer": "Dana Park", "lines": [{"sku": "NB-1", "quantity": 2}, {"sku": "TEA-2", "quantity": 1}], "coupon": "SPRING10"}
	]`
	if err := os.WriteFile(path, []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run([]string{"--data", dataDir, "export", path}, &out, &errs); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errs.String())
	}
	want := "order_id,customer,subtotal,discount,tax,total\n" +
		"A-1,Ari Moss,14.00,0.00,1.40,15.40\n" +
		"A-2,Dana Park,11.25,1.12,0.91,11.04\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage"},
		{[]string{"refund", "x.json"}, 2, "unknown command"},
		{[]string{"--data", dataDir, "invoice", "no-such-order.json"}, 1, "no-such-order.json"},
		{[]string{"--data", "no-such-dir", "invoice", "x.json"}, 1, "catalog"},
	}
	for _, tt := range tests {
		var out, errs bytes.Buffer
		code := run(tt.args, &out, &errs)
		if code != tt.code || !strings.Contains(errs.String(), tt.want) {
			t.Errorf("run(%v) = %d, stderr %q; want %d and %q", tt.args, code, errs.String(), tt.code, tt.want)
		}
	}
}
