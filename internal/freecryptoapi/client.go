package freecryptoapi

import (
	"context"
	"cryptodesk/internal/exchange"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const responseBytes = 16 * 1024 * 1024

func countText(value int) string { return strconv.Itoa(value) }

func wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func providerError(message string) error {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "yearly"):
		return &exchange.Error{Kind: "restricted", Message: "FreeCryptoAPI intraday OHLC requires Pro yearly payment; check the API key's endpoint entitlement"}
	case strings.Contains(lower, "access") || strings.Contains(lower, "subscription") || strings.Contains(lower, "api key") || strings.Contains(lower, "token"):
		return &exchange.Error{Kind: "restricted", Message: "FreeCryptoAPI rejected API-key or subscription access; check Settings and the account's endpoint entitlement"}
	case strings.Contains(lower, "rate") || strings.Contains(lower, "quota") || strings.Contains(lower, "credit"):
		return &exchange.Error{Kind: "rateLimited", Message: "FreeCryptoAPI request credits or rate limit were reached"}
	default:
		return &exchange.Error{Kind: "unavailable", Message: "FreeCryptoAPI rejected the request; check the selected symbol, date range and account access"}
	}
}

// Request paths are fixed internally; the credential is only a Bearer header.
// Raw server bodies and network URL errors never escape into logs/UI errors.
func (s *Service) get(ctx context.Context, auth credentials, path string, query url.Values, dst any) error {
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case s.gate <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		s.mu.Lock()
		now := s.now()
		blocked, due := s.blocked, s.nextRequest
		if due.Before(now) {
			due = now
		}
		s.nextRequest = due.Add(s.pace)
		s.mu.Unlock()
		if blocked.After(now) {
			<-s.gate
			return &exchange.Error{Kind: "rateLimited", Message: "FreeCryptoAPI is backing off after a provider rate limit", RetryAt: blocked.Unix()}
		}
		if err := wait(ctx, due.Sub(now)); err != nil {
			<-s.gate
			return err
		}
		if !s.current(auth) {
			<-s.gate
			return changedSettings()
		}
		u := s.base + path
		if len(query) > 0 {
			u += "?" + query.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			<-s.gate
			return errors.New("FreeCryptoAPI request could not be prepared")
		}
		req.Header.Set("Authorization", "Bearer "+auth.key)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "CryptoDesk/1.0")
		response, err := s.client.Do(req)
		if err != nil {
			<-s.gate
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if attempt < 2 {
				continue
			}
			return &exchange.Error{Kind: "offline", Message: "FreeCryptoAPI network request failed"}
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, responseBytes+1))
		_ = response.Body.Close()
		<-s.gate
		if !s.current(auth) {
			return changedSettings()
		}
		if readErr != nil || len(data) > responseBytes {
			return errors.New("FreeCryptoAPI response could not be read within the supported size limit")
		}
		if response.StatusCode == http.StatusTooManyRequests {
			retry := s.now().Add(time.Minute)
			if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds > 0 && seconds <= 86400 {
				retry = s.now().Add(time.Duration(seconds) * time.Second)
			} else if parsed, err := http.ParseTime(response.Header.Get("Retry-After")); err == nil && parsed.After(s.now()) {
				retry = parsed
			}
			s.mu.Lock()
			if s.generation == auth.generation {
				s.blocked = retry
			}
			s.mu.Unlock()
			return &exchange.Error{Kind: "rateLimited", Message: "FreeCryptoAPI request rate limited; retry after the provider backoff", RetryAt: retry.Unix()}
		}
		if response.StatusCode == 401 || response.StatusCode == 403 {
			return &exchange.Error{Kind: "restricted", Message: "FreeCryptoAPI API key or account access was rejected; check Settings and subscription access"}
		}
		if response.StatusCode >= 500 && attempt < 2 {
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return &exchange.Error{Kind: "unavailable", Message: "FreeCryptoAPI request failed (HTTP " + strconv.Itoa(response.StatusCode) + ")"}
		}
		var envelope struct {
			Status *bool  `json:"status"`
			Error  string `json:"error"`
		}
		if !json.Valid(data) {
			return errors.New("FreeCryptoAPI returned an invalid JSON response")
		}
		_ = json.Unmarshal(data, &envelope)
		if envelope.Status != nil && !*envelope.Status {
			return providerError(envelope.Error)
		}
		if json.Unmarshal(data, dst) != nil {
			return errors.New("FreeCryptoAPI returned an unsupported response format")
		}
		return nil
	}
	return &exchange.Error{Kind: "offline", Message: "FreeCryptoAPI request failed after bounded retries"}
}
