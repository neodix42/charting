package main

import (
	"context"
	"errors"
	"testing"
)

func TestPublicIPLookupHonorsApplicationCancellationWithoutAccountServices(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// An IP lookup requires no workspace, credential store, Java process or
	// JForex manager. Shutdown cancellation must prevent the HTTP request.
	app := &App{ctx: ctx}
	result, err := app.GetPublicIP()
	if !errors.Is(err, context.Canceled) || result.Address != "" || result.CheckedAt != 0 {
		t.Fatal(result, err)
	}
}
