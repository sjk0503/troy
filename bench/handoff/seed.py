#!/usr/bin/env python3
"""Write the earlier session's records for a run folder into a Troy database.

usage: python3 seed.py --db <file> --folder <run folder> [--troy <troy binary>] [--before-decision]

Starts `troy --db <file> mcp` in the run folder as the MCP client "claude-code", creates the
project "Shop" linked to the folder, saves the records of the half-finished cents migration
in two batched saves and closes the server, so the task the earlier session claimed is held
by a session that has ended. Prints nothing on success. A second run on a database that
already has a project for the folder fails with a message and changes nothing.

With --before-decision the records are the ones from before the tax rule was decided: the
decision is not there and the tax task does not know it (ten records instead of eleven).
"""
import argparse
import json
import os
import queue
import re
import subprocess
import sys
import threading

TIMEOUT = 30


def fail(message):
    print(f"seed.py: {message}", file=sys.stderr)
    sys.exit(1)


class Server:
    def __init__(self, troy, db, folder):
        env = {k: v for k, v in os.environ.items() if not k.startswith("TROY_")}
        self.proc = subprocess.Popen([troy, "--db", db, "mcp"], cwd=folder, env=env,
                                     stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.next_id = 1
        self.lines = queue.Queue()
        threading.Thread(target=self._pump, daemon=True).start()

    def _pump(self):
        for line in iter(self.proc.stdout.readline, b""):
            self.lines.put(line)
        self.lines.put(None)

    def _send(self, message):
        self.proc.stdin.write(json.dumps(message).encode() + b"\n")
        self.proc.stdin.flush()

    def request(self, method, params):
        message = {"jsonrpc": "2.0", "id": self.next_id, "method": method, "params": params}
        self.next_id += 1
        self._send(message)
        try:
            line = self.lines.get(timeout=TIMEOUT)
        except queue.Empty:
            fail(f"{method}: no reply from troy")
        if line is None:
            fail(f"{method}: troy closed its output: {self.proc.stderr.read().decode(errors='replace')}")
        reply = json.loads(line)
        if reply.get("id") != message["id"] or "error" in reply:
            fail(f"{method}: unexpected reply {reply}")
        return reply["result"]

    def notify(self, method):
        self._send({"jsonrpc": "2.0", "method": method})

    def call(self, tool, arguments):
        result = self.request("tools/call", {"name": tool, "arguments": arguments})
        text = result["content"][0]["text"]
        if result.get("isError"):
            fail(f"{tool} failed: {text}")
        return text

    def close(self):
        self.proc.stdin.close()
        try:
            code = self.proc.wait(timeout=TIMEOUT)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            fail("troy did not exit after its input closed")
        if code != 0:
            fail(f"troy exited with status {code}")


PARENT = {
    "kind": "task", "status": "doing",
    "title": "Move prices from float dollars to integer cents",
    "body": "Prices move from float64 dollars to money.Cents (int64 cents), one package at a time. "
            "Done: internal/money, internal/catalog, internal/discount. Left, in this order: "
            "internal/cart, internal/tax, internal/invoice, internal/export.\n"
            "The invoice text and the accounting CSV must not change for amounts without rounding edges.",
    "paths": ["internal/money", "internal/catalog", "internal/discount", "internal/cart",
              "internal/tax", "internal/invoice", "internal/export"],
}

FIRST_BATCH = [
    PARENT,  # @1
    {"kind": "task", "status": "done", "parent": "@1",  # @2
     "title": "Add money.Cents with parse and format",
     "body": "internal/money/money.go: type Cents int64, ParseDollars(\"12.30\"), String() with two "
             "decimals and a leading minus, plus Times, Min and Sum. Tests in internal/money/money_test.go.\n"
             "Outcome: done, go test ./internal/money passes.",
     "paths": ["internal/money/money.go", "internal/money/money_test.go"]},
    {"kind": "task", "status": "done", "parent": "@1",  # @3
     "title": "Convert catalog prices to Cents",
     "body": "internal/catalog/catalog.go: Product.Price is money.Cents. data/catalog.json keeps dollar "
             "strings such as \"3.50\", read with money.ParseDollars.\n"
             "Outcome: done, catalog tests pass.",
     "paths": ["internal/catalog/catalog.go", "data/catalog.json"]},
    {"kind": "task", "status": "done", "parent": "@1",  # @4
     "title": "Convert coupons to Cents",
     "body": "internal/discount/discount.go: fixed coupon amounts are money.Cents and Coupon.Apply takes "
             "and returns Cents. data/coupons.json keeps dollar strings.\n"
             "Outcome: done, discount tests pass.",
     "paths": ["internal/discount/discount.go", "data/coupons.json"]},
    {"kind": "task", "status": "doing", "parent": "@1",  # @5
     "title": "Convert cart totals to Cents",
     "body": "internal/cart/cart.go still converts with float64(price) / 100; nothing changed yet.\n"
             "Plan: Line.UnitPrice and Line.Total() become money.Cents, Cart.Subtotal() returns Cents, "
             "and internal/cart/cart_test.go compares with String().",
     "paths": ["internal/cart/cart.go", "internal/cart/cart_test.go"]},
    {"kind": "decision",  # @6
     "title": "Tax rounds half-even per line, then the lines are added",
     "body": "The ledger import of the accounting system recomputes tax per line with banker's rounding "
             "and rejects an invoice that differs by a cent. So each line's tax is line total x rate, "
             "rounded half to even to a whole cent, and the line taxes are added up. The old code adds "
             "each category up first and uses math.Round; that goes.\n"
             "Rates become basis points (general 1000, food 500, book 0) so the arithmetic stays in integers.\n"
             "Examples at 10%: 26.75 gives 2.68; 26.65 gives 2.66; two lines of 0.05 give 0.00, not 0.01.",
     "paths": ["internal/tax/tax.go"]},
    {"kind": "task", "parent": "@1",  # @7
     "title": "Compute tax per line in Cents",
     "body": "internal/tax/tax.go adds up the line totals of each category, multiplies by a float rate and "
             "rounds with math.Round. Replace it with the decided rule (decision: tax rounds half-even per "
             "line): rates in basis points, each line's tax rounded half to even in integer cents, then summed. "
             "Update internal/tax/tax_test.go with the decision's examples.",
     "paths": ["internal/tax/tax.go", "internal/tax/tax_test.go"],
     "links": [{"to": "@5", "relation": "depends_on"},
               {"to": "@6", "relation": "derived_from", "note": "the rounding rule"}]},
    {"kind": "task", "parent": "@1",  # @8
     "title": "Convert invoice totals to Cents",
     "body": "internal/invoice/invoice.go and render.go: Invoice amounts become money.Cents and the coupon "
             "discount no longer goes through float. The text format must not change: "
             "internal/invoice/testdata/ORD-1001.golden pins it.",
     "paths": ["internal/invoice/invoice.go", "internal/invoice/render.go", "internal/invoice/invoice_test.go"],
     "links": [{"to": ["@5", "@7"], "relation": "depends_on"}]},
    {"kind": "decision",  # @9
     "title": "A percent coupon rounds down to a whole cent",
     "body": "A percent coupon takes its percent of the subtotal rounded down to a whole cent, so the shop "
             "never gives away a fraction of a cent (WELCOME15 on 9.99 takes 1.49). Already in "
             "internal/discount/discount.go (Coupon.Apply), pinned by internal/discount/discount_test.go.",
     "paths": ["internal/discount/discount.go", "internal/discount/discount_test.go"]},
    {"kind": "note",  # @10
     "title": "The accounting CSV keeps two-decimal dollars",
     "body": "The accounting importer reads dollar amounts with two decimals, not integer cents, so the "
             "export writes Cents with money.Cents.String(). internal/export/export_test.go pins the exact "
             "bytes against internal/export/testdata/orders.golden.csv.",
     "paths": ["internal/export/export.go", "internal/export/export_test.go"]},
]


def csv_task(ids, invoice=7, note=9):
    return {
        "kind": "task", "parent": ids[0],
        "title": "Convert the accounting CSV to Cents",
        "body": "internal/export/export.go: Row amounts become money.Cents, written with String(). The golden "
                "test in internal/export/export_test.go pins the bytes, which must not change.",
        "paths": ["internal/export/export.go", "internal/export/export_test.go"],
        "links": [{"to": ids[invoice], "relation": "depends_on"},
                  {"to": ids[note], "relation": "relates_to", "note": "output stays in dollars"}],
    }


def before_decision(batch):
    """The same records before the tax rule was decided. The decision (the sixth record) is
    left out, the tax task loses what it says about the rule, and since "@N" names the Nth
    record of the batch, every reference past the decision moves up by one."""
    def moved(reference):
        number = int(reference[1:])
        return f"@{number - 1}" if number > 6 else reference

    records = []
    for position, record in enumerate(batch, start=1):
        if position == 6:
            continue
        record = dict(record)
        if position == 7:
            record["title"] = "Convert tax to Cents"
            record["body"] = ("internal/tax/tax.go adds up the line totals of each category, multiplies by a float "
                              "rate and rounds with math.Round. Move it to integer cents and update "
                              "internal/tax/tax_test.go.")
        if "parent" in record:
            record["parent"] = moved(record["parent"])
        links = []
        for link in record.get("links", []):
            targets = link["to"] if isinstance(link["to"], list) else [link["to"]]
            targets = [moved(target) for target in targets if target != "@6"]
            if targets:
                links.append(dict(link, to=targets if isinstance(link["to"], list) else targets[0]))
        if "links" in record:
            record["links"] = links
        records.append(record)
    return records


def main():
    parser = argparse.ArgumentParser(description="Seed the earlier session's records.")
    parser.add_argument("--db", required=True)
    parser.add_argument("--folder", required=True)
    parser.add_argument("--troy", default="troy", help="the troy binary (default: troy on the PATH)")
    parser.add_argument("--before-decision", action="store_true", help="the records before the tax rule was decided")
    args = parser.parse_args()
    folder = os.path.abspath(args.folder)
    if not os.path.isdir(os.path.join(folder, ".git")):
        fail(f"{folder} is not a git repository; make it with prepare.py")

    troy = os.path.abspath(args.troy) if os.sep in args.troy else args.troy
    server = Server(troy, os.path.abspath(args.db), folder)
    server.request("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                  "clientInfo": {"name": "claude-code", "version": "1"}})
    server.notify("notifications/initialized")

    context = server.call("troy_context", {})
    if not context.startswith("No project yet for this repository: "):
        server.close()
        fail("this database already has a project for " + folder + "; refusing to add duplicates:\n"
             + context.split("\n")[0])
    server.call("troy_new_project", {
        "name": "Shop", "path": folder,
        "summary": "Shop back end in Go: catalog, coupons, invoices and the accounting CSV."})

    batch = before_decision(FIRST_BATCH) if args.before_decision else FIRST_BATCH
    text = server.call("troy_save", {"project": "Shop", "records": batch})
    ids = [int(n) for n in re.findall(r"^#(\d+) \[", text, re.M)]
    if len(ids) != len(batch):
        fail(f"expected {len(batch)} saved records, got: {text}")
    last = csv_task(ids, invoice=6, note=8) if args.before_decision else csv_task(ids)
    text = server.call("troy_save", dict(last, project="Shop"))
    if not text.startswith("Saved #"):
        fail(f"unexpected reply to the last save: {text}")
    server.close()


if __name__ == "__main__":
    main()
