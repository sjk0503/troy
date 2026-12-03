#!/usr/bin/env python3
"""Makes released-format.sqlite, the fixture of TestOpening_ADatabaseMadeByTheCLibraryOpensAndWorks.

The Go build must keep reading the databases people already have: files written by the Swift
version through the C SQLite library. This script writes such a file with the C library
(Python's sqlite3 module) by running the statements the Swift version ran, in its order:
the settings and the migration of Store.prepare, the search index, and the INSERT and UPDATE
statements of Store+Projects.swift, Store+Records.swift and Store+Links.swift. The schema text
is read from schema.go, where a test pins it to the Swift text byte for byte.

Run from the repository root:  python3 internal/core/testdata/make-fixture.py
The file is named .sqlite because the repository's .gitignore leaves every *.db out.
The data is made up. The file only ever needs making again if the fixture's content should change.
"""
import ast
import json
import os
import re
import sqlite3
import sys

here = os.path.dirname(os.path.abspath(__file__))


def go_constant(source, name):
    """The value of a Go string constant written as quoted lines joined with +."""
    start = source.index("const " + name + " = ")
    lines = []
    for line in source[start:].split("\n")[1:]:
        match = re.fullmatch(r'\t("(?:[^"\\]|\\.)*")( \+)?', line)
        if not match:
            break
        lines.append(ast.literal_eval(match.group(1)))
        if not match.group(2):
            break
    return "".join(lines)


def encode(strings):
    """A list of strings as the Swift version stored it: compact JSON, nothing escaped that need not be."""
    return json.dumps(strings, ensure_ascii=False, separators=(",", ":"))


schema = open(os.path.join(here, "..", "schema.go"), encoding="utf-8").read()
migration = go_constant(schema, "schemaV1")
search_index = go_constant(schema, "SchemaSearchIndex")

target = os.path.join(here, "released-format.sqlite")
for suffix in ("", "-wal", "-shm"):
    if os.path.exists(target + suffix):
        os.remove(target + suffix)

db = sqlite3.connect(target, isolation_level=None)
db.execute("PRAGMA busy_timeout = 5000")
db.execute("PRAGMA journal_mode = WAL")
db.executescript("PRAGMA synchronous = NORMAL;\nPRAGMA foreign_keys = ON;\nPRAGMA temp_store = MEMORY;")


def run_all(script):
    """Runs the statements of a script one by one inside the open transaction (executescript would commit)."""
    rest = script
    while rest.strip():
        end = 0
        while True:
            end = rest.index(";", end) + 1
            if sqlite3.complete_statement(rest[:end]):
                break
        db.execute(rest[:end])
        rest = rest[end:]


db.execute("BEGIN IMMEDIATE")
db.execute("PRAGMA application_id = 1414680409")
run_all(migration)
db.execute("PRAGMA user_version = 1")
db.execute("COMMIT")

db.execute("BEGIN IMMEDIATE")
run_all(search_index)
db.execute("COMMIT")

T = 1795000000000  # 2026-11-18, in milliseconds


def write(statement, values=()):
    db.execute("BEGIN IMMEDIATE")
    row = db.execute(statement, values).lastrowid
    db.execute("COMMIT")
    return row


def project(name, summary, paths, at):
    db.execute("BEGIN IMMEDIATE")
    row = db.execute(
        "INSERT INTO projects (name, summary, status, created_at, updated_at) VALUES (?, ?, 'active', ?, ?)",
        (name, summary, at, at)).lastrowid
    for path in paths:
        db.execute("INSERT INTO project_paths (path, project_id) VALUES (?, ?)", (path, row))
    db.execute("COMMIT")
    return row


def record(project_id, kind, status, title, body, tags, paths, agent, at):
    claim = status == "doing"
    return write(
        "INSERT INTO records (project_id, kind, status, title, body, tags, paths, source, assignee, claimed_at, rev, created_at, updated_at, updated_by)\n"
        "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)",
        (project_id, kind, status, title, body, encode(tags), encode(paths), agent,
         agent if claim else None, at if claim else None, at, at, agent))


def link(source, target, relation, note, agent, at):
    # Symmetric relations are stored with the smaller id first (Store.orient).
    if relation in ("relates_to", "conflicts_with") and source > target:
        source, target = target, source
    return write(
        "INSERT INTO links (source_id, target_id, relation, note, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)",
        (source, target, relation, note, agent, at))


shop = project("shop", "The web shop. Made-up data for a test.", ["/Users/me/dev/shop"], T)
notes = project("노트", "", [], T + 1000)
db.execute("BEGIN IMMEDIATE")
db.execute("UPDATE projects SET status = ?, updated_at = ? WHERE id = ?", ("archived", T + 2000, notes))
db.execute("COMMIT")

checkout = record(shop, "task", "open", "Rebuild the checkout page", "Three steps instead of five.\n\nDone when an order goes through on a phone.",
                  ["checkout", "ui/ux"], ["src/checkout"], "claude-code/a3f", T + 10_000)
adapter = record(shop, "task", "doing", "Write the payment adapter", "One interface in front of both providers.",
                 ["payments", "R&D"], ["src/payments/adapter.ts", "src/payments"], "codex/7c1", T + 20_000)
old = record(shop, "decision", "done", "Keep both payment providers behind feature flags", "Flags per provider.",
             ["payments"], [], "app", T + 30_000)
new = record(shop, "decision", "open", "One payment adapter, providers behind it", "Flags were not enough: the call sites differed.",
             ["payments"], ["src/payments"], "claude-code/a3f", T + 40_000)
korean = record(shop, "note", "open", "토큰별 호출 제한 정책", "결제 API 호출 제한은 토큰마다 따로 센다.\n검색은 두 글자 낱말도 찾아야 한다.",
                ["결제", "고객 인터뷰"], ["docs/한글 문서.md"], "codex/7c1", T + 50_000)
result = record(shop, "result", "done", "Load test of the checkout", "p95 under 300 ms at 200 orders a minute. " + "Details follow. " * 40,
                [], [], "codex/7c1", T + 60_000)
prompt = record(notes, "prompt", "open", "Review a change for missing error handling", "List every call that can fail and is not checked.",
                ["review"], [], "app", T + 70_000)

link(checkout, adapter, "depends_on", "needs the adapter", "claude-code/a3f", T + 80_000)
link(new, old, "supersedes", "flags were not enough", "claude-code/a3f", T + 81_000)
link(adapter, new, "derived_from", "", "codex/7c1", T + 82_000)
link(korean, adapter, "relates_to", "", "codex/7c1", T + 83_000)
link(old, new, "conflicts_with", "", "app", T + 84_000)
link(result, checkout, "part_of", "", "codex/7c1", T + 85_000)

# Two changes, as Store+Records.swift writes them: the version trigger keeps what was there before.
write("UPDATE records SET title = ?, rev = rev + 1, updated_at = ?, updated_by = ? WHERE id = ?",
      ("Rebuild the checkout page in three steps", T + 90_000, "claude-code/a3f", checkout))
write("UPDATE records SET body = CASE WHEN body = '' THEN ? ELSE body || char(10) || char(10) || ? END, tags = ?, rev = rev + 1, updated_at = ?, updated_by = ? WHERE id = ?",
      ("Checked on two phones.", "Checked on two phones.", encode(["checkout", "ui/ux", "mobile"]), T + 91_000, "codex/7c1", checkout))

db.execute("PRAGMA optimize")
db.execute("PRAGMA wal_checkpoint(TRUNCATE)")
db.close()
left = [name for name in os.listdir(here) if name.startswith("released-format.sqlite")]
print("wrote", target, os.path.getsize(target), "bytes with SQLite", sqlite3.sqlite_version, left)
if left != ["released-format.sqlite"]:
    sys.exit("the database is not one file")
