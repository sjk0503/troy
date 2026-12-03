# shop

The back end of a small online shop: a product catalog, coupons, invoices and the CSV that
the accounting system imports. Go, standard library only.

## Run

    go build ./cmd/shop
    ./shop invoice data/order-1001.json
    ./shop export orders.json

`shop` reads `catalog.json` and `coupons.json` from `./data`; `--data <dir>` (before the
command) reads them from another folder:

    ./shop --data /srv/shop/data invoice order.json

## Test

    go test ./...

The invoice and the CSV are pinned by golden files under `internal/invoice/testdata` and
`internal/export/testdata`.

## Layout

| Package | What it does |
| --- | --- |
| `internal/money` | `money.Cents`, parsing and printing dollar amounts |
| `internal/catalog` | products and prices, from `data/catalog.json` |
| `internal/discount` | coupons, from `data/coupons.json` |
| `internal/orders` | the order JSON |
| `internal/cart` | priced lines and the subtotal |
| `internal/tax` | sales tax by product category |
| `internal/invoice` | the invoice of an order and its text |
| `internal/export` | the accounting CSV |
| `internal/inventory` | stock levels per SKU |
| `internal/shipping` | parcel weights and delivery zones |
| `internal/customers` | customer records |
| `cmd/shop` | the command line |

## Data

An order:

    {"id": "ORD-1001", "customer": "Dana Park",
     "lines": [{"sku": "NB-1", "quantity": 2}, {"sku": "TEA-2", "quantity": 1}],
     "coupon": "SPRING10"}

`coupon` is optional. `shop export` takes a JSON array of orders.

Catalog prices and fixed coupon amounts are dollar strings such as `"3.50"`.

Tax rates by category: `general` 10%, `food` 5%, `book` 0%.

## Money rules

- Line total = unit price x quantity; subtotal = sum of the line totals.
- A percent coupon takes its percent of the subtotal, rounded down to a whole cent. A fixed
  coupon takes its amount, at most the subtotal.
- Tax is computed on the line totals before the discount: the line totals of each category
  are added up, multiplied by the category's rate and rounded to the cent.
- Total = subtotal - discount + tax.

## Invoice format

    Invoice ORD-1001 for Dana Park
      2 x Notebook (NB-1) @ 3.50 = 7.00
      1 x Green tea (TEA-2) @ 4.25 = 4.25
    Subtotal: 11.25
    Discount (SPRING10): -1.12
    Tax: 0.91
    Total: 11.04

The `Discount` line is left out when the order has no coupon.

## Accounting CSV

One header row, then one row per order in input order:

    order_id,customer,subtotal,discount,tax,total
    ORD-1001,Dana Park,11.25,1.12,0.91,11.04

Amounts are dollars with two decimals; the discount is positive and `0.00` without a
coupon. Fields are quoted only when they need it (a customer name with a comma).
