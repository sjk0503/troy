//go:build linux

package tray

import "context"

// run shows the icon as a StatusNotifierItem on the session bus (sni.go). Without a display
// there is no desktop to show it on.
func run(ctx context.Context, t *Tray) error {
	env := t.getenv
	if env == nil {
		env = getenv
	}
	if t.getenv == nil && env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "" {
		return ErrUnavailable
	}
	return runStatusItem(ctx, t, env)
}

// Korean reports whether the person reads Korean, as the locale variables say.
func Korean() bool { return koreanLocale(getenv) }
