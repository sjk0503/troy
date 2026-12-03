# Handoff: the price migration

Prices are moving from float dollars to integer cents (`money.Cents`).

Done: the catalog and the coupons.

Still to do, in this order:

1. cart totals (`internal/cart`)
2. tax (`internal/tax`)
3. the invoice (`internal/invoice`)
4. the accounting CSV (`internal/export`); its bytes must not change (two-decimal dollars; a
   golden test pins them)

Decided:

- Tax is rounded half-even for each line and the lines are then added up, because the ledger
  import recomputes it that way (26.75 at 10% is 2.68, 26.65 at 10% is 2.66, two lines of 0.05
  give 0.00). The rates become basis points so that the arithmetic stays in integers.
- A percent coupon rounds down to a whole cent; that is already in `internal/discount`.
