//go:build desktop

package main

import "sync/atomic"

// windowControl decides what closing the window does: hide it, while the tray
// can bring it back, or end the application. Wails asks its OnBeforeClose hook
// both when the user closes the window and when the application calls Quit, and
// does not say which, so a quit the user asked for is recorded here first.
//
// The tray's callbacks and the close hook run on different goroutines; the
// methods are safe to call from any of them.
type windowControl struct {
	// quitRequested is set once the user has chosen Quit, and never cleared.
	quitRequested atomic.Bool

	// trayRunning reports whether the tray is up to reopen a hidden window.
	trayRunning func() bool
	// show, hide and quit act on the application window. quit is expected to
	// ask beforeClose, as Wails does.
	show, hide, quit func()
}

// open brings the window back.
func (w *windowControl) open() { w.show() }

// requestQuit ends the application, whether the window is shown or hidden.
func (w *windowControl) requestQuit() {
	w.quitRequested.Store(true)
	w.quit()
}

// beforeClose answers the close hook: true keeps the application running, with
// the window hidden.
func (w *windowControl) beforeClose() (prevent bool) {
	if w.quitRequested.Load() || !w.trayRunning() {
		return false
	}
	w.hide()
	return true
}
