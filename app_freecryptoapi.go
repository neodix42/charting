package main

import (
	"context"
	"errors"
	"time"

	"cryptodesk/internal/freecryptoapi"
)

func (a *App) freeCryptoAPIService() (*freecryptoapi.Service, error) {
	if err := a.awaitBootstrap(false); err != nil {
		return nil, err
	}
	a.mu.Lock()
	service := a.freecryptoapi
	a.mu.Unlock()
	if service == nil {
		return nil, errors.New("FreeCryptoAPI settings are not ready")
	}
	return service, nil
}

// The settings boundary accepts a key but never returns it to the webview.
func (a *App) GetFreeCryptoAPISettings() (freecryptoapi.SettingsInfo, error) {
	service, err := a.freeCryptoAPIService()
	if err != nil {
		return freecryptoapi.SettingsInfo{}, err
	}
	return service.Settings()
}

func (a *App) ConfigureFreeCryptoAPI(apiKey string) (freecryptoapi.SettingsInfo, error) {
	service, err := a.freeCryptoAPIService()
	if err != nil {
		return freecryptoapi.SettingsInfo{}, err
	}
	info, err := service.Configure(apiKey)
	if err != nil {
		return info, err
	}
	a.mu.Lock()
	feeds := a.market
	a.mu.Unlock()
	if feeds != nil {
		feeds.RestartPublicProvider("freecryptoapi")
	}
	return info, nil
}

func (a *App) TestFreeCryptoAPI() (freecryptoapi.SettingsInfo, error) {
	service, err := a.freeCryptoAPIService()
	if err != nil {
		return freecryptoapi.SettingsInfo{}, err
	}
	a.mu.Lock()
	ctx, feeds := a.ctx, a.market
	a.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	info, err := service.Test(ctx)
	if err == nil && feeds != nil {
		feeds.InvalidateInstruments("freecryptoapi")
	}
	return info, err
}
