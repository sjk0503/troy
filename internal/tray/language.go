package tray

import (
	"os"
	"strings"
)

// The menu is in the person's language, as the app is: English, or Korean when the system is
// set to Korean. Each system says it in its own way (Korean in language_*.go); the locale
// variables are how Linux and other Unix systems say it.

var getenv = os.Getenv

// koreanLocale reports whether the locale variables choose Korean. The order is gettext's:
// LANGUAGE (a list, first entry wins) unless the locale is C, then LC_ALL, LC_MESSAGES and LANG.
func koreanLocale(getenv func(string) string) bool {
	locale := ""
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := getenv(name); value != "" {
			locale = value
			break
		}
	}
	if locale != "C" && locale != "POSIX" {
		if list := getenv("LANGUAGE"); list != "" {
			first, _, _ := strings.Cut(list, ":")
			return isKorean(first)
		}
	}
	return isKorean(locale)
}

// isKorean reports whether a language tag or locale name is Korean: "ko", "ko_KR.UTF-8",
// "ko-KR", "ko-Kore-KR".
func isKorean(tag string) bool {
	tag = strings.ToLower(strings.TrimSpace(tag))
	return tag == "ko" || strings.HasPrefix(tag, "ko_") || strings.HasPrefix(tag, "ko-") || strings.HasPrefix(tag, "ko.")
}
