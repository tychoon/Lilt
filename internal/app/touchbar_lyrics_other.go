//go:build !darwin

package app

// The Touch Bar only exists on macOS, so every other platform keeps a no-op
// implementation and the feature simply never turns on.

type touchBarLyrics struct {
	a *app
}

func supportsTouchBarLyrics() bool { return false }

func (a *app) syncTouchBarLyrics() {}

func (a *app) toggleTouchBarLyrics() {}

func (t *touchBarLyrics) close() {}
