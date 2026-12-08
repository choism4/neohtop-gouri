//go:build !darwin

package main

type companionTrayState struct{}

func (c *CompanionManager) configurePlatform(_ bool, _ bool) error {
	// Only opt in to hiding the main window when a native tray icon exists to reopen it.
	c.mu.Lock()
	c.keepRunning = false
	c.mu.Unlock()
	return nil
}

func (c *CompanionManager) positionOverview() {
	// Window runtime centers or retains position when native tray geometry is unavailable.
}
