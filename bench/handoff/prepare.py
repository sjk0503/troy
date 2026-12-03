#!/usr/bin/env python3
"""Make one run folder: a copy of the fixture as a git repository with one commit.

usage: python3 prepare.py <new run folder> [--notes] [--instructions]

With --notes the earlier session's notes (conditions/HANDOFF.md) are added as HANDOFF.md in a
second commit. With --instructions the project's instructions for agents
(conditions/project-instructions.md, the rule to keep a HANDOFF.md) are added as CLAUDE.md in
a commit of their own. Refuses a folder that exists. Prints the folder's absolute path and nothing else.
"""
import os
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
FIXTURE = os.path.join(HERE, "fixture")
NOTES = os.path.join(HERE, "conditions", "HANDOFF.md")
DATE = "2026-11-24T16:40:00+00:00"
MESSAGE = """Move catalog and coupons to integer cents

Prices in the catalog and coupon amounts are money.Cents now. Cart, tax, invoice and the
accounting export still work in float dollars.
"""
NOTES_DATE = "2026-11-24T16:52:00+00:00"
NOTES_MESSAGE = "Add handoff notes for the price migration"
INSTRUCTIONS = os.path.join(HERE, "conditions", "project-instructions.md")
INSTRUCTIONS_DATE = "2026-11-24T09:05:00+00:00"
INSTRUCTIONS_MESSAGE = "Add project instructions for agents"


def git(folder, date, *args):
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update({
        "GIT_AUTHOR_NAME": "Shop Dev", "GIT_AUTHOR_EMAIL": "dev@example.com", "GIT_AUTHOR_DATE": date,
        "GIT_COMMITTER_NAME": "Shop Dev", "GIT_COMMITTER_EMAIL": "dev@example.com", "GIT_COMMITTER_DATE": date,
        "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
    })
    # Line endings stay as they are in the fixture on every system: the golden files are
    # compared byte for byte.
    subprocess.run(["git", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main",
                    "-c", "core.autocrlf=false", *args],
                   cwd=folder, env=env, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)


def prepare(folder, notes=False, instructions=False):
    folder = os.path.abspath(folder)
    if os.path.lexists(folder):
        sys.exit(f"prepare.py: {folder} exists; give a new folder")
    shutil.copytree(FIXTURE, folder)
    git(folder, DATE, "init", "-q")
    if instructions:
        # The instructions were there before the migration began.
        shutil.copyfile(INSTRUCTIONS, os.path.join(folder, "CLAUDE.md"))
        git(folder, INSTRUCTIONS_DATE, "add", "CLAUDE.md")
        git(folder, INSTRUCTIONS_DATE, "commit", "-q", "-m", INSTRUCTIONS_MESSAGE)
    git(folder, DATE, "add", "-A")
    git(folder, DATE, "commit", "-q", "-m", MESSAGE)
    if notes:
        shutil.copyfile(NOTES, os.path.join(folder, "HANDOFF.md"))
        git(folder, NOTES_DATE, "add", "HANDOFF.md")
        git(folder, NOTES_DATE, "commit", "-q", "-m", NOTES_MESSAGE)
    return folder


def main():
    args = [a for a in sys.argv[1:] if a not in ("--notes", "--instructions")]
    if len(args) != 1:
        sys.exit("usage: prepare.py <new run folder> [--notes] [--instructions]")
    print(prepare(args[0], notes="--notes" in sys.argv[1:], instructions="--instructions" in sys.argv[1:]))


if __name__ == "__main__":
    main()
