//go:build bindings

package main

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"cryptodesk/internal/screener"
	"cryptodesk/internal/storage"
)

func TestScreenerOvernightFacadePersistsWithoutOpeningDownloaderOrChangingWorkspace(t *testing.T) {
	profile := t.TempDir()
	store, err := storage.Open(filepath.Join(profile, "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	before, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	manager := screener.New(profile)
	defer manager.Close()
	app := &App{store: store, screener: manager, ctx: context.Background()}
	initial := app.GetScreener()
	if initial.Overnight == nil || !initial.Overnight.Enabled || len(initial.Jobs) != 0 {
		t.Fatal("overnight defaults must be available before a Downloader view is opened", initial)
	}
	configured, err := app.ConfigureScreenerOvernightDownloads(false)
	if err != nil || configured.Overnight == nil || configured.Overnight.Enabled || len(configured.Jobs) != 0 {
		t.Fatal("could not disable automatic downloads without starting provider work", configured, err)
	}
	// Other preference writers must preserve the overnight setting.
	destination := filepath.Join(profile, "selected downloads")
	if _, err = app.ConfigureScreenerDirectory(destination); err != nil {
		t.Fatal(err)
	}
	if _, err = app.ConfigureScreenerConcurrency(7); err != nil {
		t.Fatal(err)
	}
	reopened := screener.New(profile)
	defer reopened.Close()
	restored := reopened.Info()
	if restored.Overnight == nil || restored.Overnight.Enabled || restored.Directory != destination || restored.Concurrency != 7 || len(restored.Jobs) != 0 {
		t.Fatal("machine-local preference did not restore independently of UI and jobs", restored)
	}
	configured, err = app.ConfigureScreenerOvernightDownloads(true)
	if err != nil || configured.Overnight == nil || !configured.Overnight.Enabled || configured.Directory != destination || configured.Concurrency != 7 {
		t.Fatal("enabling automatic downloads changed other saved settings", configured, err)
	}
	after, err := store.Load()
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("nightly download preference changed the workspace", err)
	}
}

func TestScreenerOvernightFacadeHonorsServiceReadinessCancellation(t *testing.T) {
	manager := screener.New(t.TempDir())
	defer manager.Close()
	ctx, cancel := context.WithCancel(context.Background())
	services := newServiceStartup()
	app := &App{screener: manager, services: services, ctx: ctx}
	result := make(chan error, 1)
	go func() {
		_, err := app.ConfigureScreenerOvernightDownloads(false)
		result <- err
	}()
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("unrestored service must return the caller cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("overnight configuration remained blocked after application cancellation")
	}
	if info := manager.Info(); info.Overnight == nil || !info.Overnight.Enabled || len(info.Jobs) != 0 {
		t.Fatal("cancelled facade changed preference or started downloads", info)
	}
}
