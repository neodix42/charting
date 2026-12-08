package screener

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const overnightRetryDelay = 15 * time.Minute
const overnightMaxAttempts = 3
const overnightBoundaryDelay = 5 * time.Second
const overnightClosingGrace = 5 * time.Minute

// OvernightInfo is read-only scheduler state. The scheduler never changes the
// user's Downloader selection, timeframe or date fields.
type OvernightInfo struct {
	Enabled       bool   `json:"enabled"`
	TimeZone      string `json:"timeZone"`
	Status        string `json:"status"`
	Message       string `json:"message"`
	NextRun       int64  `json:"nextRun,omitempty"`
	LastStarted   int64  `json:"lastStarted,omitempty"`
	LastCompleted int64  `json:"lastCompleted,omitempty"`
	Cutoff        string `json:"cutoff,omitempty"`
	Total         int    `json:"total"`
	Completed     int    `json:"completed"`
	Failed        int    `json:"failed"`
}

type overnightRun struct {
	Night       string `json:"night"`
	Cutoff      string `json:"cutoff"`
	Directory   string `json:"directory"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"`
	Attempts    int    `json:"attempts"`
	Started     int64  `json:"started"`
	Finished    int64  `json:"finished,omitempty"`
	RetryAt     int64  `json:"retryAt,omitempty"`
	Total       int    `json:"total"`
	Completed   int    `json:"completed"`
	Failed      int    `json:"failed"`
}

type overnightState struct {
	Runs            []overnightRun `json:"runs"`
	Owner           string         `json:"owner,omitempty"`
	SuppressedNight string         `json:"suppressedNight,omitempty"`
}

type overnightPlan struct {
	ctx                                                            context.Context
	night, cutoff, directory, previousFingerprint, syntheticSource string
	now                                                            time.Time
}

func copyOvernight(value *overnightState) *overnightState {
	if value == nil {
		return nil
	}
	result := *value
	result.Runs = append([]overnightRun(nil), value.Runs...)
	return &result
}
func downloadFingerprint(jobs []Job) string {
	if len(jobs) == 0 {
		return ""
	}
	hash := sha256.New()
	for _, job := range jobs {
		hash.Write([]byte(job.ID))
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}
func (m *Manager) overnightNowLocked() time.Time {
	if m.overnightNow != nil {
		return m.overnightNow()
	}
	return time.Now()
}

// Calendar construction intentionally uses wall-clock boundaries: adding four
// elapsed hours to midnight is wrong across daylight-saving transitions.
func overnightWindow(now time.Time) (night string, start, end, grace time.Time) {
	y, month, d := now.Date()
	start = time.Date(y, month, d, 0, 0, 0, 0, now.Location())
	end = time.Date(y, month, d, 4, 0, 0, 0, now.Location())
	return start.Format("2006-01-02"), start, end, end.Add(overnightClosingGrace)
}
func overnightNextNight(now time.Time) time.Time {
	y, month, d := now.Date()
	return time.Date(y, month, d+1, 0, 0, int(overnightBoundaryDelay/time.Second), 0, now.Location())
}
func (m *Manager) ownedOvernightLocked() *overnightRun {
	if m.overnight == nil || m.overnight.Owner == "" {
		return nil
	}
	fingerprint := downloadFingerprint(m.jobs)
	if fingerprint != m.overnight.Owner {
		return nil
	}
	for i := range m.overnight.Runs {
		run := &m.overnight.Runs[i]
		if run.Fingerprint == fingerprint && run.Directory == m.batchDirectory {
			return run
		}
	}
	return nil
}
func (m *Manager) overnightInfoLocked() *OvernightInfo {
	now := m.overnightNowLocked()
	info := &OvernightInfo{Enabled: m.overnightEnabled, TimeZone: now.Location().String(), Status: m.overnightStatus, Message: m.overnightMessage, NextRun: m.overnightNext}
	if info.Status == "" {
		info.Status = "waiting"
		info.Message = "Automatically updates existing Dukascopy and Hyperliquid D1/W1 downloads between 00:00 and 04:00 local time, with a final close check just after 04:00."
	}
	if info.NextRun == 0 {
		info.NextRun = overnightNextNight(now).UnixMilli()
	}
	if m.overnight != nil && len(m.overnight.Runs) > 0 {
		run := m.overnight.Runs[len(m.overnight.Runs)-1]
		info.LastStarted, info.LastCompleted, info.Cutoff = run.Started, run.Finished, run.Cutoff
		info.Total, info.Completed, info.Failed = run.Total, run.Completed, run.Failed
		if info.Status == "waiting" || info.Status == "" {
			info.Status = run.Status
		}
	}
	if owned := m.ownedOvernightLocked(); owned != nil && m.active {
		info.Status = "running"
		info.Message = "Updating existing D1 histories, then rebuilding W1 histories. The batch can finish after 04:00."
		info.Total, info.Completed, info.Failed = len(m.jobs), 0, 0
		for _, job := range m.jobs {
			if job.Status == "completed" {
				info.Completed++
			}
			if job.Status == "failed" {
				info.Failed++
			}
		}
	}
	if !m.overnightEnabled {
		info.Status = "disabled"
		info.Message = "Automatic overnight downloads are disabled."
		info.NextRun = 0
	}
	return info
}

// StartOvernight is called by the application, independently of tab visibility.
// Constructors intentionally do not start clocks or network work in unit tests.
func (m *Manager) StartOvernight(parent context.Context) {
	if parent == nil {
		parent = context.Background()
	}
	m.mu.Lock()
	if m.closed || m.overnightCancel != nil || parent.Err() != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	m.overnightCancel = cancel
	m.overnightWake = make(chan struct{}, 1)
	wake := m.overnightWake
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer func() { m.mu.Lock(); m.overnightCancel = nil; m.mu.Unlock() }()
		for {
			if ctx.Err() != nil {
				return
			}
			m.mu.Lock()
			now := m.overnightNowLocked()
			m.mu.Unlock()
			m.overnightTick(ctx, now)
			timer := time.NewTimer(time.Second * 30)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-wake:
				timer.Stop()
			case <-timer.C:
			}
		}
	}()
}
func (m *Manager) wakeOvernightLocked() {
	if m.overnightWake != nil {
		select {
		case m.overnightWake <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) ConfigureOvernightDownloads(enabled bool) (Info, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return m.Info(), errors.New("screener is closed")
	}
	if m.settingsError != "" {
		err := errors.New(m.settingsError)
		info := m.infoLocked()
		m.mu.Unlock()
		return info, err
	}
	previous := m.overnightEnabled
	m.overnightEnabled = enabled
	if err := m.savePreferences(m.directory, m.concurrency); err != nil {
		m.overnightEnabled = previous
		info := m.infoLocked()
		m.mu.Unlock()
		return info, fmt.Errorf("save overnight downloads: %w", err)
	}
	var done chan struct{}
	if !enabled && m.ownedOvernightLocked() != nil {
		m.cancelLocked()
		if run := m.ownedOvernightLocked(); run != nil {
			run.Status = "disabled"
		}
		m.saveDownloadsLocked()
		done = m.batchDone
	}
	m.wakeOvernightLocked()
	m.mu.Unlock()
	if done != nil {
		<-done
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stateError != "" {
		return m.infoLocked(), errors.New(m.stateError)
	}
	return m.infoLocked(), nil
}

func (m *Manager) overnightBusyLocked() string {
	if m.settingsError != "" || m.stateError != "" || m.viewError != "" || m.invalidDownloads {
		return "Resolve the saved Screener settings or queue error before automatic downloads."
	}
	if m.active || m.downloadsPaused || m.liveActive || m.refreshActive || m.enrichmentActive || m.analysisActiveLocked() || m.pendingLocked() {
		return "Waiting for the current Screener operation to finish; existing work is preserved."
	}
	if m.ownedOvernightLocked() == nil {
		for _, job := range m.jobs {
			if job.Status == "failed" {
				return "Resume or cancel the failed manual download queue before overnight downloads; its checkpoints are preserved."
			}
		}
	}
	return ""
}

func (m *Manager) overnightTick(ctx context.Context, now time.Time) {
	night, _, end, grace := overnightWindow(now)
	m.mu.Lock()
	defer func() { m.mu.Unlock() }()
	if m.closed || !m.overnightEnabled || ctx.Err() != nil || m.overnightPlanning {
		return
	}
	m.overnightNext = overnightNextNight(now).UnixMilli()
	if !now.Before(grace) {
		return
	}
	if m.overnight != nil && m.overnight.SuppressedNight == night {
		m.overnightStatus = "cancelled"
		m.overnightMessage = "Overnight downloads were cancelled for this local night; the next night remains scheduled."
		return
	}
	// The Hyperliquid close validator deliberately leaves a two-second safety
	// buffer. Wait five seconds after UTC midnight before freezing the cutoff.
	utcStart := now.UTC().Truncate(24 * time.Hour)
	if now.Sub(utcStart) < overnightBoundaryDelay {
		m.overnightStatus = "waiting"
		m.overnightMessage = "Waiting a few seconds for the new UTC daily close before the overnight update."
		m.overnightNext = utcStart.Add(overnightBoundaryDelay).UnixMilli()
		return
	}
	cutoff := utcStart.Format("2006-01-02")
	if now.Before(end.Add(overnightBoundaryDelay)) {
		m.overnightNext = end.Add(overnightBoundaryDelay).UnixMilli()
	}
	if message := m.overnightBusyLocked(); message != "" {
		m.overnightStatus = "waiting"
		m.overnightMessage = message
		next := now.Add(30 * time.Second)
		if next.After(grace) {
			next = grace
		}
		m.overnightNext = next.UnixMilli()
		return
	}
	if m.overnight != nil {
		for i := range m.overnight.Runs {
			run := &m.overnight.Runs[i]
			if run.Night != night || run.Cutoff != cutoff || run.Directory != m.directory {
				continue
			}
			if run.Status == "failed" && run.Attempts < overnightMaxAttempts && m.ownedOvernightLocked() == run {
				m.overnightStatus = "retrying"
				m.overnightMessage = "A provider request failed; retrying only this night's failed jobs, at most three attempts with 15 minutes between attempts."
				m.overnightNext = run.RetryAt
				if run.RetryAt >= grace.UnixMilli() {
					m.overnightStatus = "failed"
					m.overnightMessage = overnightRunMessage(*run) + " Its retry deadline is outside tonight's window; the next overnight window is scheduled."
					m.overnightNext = overnightNextNight(now).UnixMilli()
					return
				}
				if now.UnixMilli() >= run.RetryAt {
					m.retryOvernightLocked(run, now)
				}
			} else {
				m.overnightStatus = run.Status
				m.overnightMessage = overnightRunMessage(*run)
			}
			return
		}
	}
	directory := m.directory
	syntheticSource := m.view.SyntheticSource
	plan := &overnightPlan{ctx: ctx, night: night, cutoff: cutoff, directory: directory, previousFingerprint: downloadFingerprint(m.jobs), syntheticSource: syntheticSource, now: now}
	m.overnightPlanning = true
	m.mu.Unlock()
	requests, assets, order, err := planOvernightDownloads(directory, cutoff, syntheticSource)
	m.mu.Lock()
	m.overnightPlanning = false
	if m.closed || !m.overnightEnabled || ctx.Err() != nil || m.directory != directory {
		return
	}
	if err != nil {
		m.overnightStatus = "failed"
		m.overnightMessage = "Plan overnight downloads: " + cleanMessage(err.Error())
		return
	}
	if len(requests) == 0 {
		m.overnightStatus = "no-assets"
		m.overnightMessage = "No published D1/W1 downloads are available in this folder. Download assets first; overnight updates do not add new instruments."
		return
	}
	m.mu.Unlock()
	_, err = m.commitDownloadBatchOwned(requests, assets, order, false, plan)
	m.mu.Lock()
	if err != nil {
		m.overnightStatus = "waiting"
		m.overnightMessage = "Overnight downloads could not start: " + cleanMessage(err.Error())
	}
}

func overnightRunMessage(run overnightRun) string {
	switch run.Status {
	case "completed":
		return fmt.Sprintf("Completed %d D1/W1 jobs through %s UTC (exclusive).", run.Completed, run.Cutoff)
	case "failed":
		return fmt.Sprintf("%d overnight jobs failed; completed files are retained. Inspect Downloader job errors or Resume downloads. Automatic retries are limited to three attempts within the overnight window.", run.Failed)
	case "cancelled", "disabled":
		return "Overnight downloads were stopped; published files are retained. No automatic restart is allowed for this local night."
	case "paused":
		return "Overnight downloads retain their saved checkpoints for continuation."
	}
	return "Overnight download work is scheduled."
}

func planOvernightDownloads(directory, cutoff, syntheticSource string) ([]Request, map[string]Instrument, []string, error) {
	names, err := csvNames(directory)
	if err != nil {
		return nil, nil, nil, err
	}
	symbols := map[string]map[string]bool{"dukascopy": {}, "hyperliquid": {}, freeCryptoAPISource: {}}
	for _, name := range names {
		match := parseDownloadFilename(directory, name)
		if raw := downloadFilename.FindStringSubmatch(strings.ToLower(name)); match == nil && raw != nil && (raw[2] == "d1" || raw[2] == "w1") && (fileDataSource(name) == "hyperliquid" || fileDataSource(name) == freeCryptoAPISource) {
			return nil, nil, nil, fmt.Errorf("verify Hyperliquid identity for %s; its saved native-market mapping is missing or invalid", name)
		}
		if match == nil || (match[2] != "d1" && match[2] != "w1") {
			continue
		}
		symbols[fileDataSource(name)][match[1]] = true
	}
	to, err := time.Parse("2006-01-02", cutoff)
	if err != nil {
		return nil, nil, nil, err
	}
	// Latest bars need only a recent suffix. Existing histories and indicators
	// are merged by the normal workers; no default-2010 backfill is introduced.
	from := to.AddDate(0, 0, -14).Format("2006-01-02")
	requests := []Request{}
	assets := map[string]Instrument{}
	order := []string{}
	for _, source := range []string{"dukascopy", "hyperliquid", freeCryptoAPISource} {
		ids := make([]string, 0, len(symbols[source]))
		for symbol := range symbols[source] {
			ids = append(ids, symbol)
		}
		sort.Strings(ids)
		if len(ids) == 0 {
			continue
		}
		request := Request{DataSource: source, Symbols: ids, Timeframe: "w1", From: from, To: cutoff, SyntheticSource: syntheticSource}
		if err := validateRequest(request, time.Now()); err != nil {
			return nil, nil, nil, err
		}
		if source == freeCryptoAPISource {
			for _, id := range ids {
				asset, err := readFreeCryptoAPIAsset(directory, id)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("verify FreeCryptoAPI asset %s: %w", id, err)
				}
				assets[id] = asset
			}
		}
		if source == "hyperliquid" {
			for _, id := range ids {
				asset, err := readHyperliquidAsset(directory, id)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("verify exact Hyperliquid market %s: %w", id, err)
				}
				assets[id] = asset
			}
		}
		requests = append(requests, request)
		order = append(order, source)
	}
	return requests, assets, order, nil
}

func (m *Manager) claimOvernightLocked(plan *overnightPlan) error {
	if m.overnight == nil {
		m.overnight = &overnightState{Runs: []overnightRun{}}
	}
	// Keep recent deduplication markers, including every folder used this night.
	oldest := plan.now.AddDate(0, 0, -14).Format("2006-01-02")
	retained := m.overnight.Runs[:0]
	for _, run := range m.overnight.Runs {
		if run.Night >= oldest {
			retained = append(retained, run)
		}
	}
	m.overnight.Runs = retained
	if len(retained) >= 512 {
		return errors.New("too many recent overnight folder/cutoff records; saved state preserved")
	}
	fingerprint := downloadFingerprint(m.jobs)
	run := overnightRun{Night: plan.night, Cutoff: plan.cutoff, Directory: plan.directory, Fingerprint: fingerprint, Status: "running", Attempts: 1, Started: plan.now.UnixMilli(), Total: len(m.jobs)}
	m.overnight.Runs = append(m.overnight.Runs, run)
	m.overnight.Owner = fingerprint
	m.overnightStatus = "running"
	m.overnightMessage = "Updating D1, then W1, for existing downloaded assets."
	return nil
}
func (m *Manager) retryOvernightLocked(run *overnightRun, now time.Time) {
	if m.downloadRuntimeNeededLocked(true) {
		m.overnightMessage = "The Dukascopy runtime is unavailable; existing overnight jobs and checkpoints are retained."
		return
	}
	before := append([]Job(nil), m.jobs...)
	old := *run
	if err := m.recoverDownloadQueueLocked(); err != nil {
		run.Attempts++
		run.RetryAt = now.Add(overnightRetryDelay).UnixMilli()
		m.overnightStatus = "failed"
		m.overnightMessage = "Recover overnight publication before retry: " + cleanMessage(err.Error())
		m.saveDownloadsLocked()
		return
	}
	for i := range m.jobs {
		if m.jobs[i].Status == "failed" {
			m.jobs[i].Status = "queued"
			m.jobs[i].Message = "Retrying overnight download from its saved checkpoint"
		}
	}
	run.Attempts++
	run.Status = "running"
	run.Started = now.UnixMilli()
	run.RetryAt = 0
	run.Finished = 0
	if !m.saveDownloadsLocked() {
		m.jobs = before
		*run = old
		return
	}
	if m.pendingLocked() {
		m.beginLocked()
	} else {
		m.finishOvernightLocked()
	}
}
func (m *Manager) suppressOvernightLocked() {
	if run := m.ownedOvernightLocked(); run != nil {
		now := m.overnightNowLocked()
		night, _, _, _ := overnightWindow(now)
		m.overnight.SuppressedNight = night
		run.Status = "cancelled"
		run.RetryAt = 0
		run.Finished = now.UnixMilli()
		m.overnightStatus = "cancelled"
		m.overnightMessage = overnightRunMessage(*run)
	}
}
func (m *Manager) finishOvernightLocked() {
	run := m.ownedOvernightLocked()
	if run == nil {
		return
	}
	now := m.overnightNowLocked()
	run.Completed, run.Failed = 0, 0
	pending := false
	for _, job := range m.jobs {
		switch job.Status {
		case "completed":
			run.Completed++
		case "failed":
			run.Failed++
		case "queued", "running":
			pending = true
		}
	}
	if run.Status != "cancelled" && run.Status != "disabled" {
		switch {
		case pending:
			run.Status = "paused"
		case run.Failed > 0:
			run.Status = "failed"
			run.RetryAt = now.Add(overnightRetryDelay).UnixMilli()
		default:
			run.Status = "completed"
			run.RetryAt = 0
		}
	}
	if !pending {
		run.Finished = now.UnixMilli()
	}
	m.overnightStatus = run.Status
	m.overnightMessage = overnightRunMessage(*run)
	m.saveDownloadsLocked()
	m.wakeOvernightLocked()
}

func validateOvernightState(state *overnightState, jobs []Job, directory string) error {
	if state == nil {
		return errors.New("version 3 queue requires overnight state")
	}
	if len(state.Runs) > 512 {
		return errors.New("too many overnight records")
	}
	date := func(value string) bool {
		parsed, err := time.Parse("2006-01-02", value)
		return err == nil && parsed.Year() >= 1900 && parsed.Year() <= 2200 && parsed.Format("2006-01-02") == value
	}
	if state.SuppressedNight != "" && !date(state.SuppressedNight) {
		return errors.New("invalid overnight cancellation date")
	}
	seen := map[string]bool{}
	owner := false
	for _, run := range state.Runs {
		key := run.Night + "\x00" + run.Cutoff + "\x00" + run.Directory
		fingerprint, err := hex.DecodeString(run.Fingerprint)
		if seen[key] || !date(run.Night) || !date(run.Cutoff) || !filepath.IsAbs(run.Directory) || filepath.Clean(run.Directory) != run.Directory || err != nil || len(fingerprint) != sha256.Size || run.Attempts < 1 || run.Attempts > overnightMaxAttempts || run.Total < 1 || run.Total > 40000 || run.Completed < 0 || run.Failed < 0 || run.Completed+run.Failed > run.Total || run.Started <= 0 || run.Finished < 0 || run.RetryAt < 0 {
			return errors.New("invalid saved overnight record")
		}
		if run.Started > time.Now().Add(time.Minute).UnixMilli() || run.Finished > time.Now().Add(time.Minute).UnixMilli() || run.Finished > 0 && run.Finished < run.Started || run.RetryAt > 0 && run.RetryAt < run.Started {
			return errors.New("invalid overnight record timestamps")
		}
		if run.Status == "completed" && (run.Completed != run.Total || run.Failed != 0 || run.Finished == 0) {
			return errors.New("invalid completed overnight record")
		}
		seen[key] = true
		switch run.Status {
		case "running", "paused", "completed", "failed", "cancelled", "disabled":
		default:
			return errors.New("invalid overnight status")
		}
		if run.Fingerprint == state.Owner {
			owner = run.Directory == directory && run.Fingerprint == downloadFingerprint(jobs) && run.Total == len(jobs)
			for _, job := range jobs {
				if job.To != run.Cutoff || (job.Timeframe != "d1" && job.Timeframe != "w1") {
					owner = false
				}
			}
		}
	}
	if state.Owner != "" && !owner {
		return errors.New("overnight owner does not match the saved download batch")
	}
	return nil
}
