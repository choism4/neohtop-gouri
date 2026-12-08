//go:build !darwin

package main

type companionTrayState struct{}

func (c *CompanionManager) configurePlatform(enabled bool, keepRunning bool) error {
	c.mu.Lock()
	c.keepRunning = enabled && keepRunning
	c.mu.Unlock()
	return nil
}

func (c *CompanionManager) positionOverview() {
	// Window runtime centers or retains position when native tray geometry is unavailable.
}
