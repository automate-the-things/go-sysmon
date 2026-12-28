### Fixed

- **The tray's Quit ends the desktop app.** It only hid the window, so the app
  kept running until its process was ended. Closing the window while the tray
  runs still hides it (#174).
