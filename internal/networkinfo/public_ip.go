// Package networkinfo provides read-only network information independently of
// account connections, market data and the desktop framework.
package networkinfo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const publicIPEndpoint = "https://api64.ipify.org?format=json"
const publicIPTimeout = 8 * time.Second
const publicIPBodyLimit = 4096

// PublicIP is an observation of the app's public HTTPS connection, not account
// state. It is never written to settings or portable workspace files.
type PublicIP struct {
	Address   string `json:"address"`
	CheckedAt int64  `json:"checkedAt"`
}

var publicIPClient = &http.Client{
	Timeout: publicIPTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// GetPublicIP performs a fresh bounded lookup. The shared HTTP transport may
// reuse its connection, but no previously observed address is treated as current.
func GetPublicIP(ctx context.Context) (PublicIP, error) {
	return getPublicIP(ctx, publicIPClient, time.Now)
}

func getPublicIP(ctx context.Context, client *http.Client, now func() time.Time) (PublicIP, error) {
	if err := ctx.Err(); err != nil {
		return PublicIP{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, publicIPTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, publicIPEndpoint, nil)
	if err != nil {
		return PublicIP{}, errors.New("Could not prepare the public IP lookup")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "CryptoDesk public IP lookup")
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return PublicIP{}, ctx.Err()
		}
		return PublicIP{}, errors.New("Could not check the current public IP. Check your connection and retry")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return PublicIP{}, errors.New("The public IP lookup service is unavailable. Retry the lookup")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, publicIPBodyLimit+1))
	if err != nil {
		if ctx.Err() != nil {
			return PublicIP{}, ctx.Err()
		}
		return PublicIP{}, errors.New("Could not read the public IP response. Retry the lookup")
	}
	var result struct {
		IP string `json:"ip"`
	}
	if len(body) > publicIPBodyLimit || json.Unmarshal(body, &result) != nil {
		return PublicIP{}, errors.New("The public IP lookup returned an invalid response. Retry the lookup")
	}
	address, err := netip.ParseAddr(strings.TrimSpace(result.IP))
	if err != nil || address.Zone() != "" {
		return PublicIP{}, errors.New("The public IP lookup returned an invalid address. Retry the lookup")
	}
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() {
		return PublicIP{}, errors.New("The public IP lookup did not return a public address. Retry the lookup")
	}
	return PublicIP{Address: address.String(), CheckedAt: now().UnixMilli()}, nil
}
