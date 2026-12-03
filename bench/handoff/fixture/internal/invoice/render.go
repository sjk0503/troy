package invoice

import (
	"fmt"
	"io"
	"strings"
)

// Render writes the invoice as text:
//
//	Invoice ORD-1001 for Dana Park
//	  2 x Notebook (NB-1) @ 3.50 = 7.00
//	Subtotal: 7.00
//	Discount (SPRING10): -0.70
//	Tax: 0.70
//	Total: 7.00
//
// The Discount line is left out when the order has no coupon.
func (inv Invoice) Render(w io.Writer) error {
	_, err := io.WriteString(w, inv.Text())
	return err
}

// Text is the rendered invoice as a string.
func (inv Invoice) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Invoice %s for %s\n", inv.OrderID, inv.Customer)
	for _, l := range inv.Lines {
		fmt.Fprintf(&b, "  %d x %s (%s) @ %.2f = %.2f\n", l.Quantity, l.Name, l.SKU, l.UnitPrice, l.Total)
	}
	fmt.Fprintf(&b, "Subtotal: %.2f\n", inv.Subtotal)
	if inv.Coupon != "" {
		fmt.Fprintf(&b, "Discount (%s): -%.2f\n", inv.Coupon, inv.Discount)
	}
	fmt.Fprintf(&b, "Tax: %.2f\n", inv.Tax)
	fmt.Fprintf(&b, "Total: %.2f\n", inv.Total)
	return b.String()
}
