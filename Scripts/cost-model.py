#!/usr/bin/env python3
"""The arithmetic behind the worked example in docs/RESEARCH.md ("What a memory tool costs").

Everything is in units of one uncached input token, so the result does not depend on a price
list, only on the ratios between prices. It is an estimate from text sizes, not a measurement
of sessions. Run it to print the numbers the document quotes:

    python3 Scripts/cost-model.py
"""

CHARS_PER_TOKEN = 2.8  # mostly English text, as `troy stats` estimates it

# Prices as multiples of the input price (Claude Sonnet-class ratios).
CACHE_WRITE = 1.25
CACHE_READ = (0.05, 0.1)  # both ends of the range are printed
OUTPUT = 5.0

# The session.
REQUESTS = 50  # model requests in one session
REWRITES = 2  # times the cache is written again (a compaction, an idle expiry)
CONVERSATION = 60_000  # tokens one request reads again, on average
STAYS = 25  # requests a tool result stays in the conversation for, on average

# One round trip: the tokens of its result and of its arguments (arguments are output).
TROY_CALL = (300, 150)
EXPLORATION = (2_000, 150)  # reading a file or searching the code

# Characters, measured on the built binaries (docs/RESEARCH.md, "What was measured in this
# repository"): instructions, the definitions loaded up front and the names of the other tools.
FIXED = {"0.2": 4_679, "0.3": 3_643}

# (design, characters of the fixed block with its session start, round trips by the model)
DESIGNS = [
    ("Troy 0.2 at its limits: 6,000 character session start, 12 saves and 4 reads", FIXED["0.2"] + 6_000, 16),
    ("Troy 0.2, typical: the example project's session start (1,813), 8 saves and 3 reads", FIXED["0.2"] + 1_813, 11),
    ("Troy 0.3: session start at its 2,400 character limit, one batched save and 2 reads", FIXED["0.3"] + 2_400, 3),
]


def block(read, rewrites=REWRITES):
    """One token of the fixed block over the session: written once, read by every later
    request, and written again after each rewrite."""
    return CACHE_WRITE + (REQUESTS - 1) * read + rewrites * (CACHE_WRITE - read)


def round_trip(read, call):
    """One more request: the conversation read again, the result written to the cache and
    read by the requests after it, the arguments written by the model."""
    result, arguments = call
    return CONVERSATION * read + result * CACHE_WRITE + arguments * OUTPUT + result * STAYS * read


def main():
    for read in CACHE_READ:
        print(f"cache read at {read} times input")
        print(f"  one token of the fixed block costs {block(read, 0):.2f} with no rewrite, {block(read):.2f} with {REWRITES}")
        print(f"  the conversation read again by one request: {CONVERSATION * read:,.0f}")
        print(f"  one Troy round trip: {round_trip(read, TROY_CALL):,.0f}; one exploration round trip: {round_trip(read, EXPLORATION):,.0f}")
        totals = []
        for name, chars, trips in DESIGNS:
            tokens = chars / CHARS_PER_TOKEN
            totals.append((name, tokens, trips, tokens * block(read) + trips * round_trip(read, TROY_CALL)))
        worst = totals[0][3]
        for name, tokens, trips, total in totals:
            print(f"  {name}")
            print(f"    fixed block {tokens:,.0f} tokens, {trips} round trips, session cost {total:,.0f}"
                  f" = {100 * total / worst:.0f}, pays for itself by sparing {total / round_trip(read, EXPLORATION):.1f} exploration round trips")


if __name__ == "__main__":
    main()
