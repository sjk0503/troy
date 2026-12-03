// Command shop prints invoices and the accounting CSV of the shop's orders.
//
// Usage:
//
//	shop [--data dir] invoice <order.json>
//	shop [--data dir] export <orders.json>
//
// The catalog and the coupons are read from catalog.json and coupons.json in the data
// folder, which is ./data unless --data names another.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"example.com/shop/internal/catalog"
	"example.com/shop/internal/discount"
	"example.com/shop/internal/export"
	"example.com/shop/internal/invoice"
	"example.com/shop/internal/orders"
)

const usage = `usage:
  shop [--data dir] invoice <order.json>    print the invoice of an order
  shop [--data dir] export <orders.json>    print the accounting CSV of a list of orders
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the whole program; it returns the exit status.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("shop", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	dataDir := flags.String("data", "data", "folder holding catalog.json and coupons.json")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	rest := flags.Args()
	if len(rest) != 2 {
		flags.Usage()
		return 2
	}
	command, path := rest[0], rest[1]
	var err error
	switch command {
	case "invoice":
		err = printInvoice(stdout, *dataDir, path)
	case "export":
		err = printExport(stdout, *dataDir, path)
	default:
		fmt.Fprintf(stderr, "shop: unknown command %q\n", command)
		flags.Usage()
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "shop: %v\n", err)
		return 1
	}
	return 0
}

func loadData(dir string) (*catalog.Catalog, *discount.Set, error) {
	cat, err := catalog.Load(filepath.Join(dir, "catalog.json"))
	if err != nil {
		return nil, nil, err
	}
	coupons, err := discount.Load(filepath.Join(dir, "coupons.json"))
	if err != nil {
		return nil, nil, err
	}
	return cat, coupons, nil
}

func printInvoice(w io.Writer, dataDir, path string) error {
	cat, coupons, err := loadData(dataDir)
	if err != nil {
		return err
	}
	order, err := orders.Load(path)
	if err != nil {
		return err
	}
	inv, err := invoice.Build(order, cat, coupons)
	if err != nil {
		return err
	}
	return inv.Render(w)
}

func printExport(w io.Writer, dataDir, path string) error {
	cat, coupons, err := loadData(dataDir)
	if err != nil {
		return err
	}
	list, err := orders.LoadAll(path)
	if err != nil {
		return err
	}
	invoices := make([]invoice.Invoice, 0, len(list))
	for _, order := range list {
		inv, err := invoice.Build(order, cat, coupons)
		if err != nil {
			return err
		}
		invoices = append(invoices, inv)
	}
	return export.Write(w, invoices)
}
