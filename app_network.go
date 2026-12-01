package main

import (
	"context"

	"cryptodesk/internal/networkinfo"
)

// GetPublicIP is independent of JForex settings and login. The settings panel
// requests it only while visible; application shutdown cancels the lookup.
func (a *App) GetPublicIP() (networkinfo.PublicIP, error) {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	return networkinfo.GetPublicIP(ctx)
}
