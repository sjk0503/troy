package web

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The same samples as internal/web/jstest/headline.test.mjs, which checks the copy of the rule
// the app's development server uses, plus the cases that are about characters.

func TestDisplayWidthCountsWideCharactersAsTwo(t *testing.T) {
	for text, want := range map[string]int{
		"":           0,
		"abc":        3,
		"결제":         4,
		"SQLite 저장소": 7 + 6,
		"ＡＢ":         4, // fullwidth Latin
		"日本語":        6,
		"é":          1,
		"é":         2, // a combining mark counts as a character of its own
		"→ ✓ …":      5,
	} {
		if got := displayWidth(text); got != want {
			t.Errorf("displayWidth(%q) = %d, want %d", text, got, want)
		}
	}
	if !isWide('가') || isWide('a') || isWide('é') || isWide('…') {
		t.Error("isWide: Hangul is wide; Latin letters and the ellipsis are not")
	}
}

func TestHeadlineOfShortTitleIsTheTitle(t *testing.T) {
	for title, want := range map[string]string{
		"Ship offline mode":          "Ship offline mode",
		"  Ship   offline\n\tmode  ": "Ship offline mode",
		strings.Repeat("a", 44):      strings.Repeat("a", 44),
		strings.Repeat("가", 22):      strings.Repeat("가", 22),
		"":                           "",
		" \n\t ":                     "",
		"오프라인 모드 출시":                 "오프라인 모드 출시",
		"Ship offline　mode":          "Ship offline mode", // no-break and ideographic spaces
		// It fits, so a clause break in it changes nothing.
		"Benchmark: SQLite against one file per note": "Benchmark: SQLite against one file per note",
	} {
		if got := Headline(title); got != want {
			t.Errorf("Headline(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestHeadlineCutsAtTheFirstClauseBreakThatLeavesTwelveToFortyFourUnits(t *testing.T) {
	for title, want := range map[string]string{
		"Benchmark results for the new search index: p95 latency drops from 180 ms to 45 ms":       "Benchmark results for the new search index…",
		"Rewrite the cart total reducer (moves tax and shipping math to the server)":               "Rewrite the cart total reducer…",
		"Decide the cache key, then the eviction policy; measure both under production load":       "Decide the cache key…",
		"Use integer minor units for money. Floats drift when totals are summed across currencies": "Use integer minor units for money…",
		"Move session storage to Redis - the in-memory map loses every login on deploy":            "Move session storage to Redis…",
		"결제 웹훅 중복 처리: 같은 이벤트가 두 번 오면 주문이 두 개 생기는 문제":                                               "결제 웹훅 중복 처리…",
		"세션 저장소를 Redis로 이전, 배포할 때마다 로그인이 풀리는 문제 해결":                                                "세션 저장소를 Redis로 이전…",
		// A head of exactly 12 units and one of exactly 44.
		"abcdefghijkl: " + strings.Repeat("x", 40):               "abcdefghijkl…",
		strings.Repeat("a", 44) + ": " + strings.Repeat("x", 10): strings.Repeat("a", 44) + "…",
		// A space in front of the break is not part of the head.
		"Decide the cache key , then the eviction policy and measure both of them": "Decide the cache key…",
	} {
		if got := Headline(title); got != want {
			t.Errorf("Headline(%q)\n got  %q\n want %q", title, got, want)
		}
	}
}

func TestHeadlineSkipsAClauseBreakThatLeavesTooShortAHead(t *testing.T) {
	for title, want := range map[string]string{
		// "Fix" is 3 units, and the comma comes after unit 44: the last space within 43 decides.
		"Fix: the cart total drifts from the order total when a coupon is removed, again": "Fix: the cart total drifts from the order…",
		// The second break is usable.
		"API: rate limit the search endpoint, because the crawler takes it down every night": "API: rate limit the search endpoint…",
		// 11 units are too few for a clause break, so the last space decides, and that is the
		// one after the colon. 45 units are too many, and there the first space comes too late.
		"abcdefghijk: " + strings.Repeat("x", 40):                "abcdefghijk:…",
		strings.Repeat("a", 45) + ": " + strings.Repeat("x", 10): strings.Repeat("a", 43) + "…",
	} {
		if got := Headline(title); got != want {
			t.Errorf("Headline(%q)\n got  %q\n want %q", title, got, want)
		}
	}
}

func TestHeadlineWithoutClauseBreakCutsAtTheLastSpaceWithinFortyThreeUnits(t *testing.T) {
	for title, want := range map[string]string{
		"Investigate why the product search latency doubles when facets exceed twenty": "Investigate why the product search latency…",
		"결제 승인 후 웹훅이 두 번 도착할 때 주문이 중복 생성되는 문제 수정 (idempotency key 적용)":                 "결제 승인 후 웹훅이 두 번 도착할 때 주문이…",
		// The space right after unit 43 still counts: the head is 43 units and the ellipsis the 44th.
		strings.Repeat("a", 43) + " " + strings.Repeat("b", 10): strings.Repeat("a", 43) + "…",
		// One unit later it does not.
		strings.Repeat("a", 44) + " " + strings.Repeat("b", 10): strings.Repeat("a", 43) + "…",
	} {
		got := Headline(title)
		if got != want {
			t.Errorf("Headline(%q)\n got  %q\n want %q", title, got, want)
		}
		if displayWidth(got) > headlineUnits {
			t.Errorf("Headline(%q) = %q is %d units wide", title, got, displayWidth(got))
		}
	}
}

func TestHeadlineOfOneUnbrokenRunIsCutToFortyThreeUnits(t *testing.T) {
	for title, want := range map[string]string{
		strings.Repeat("x", 60): strings.Repeat("x", 43) + "…",
		strings.Repeat("가", 30): strings.Repeat("가", 21) + "…",
		// A wide character that would straddle unit 43 is left out whole.
		"a" + strings.Repeat("가", 30): "a" + strings.Repeat("가", 21) + "…",
	} {
		if got := Headline(title); got != want {
			t.Errorf("Headline(%q)\n got  %q\n want %q", title, got, want)
		}
	}
}

func TestHeadlineNeverCutsInsideACombiningSequence(t *testing.T) {
	for title, want := range map[string]string{
		// e + combining acute: the cut would fall between the two.
		strings.Repeat("a", 42) + "é" + strings.Repeat("b", 10): strings.Repeat("a", 42) + "…",
		// A heart drawn as an emoji: the symbol and a variation selector.
		strings.Repeat("a", 42) + "❤️" + strings.Repeat("b", 10): strings.Repeat("a", 42) + "…",
		// Two people joined by a zero-width joiner: not cut after the joiner either.
		strings.Repeat("a", 39) + "\U0001F469‍\U0001F4BB" + strings.Repeat("b", 10): strings.Repeat("a", 39) + "…",
		// Hangul written as separate letters (a lead, a vowel, a final): the syllable stays whole.
		strings.Repeat("a", 41) + "한" + strings.Repeat("b", 10): strings.Repeat("a", 41) + "…",
	} {
		got := Headline(title)
		if got != want {
			t.Errorf("Headline(%q)\n got  %q\n want %q", title, got, want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("Headline(%q) is not valid UTF-8", title)
		}
	}
}

func TestHeadlinesNeverExceedFortyFourUnitsPlusTheEllipsis(t *testing.T) {
	titles := []string{
		"Checkout: move tax calculation to the server so the cart total cannot drift from the order total",
		"재고 동기화 워커가 창고 시스템 응답 지연 시 같은 SKU를 두 번 차감하는 경합 조건 재현 및 수정",
		"README",
		"A, B, C, D, E, F, G, H, I, J, K, L, M, N, O, P, Q, R, S, T, U, V, W, X, Y, Z and the rest of it",
		"한글과 English가 섞인 아주 긴 제목: mixed scripts should still cut at a sensible place",
		strings.Repeat("긴제목", 80),
		strings.Repeat("word ", 48),
		strings.Repeat("á", 120),
	}
	for _, title := range titles {
		short := Headline(title)
		if short == "" {
			t.Errorf("Headline(%q) is empty", title)
		}
		head := strings.TrimSuffix(short, ellipsis)
		if displayWidth(head) > headlineUnits {
			t.Errorf("Headline(%q) = %q: the head is %d units wide", title, short, displayWidth(head))
		}
		if displayWidth(strings.Join(strings.Fields(title), " ")) > headlineUnits && !strings.HasSuffix(short, ellipsis) {
			t.Errorf("Headline(%q) = %q should end in an ellipsis", title, short)
		}
		if strings.HasSuffix(head, " ") {
			t.Errorf("Headline(%q) = %q has a space in front of the ellipsis", title, short)
		}
		if !strings.HasPrefix(strings.Join(strings.Fields(title), " "), head) {
			t.Errorf("Headline(%q) = %q is not the start of the title", title, short)
		}
	}
}
