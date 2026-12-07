//go:build !darwin && !windows && !linux

package tray

import "context"

// run has nowhere to put an icon on the other systems.
func run(ctx context.Context, t *Tray) error { return ErrUnavailable }

// Korean reports whether the person reads Korean, as the locale variables say.
func Korean() bool { return koreanLocale(getenv) }
