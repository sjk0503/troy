// Package export writes the accounting CSV: one row per order with its amounts in dollars.
package export

import (
	"encoding/csv"
	"fmt"
	"io"

	"example.com/shop/internal/invoice"
)

// Header is the first row of the accounting CSV.
var Header = []string{"order_id", "customer", "subtotal", "discount", "tax", "total"}

// Row is one order's line of the accounting CSV. Amounts are in dollars; the discount is
// written as a positive amount and is 0.00 when the order has no coupon.
type Row struct {
	OrderID  string
	Customer string
	Subtotal float64
	Discount float64
	Tax      float64
	Total    float64
}

// FromInvoice takes the amounts of an invoice.
func FromInvoice(inv invoice.Invoice) Row {
	return Row{
		OrderID:  inv.OrderID,
		Customer: inv.Customer,
		Subtotal: inv.Subtotal,
		Discount: inv.Discount,
		Tax:      inv.Tax,
		Total:    inv.Total,
	}
}

// Fields is the row as CSV fields, amounts with two decimals.
func (r Row) Fields() []string {
	return []string{r.OrderID, r.Customer, dollars(r.Subtotal), dollars(r.Discount), dollars(r.Tax), dollars(r.Total)}
}

// Write writes the header and one row per invoice, in the order given.
func Write(w io.Writer, invoices []invoice.Invoice) error {
	out := csv.NewWriter(w)
	if err := out.Write(Header); err != nil {
		return err
	}
	for _, inv := range invoices {
		if err := out.Write(FromInvoice(inv).Fields()); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func dollars(x float64) string {
	return fmt.Sprintf("%.2f", x)
}
