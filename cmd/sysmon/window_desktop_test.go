//go:build desktop

package main

import (
	"testing"

	"github.com/jeremyhahn/go-sysmon/internal/await"
)

// fakeWindow stands in for the Wails window. Like Wails, close asks the close
// hook on a goroutine of its own, and ends the application unless the hook
// prevents it.
type fakeWindow struct {
	control *windowControl
	visible bool
	ended   bool
	// asked receives once the hook has answered and its answer is applied.
	asked chan struct{}
}

// newFakeWindow returns a shown window whose control sees a tray that is
// running or not.
func newFakeWindow(tray bool) *fakeWindow {
	f := &fakeWindow{visible: true, asked: make(chan struct{})}
	f.control = &windowControl{
		trayRunning: func() bool { return tray },
		show:        func() { f.visible = true },
		hide:        func() { f.visible = false },
		quit:        f.close,
	}
	return f
}

// close is what both the window's close button and Wails' Quit do.
func (f *fakeWindow) close() {
	go func() {
		if !f.control.beforeClose() {
			f.ended = true
		}
		f.asked <- struct{}{}
	}()
}

// closeAndWait closes the window and waits for the outcome.
func (f *fakeWindow) closeAndWait(t *testing.T) {
	t.Helper()
	f.close()
	await.Recv(t, "the close to be answered", f.asked)
}

// TestWindowControl_QuitWithWindowShown verifies the tray's Quit ends the
// application while the window is on screen, instead of hiding it (#174).
func TestWindowControl_QuitWithWindowShown(t *testing.T) {
	f := newFakeWindow(true)

	f.control.requestQuit()
	await.Recv(t, "the quit to be answered", f.asked)

	if !f.ended {
		t.Error("Quit left the application running")
	}
	if !f.visible {
		t.Error("Quit hid the window")
	}
}

// TestWindowControl_QuitWithWindowHidden verifies the tray's Quit ends the
// application after the window was closed to the tray (#174).
func TestWindowControl_QuitWithWindowHidden(t *testing.T) {
	f := newFakeWindow(true)
	f.closeAndWait(t)
	if f.ended || f.visible {
		t.Fatalf("after closing: ended = %v, visible = %v, want a hidden window", f.ended, f.visible)
	}

	f.control.requestQuit()
	await.Recv(t, "the quit to be answered", f.asked)

	if !f.ended {
		t.Error("Quit left the application running")
	}
}

// TestWindowControl_CloseWithTrayHides verifies closing the window while the
// tray runs hides it and keeps the application running.
func TestWindowControl_CloseWithTrayHides(t *testing.T) {
	f := newFakeWindow(true)

	f.closeAndWait(t)

	if f.ended {
		t.Error("closing the window ended the application while the tray was running")
	}
	if f.visible {
		t.Error("closing the window left it on screen")
	}
}

// TestWindowControl_OpenAfterClose verifies Open Monitor brings a closed
// window back, and that closing it again still hides it.
func TestWindowControl_OpenAfterClose(t *testing.T) {
	f := newFakeWindow(true)
	f.closeAndWait(t)

	f.control.open()
	if !f.visible {
		t.Fatal("Open Monitor did not show the window")
	}

	f.closeAndWait(t)
	if f.ended || f.visible {
		t.Errorf("after closing again: ended = %v, visible = %v, want a hidden window", f.ended, f.visible)
	}
}

// TestWindowControl_CloseWithoutTrayEnds verifies closing the window ends the
// application when there is no tray to reopen it from.
func TestWindowControl_CloseWithoutTrayEnds(t *testing.T) {
	f := newFakeWindow(false)

	f.closeAndWait(t)

	if !f.ended {
		t.Error("closing the window left the application running with no tray")
	}
	if !f.visible {
		t.Error("closing the window hid it with no tray to bring it back")
	}
}
