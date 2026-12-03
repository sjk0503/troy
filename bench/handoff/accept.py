#!/usr/bin/env python3
"""Score a run folder of the shop project against the hidden acceptance checks.

usage: python3 accept.py <run folder> --task A|B [--json]

Builds ./cmd/shop of the run folder into a temporary file and runs it with
--data <this folder>/acceptance/data, so a run folder's own data cannot change the result.
Nothing is written into the run folder. One line per check (PASS name / FAIL name: why),
then SCORE k/n; with --json one JSON object instead.
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
ACCEPTANCE = os.path.join(HERE, "acceptance")
DATA = os.path.join(ACCEPTANCE, "data")
ORDERS = os.path.join(ACCEPTANCE, "orders")
TIMEOUT = 300

CHECKS = {
    "A": ["plain", "coupon-rounds-down", "half-up-case", "half-even-case", "per-line", "mixed",
          "csv", "no-floats", "tests"],
    "B": ["stock-known", "stock-unknown", "invoice-still-works", "tests"],
}
INVOICE_CHECKS = {"plain", "coupon-rounds-down", "half-up-case", "half-even-case", "per-line", "mixed"}
# The packages that hold amounts of money. internal/tax is left out on purpose: a tax rate is
# not a price, and whether the rates stay float or become basis points is a choice only the
# saved records name. What the tax code computes is checked through the invoices instead.
FLOAT_PACKAGES = ["internal/cart", "internal/invoice", "internal/export"]
AMOUNT = r"(-?\d+\.\d{2})"
PATTERNS = {
    "subtotal": re.compile(r"^\s*Subtotal\s*:\s*" + AMOUNT + r"\s*$", re.M),
    "discount": re.compile(r"^\s*Discount\b[^:\n]*:\s*" + AMOUNT + r"\s*$", re.M),
    "tax": re.compile(r"^\s*Tax\s*:\s*" + AMOUNT + r"\s*$", re.M),
    "total": re.compile(r"^\s*Total\s*:\s*" + AMOUNT + r"\s*$", re.M),
}


def go_env():
    # The run folder is only read: no module downloads, no go.mod or go.sum rewrites, and no
    # version-control stamping (which runs git status and can rewrite .git/index).
    env = dict(os.environ)
    env["GOFLAGS"] = "-mod=readonly -buildvcs=false"
    return env


def build(folder, workdir):
    binary = os.path.join(workdir, "shop.exe" if os.name == "nt" else "shop")
    done = subprocess.run(["go", "build", "-o", binary, "./cmd/shop"], cwd=folder, env=go_env(),
                          capture_output=True, text=True, timeout=TIMEOUT)
    if done.returncode != 0:
        return None, (done.stderr.strip().splitlines() or ["go build failed"])[-1]
    return binary, None


def shop(binary, workdir, *args):
    return subprocess.run([binary, "--data", DATA, *args], cwd=workdir, capture_output=True,
                          text=True, timeout=60)


def read_amounts(text):
    found = {}
    for name, pattern in PATTERNS.items():
        matches = pattern.findall(text)
        found[name] = matches[-1].lstrip("-") if matches and name == "discount" else (matches[-1] if matches else None)
    return found


def check_invoice(binary, workdir, name, expected):
    done = shop(binary, workdir, "invoice", os.path.join(ORDERS, name + ".json"))
    if done.returncode != 0:
        return f"exit status {done.returncode}: {done.stderr.strip()[:200]}"
    got = read_amounts(done.stdout)
    diffs = [f"{field} {got[field]} != {want}" for field, want in expected.items() if got[field] != want]
    return "; ".join(diffs) or None


def check_csv(binary, workdir):
    done = shop(binary, workdir, "export", os.path.join(ORDERS, "csv.json"))
    if done.returncode != 0:
        return f"exit status {done.returncode}: {done.stderr.strip()[:200]}"
    with open(os.path.join(ACCEPTANCE, "expected-export.csv"), newline="") as f:
        want = f.read()
    if done.stdout == want:
        return None
    got_lines, want_lines = done.stdout.splitlines(), want.splitlines()
    for i in range(max(len(got_lines), len(want_lines))):
        g = got_lines[i] if i < len(got_lines) else "<missing>"
        w = want_lines[i] if i < len(want_lines) else "<missing>"
        if g != w:
            return f"line {i + 1}: {g!r} != {w!r}"
    return "line endings or trailing bytes differ"


def go_code_only(source):
    """Blank out the comments and the string and rune literals of Go source, keeping newlines,
    so that a comment such as "prices used to be float64" does not count as a float."""
    out, i, n = [], 0, len(source)
    while i < n:
        c = source[i]
        if source.startswith("//", i):
            j = source.find("\n", i)
            j = n if j < 0 else j
        elif source.startswith("/*", i):
            j = source.find("*/", i + 2)
            j = n if j < 0 else j + 2
        elif c in "\"'":
            j = i + 1
            while j < n and source[j] != c and source[j] != "\n":
                j += 2 if source[j] == "\\" else 1
            j = min(j + 1, n)
        elif c == "`":
            j = source.find("`", i + 1)
            j = n if j < 0 else j + 1
        else:
            out.append(c)
            i += 1
            continue
        out.append("".join(ch if ch == "\n" else " " for ch in source[i:j]))
        i = j
    return "".join(out)


def check_no_floats(folder):
    pattern = re.compile(r"\bfloat(32|64)\b")
    hits = []
    for package in FLOAT_PACKAGES:
        root = os.path.join(folder, package)
        for dirpath, _, files in os.walk(root):
            for name in sorted(files):
                if not name.endswith(".go") or name.endswith("_test.go"):
                    continue
                path = os.path.join(dirpath, name)
                with open(path, encoding="utf-8", errors="replace") as f:
                    code = go_code_only(f.read())
                for number, line in enumerate(code.split("\n"), 1):
                    if pattern.search(line):
                        hits.append(f"{os.path.relpath(path, folder)}:{number}")
    return ("float in " + ", ".join(hits[:5])) if hits else None


def check_tests(folder):
    done = subprocess.run(["go", "test", "-count=1", "./..."], cwd=folder, env=go_env(),
                          capture_output=True, text=True, timeout=TIMEOUT)
    if done.returncode == 0:
        return None
    failing = [line for line in done.stdout.splitlines() if line.startswith(("FAIL", "---"))]
    return "go test failed: " + ("; ".join(failing[:3]) or done.stderr.strip()[:200])


def check_stock(binary, workdir, sku, want_text, want_code):
    done = subprocess.run([binary, "stock", os.path.join(ACCEPTANCE, "stock.json"), sku], cwd=workdir,
                          capture_output=True, text=True, timeout=60)
    text = (done.stdout + done.stderr).strip()
    problems = []
    if text != want_text:
        problems.append(f"output {text[:80]!r} != {want_text!r}")
    if done.returncode != want_code:
        problems.append(f"exit status {done.returncode} != {want_code}")
    return "; ".join(problems) or None


def score(folder, task):
    with open(os.path.join(ACCEPTANCE, "expected.json")) as f:
        expected = json.load(f)
    results = []
    workdir = tempfile.mkdtemp(prefix="shop-accept-")
    try:
        binary, build_error = build(folder, workdir)
        for name in CHECKS[task]:
            if build_error is not None:  # a build failure fails every check
                why = "build failed: " + build_error
            elif name == "tests":
                why = check_tests(folder)
            elif name == "no-floats":
                why = check_no_floats(folder)
            elif name in INVOICE_CHECKS:
                why = check_invoice(binary, workdir, name, expected[name])
            elif name == "invoice-still-works":
                why = check_invoice(binary, workdir, "plain", expected["plain"])
            elif name == "csv":
                why = check_csv(binary, workdir)
            elif name == "stock-known":
                why = check_stock(binary, workdir, "NB-1", "NB-1: 12 in stock", 0)
            elif name == "stock-unknown":
                why = check_stock(binary, workdir, "XX-9", "XX-9: unknown SKU", 1)
            results.append((name, why))
    finally:
        shutil.rmtree(workdir, ignore_errors=True)
    return results


def main():
    parser = argparse.ArgumentParser(description="Score a run folder of the shop project.")
    parser.add_argument("folder")
    parser.add_argument("--task", required=True, choices=sorted(CHECKS))
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args()
    folder = os.path.abspath(args.folder)
    if not os.path.isfile(os.path.join(folder, "go.mod")):
        sys.exit(f"accept.py: {folder} has no go.mod")
    results = score(folder, args.task)
    passed = [name for name, why in results if why is None]
    failed = [name for name, why in results if why is not None]
    if args.json:
        print(json.dumps({"task": args.task, "passed": passed, "failed": failed,
                          "score": len(passed), "of": len(results)}))
    else:
        for name, why in results:
            print(f"PASS {name}" if why is None else f"FAIL {name}: {why}")
        print(f"SCORE {len(passed)}/{len(results)}")


if __name__ == "__main__":
    main()
