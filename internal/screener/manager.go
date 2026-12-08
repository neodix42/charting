package screener

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"cryptodesk/internal/exchange"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Request struct {
	SyntheticSource  string            `json:"syntheticSource,omitempty"`
	DataSource       string            `json:"dataSource,omitempty"`
	Symbols          []string          `json:"symbols"`
	Timeframe        string            `json:"timeframe"`
	From             string            `json:"from"`
	To               string            `json:"to"`
	Concurrency      int               `json:"concurrency,omitempty"`
	SourceSelections []SourceSelection `json:"sourceSelections,omitempty"`
}

type SourceSelection struct {
	DataSource string   `json:"dataSource"`
	Symbols    []string `json:"symbols"`
}

// One machine-local limit bounds Downloader, enrichment and manual refresh.
// Source requests inside each child remain serial and share provider pacing.
const MaxConcurrency = 20
const DefaultConcurrency = 5
const legacyMaxConcurrency = MaxConcurrency

type Job struct {
	SyntheticSource string  `json:"syntheticSource,omitempty"`
	DataSource      string  `json:"dataSource,omitempty"`
	NativeID        string  `json:"nativeId,omitempty"`
	Market          string  `json:"market,omitempty"`
	ID              string  `json:"id"`
	Symbol          string  `json:"symbol"`
	Timeframe       string  `json:"timeframe"`
	From            string  `json:"from"`
	To              string  `json:"to"`
	Status          string  `json:"status"`
	Progress        float64 `json:"progress"`
	Message         string  `json:"message"`
	OutputPath      string  `json:"outputPath,omitempty"`
	AsOf            int64   `json:"asOf,omitempty"`
}
type Info struct {
	Overnight         *OvernightInfo `json:"overnight"`
	Directory         string         `json:"directory"`
	RuntimeAvailable  bool           `json:"runtimeAvailable"`
	RuntimeError      string         `json:"runtimeError,omitempty"`
	Error             string         `json:"error,omitempty"`
	Jobs              []Job          `json:"jobs"`
	DownloadedSymbols []string       `json:"downloadedSymbols"`
	Concurrency       int            `json:"concurrency"`
	MaxConcurrency    int            `json:"maxConcurrency"`
	Active            bool           `json:"active"`
	DownloadsPaused   bool           `json:"downloadsPaused,omitempty"`
	SourceOrder       []string       `json:"sourceOrder,omitempty"`
	ActiveDataSource  string         `json:"activeDataSource,omitempty"`
}

// Manager uses bounded parallel workers and preserves selection order. Each
// child has a process group/tree, bounded logs and a private temporary directory.
// The supported WAF session cache is shared by the batch and retained in the local profile.
// Preferences belong to the local profile, never imported workspaces.
type Manager struct {
	overnightEnabled                  bool
	overnight                         *overnightState
	overnightStatus, overnightMessage string
	overnightNext                     int64
	overnightPlanning                 bool
	overnightCancel                   context.CancelFunc
	overnightWake                     chan struct{}
	overnightNow                      func() time.Time
	mu                                sync.Mutex
	freecryptoapiMu                   sync.Mutex
	freecryptoapiAdapter              exchange.Adapter
	hyperliquidMu                     sync.Mutex
	hyperliquidAdapter                exchange.Adapter
	hyperliquidCatalog                Catalog
	hyperliquidCatalogAt              time.Time
	wg                                sync.WaitGroup
	profile, directory                string
	runtime                           workerRuntime
	dukascopyHistory                  DukascopyHistoryProvider
	runtimeError, lastError           string
	jobs                              []Job
	sourceOrder                       []string
	activeDataSource                  string
	active, closed                    bool
	downloadsPaused                   bool
	cancel                            context.CancelFunc
	batchDone                         chan struct{}
	concurrency                       int
	batchDirectory                    string
	publication                       map[string]string
	stateError, viewError             string
	settingsError                     string
	invalidDownloads                  bool
	view                              ViewState
	enrichmentJobs                    []EnrichmentJob
	enrichmentRequest                 EnrichmentRequest
	enrichmentActive                  bool
	enrichmentActiveDataSource        string
	enrichmentCancel                  context.CancelFunc
	enrichmentDone                    chan struct{}
	refreshJobs                       []RefreshJob
	refreshActive                     bool
	refreshAsOf                       int64
	refreshCancel                     context.CancelFunc
	refreshDone                       chan struct{}
	analysis                          *analysisState
	liveActive                        bool
	liveCancel                        context.CancelFunc
	// Saved rule/evidence writes wake the single active Live Alerts scheduler.
	savedConditionsChanged  chan struct{}
	savedConditionsRevision uint64
	savedConditionsCache    *savedConditionsSnapshot
}

func New(profile string) *Manager {
	return newManager(profile, discoverRuntime)
}
func NewWithDukascopyHistory(profile string, provider DukascopyHistoryProvider) *Manager {
	return newManagerWithDukascopyHistory(profile, discoverRuntime, provider)
}
func newManager(profile string, discover func() (workerRuntime, error)) *Manager {
	return newManagerWithDukascopyHistory(profile, discover, nil)
}
func NewWithProviders(profile string, provider DukascopyHistoryProvider, free exchange.Adapter) *Manager {
	return newManagerWithProviders(profile, discoverRuntime, provider, free)
}
func newManagerWithDukascopyHistory(profile string, discover func() (workerRuntime, error), provider DukascopyHistoryProvider) *Manager {
	return newManagerWithProviders(profile, discover, provider, nil)
}
func newManagerWithProviders(profile string, discover func() (workerRuntime, error), provider DukascopyHistoryProvider, free exchange.Adapter) *Manager {
	absolute, err := filepath.Abs(profile)
	if err == nil {
		profile = absolute
	}
	m := &Manager{overnightEnabled: true, profile: profile, directory: filepath.Join(profile, "screener"), jobs: []Job{}, concurrency: DefaultConcurrency, savedConditionsChanged: make(chan struct{}, 1), dukascopyHistory: provider, freecryptoapiAdapter: free}
	if err := m.loadPreferences(); err != nil {
		m.settingsError = "Load screener settings (original state preserved): " + err.Error()
	}
	if err := m.loadView(); err != nil {
		m.viewError = "Restore Screener selection: " + err.Error()
	}
	if err := recoverHistoryPublications(m.directory); err != nil {
		m.lastError = "Recover Screener history: " + err.Error()
	}
	if err := m.loadDownloads(); err != nil {
		m.stateError, m.invalidDownloads = "Restore download queue: "+err.Error(), true
	}
	m.runtime, err = discover()
	if err != nil {
		m.runtimeError = err.Error()
	}
	if !m.invalidDownloads && len(m.jobs) > 0 {
		m.mu.Lock()
		if run := m.ownedOvernightLocked(); run != nil {
			if !m.overnightEnabled || m.settingsError != "" {
				m.cancelLocked()
				run.Status = "disabled"
			} else if !m.pendingLocked() && (run.Status == "running" || run.Status == "paused") {
				m.finishOvernightLocked()
			}
		}
		if m.saveDownloadsLocked() {
			for _, job := range m.jobs {
				if job.Status == "completed" || job.Status == "cancelled" {
					m.cleanupJobAt(m.batchDirectory, job)
				}
			}
			if !m.downloadRuntimeNeededLocked(false) && m.pendingLocked() {
				m.beginLocked()
			}
		}
		m.mu.Unlock()
	}
	return m
}

// Called with m.mu held, after a successful atomic saved-condition write.
// Coalescing updates avoids blocking rule persistence on a provider request.
func (m *Manager) notifySavedConditionsChangedLocked() {
	m.savedConditionsRevision++
	select {
	case m.savedConditionsChanged <- struct{}{}:
	default:
	}
}

func (m *Manager) infoLocked() Info {
	jobs := make([]Job, len(m.jobs))
	copy(jobs, m.jobs)
	symbols, err := downloadedSymbols(m.directory)
	fileError := ""
	if err != nil {
		fileError = err.Error()
	}
	return Info{Overnight: m.overnightInfoLocked(), Directory: m.directory, RuntimeAvailable: m.runtimeError == "", RuntimeError: m.runtimeError, Error: strings.TrimSpace(strings.Join([]string{m.lastError, m.stateError, m.viewError, m.settingsError, fileError}, " ")), Jobs: jobs, DownloadedSymbols: symbols, Concurrency: m.concurrency, MaxConcurrency: MaxConcurrency, Active: m.active || m.downloadsPaused, DownloadsPaused: m.downloadsPaused, SourceOrder: append([]string(nil), m.sourceOrder...), ActiveDataSource: m.activeDataSource}
}
func (m *Manager) Info() Info { m.mu.Lock(); defer m.mu.Unlock(); return m.infoLocked() }

func normalizeDirectory(directory string) (string, error) {
	directory = strings.TrimSpace(directory)
	if directory == "" || strings.ContainsRune(directory, 0) || !filepath.IsAbs(directory) {
		return "", errors.New("screener directory must be an absolute folder path")
	}
	return filepath.Clean(directory), nil
}

func (m *Manager) ConfigureDirectory(directory string) (Info, error) {
	if strings.TrimSpace(directory) == "" {
		directory = filepath.Join(m.profile, "screener")
	}
	directory, err := normalizeDirectory(directory)
	if err != nil {
		return m.Info(), err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return m.infoLocked(), errors.New("screener is closed")
	}
	if m.settingsError != "" {
		return m.infoLocked(), errors.New(m.settingsError)
	}
	if m.liveActive {
		return m.infoLocked(), errors.New("finish the Live Alerts check before changing the Screener folder")
	}
	if m.active || m.pendingLocked() {
		return m.infoLocked(), errors.New("cancel or finish the current downloads before changing their folder")
	}
	if m.enrichmentActive {
		return m.infoLocked(), errors.New("cancel or finish enrichment before changing the Screener folder")
	}
	if m.refreshActive {
		return m.infoLocked(), errors.New("cancel or finish the data refresh before changing the Screener folder")
	}
	if m.analysisActiveLocked() {
		return m.infoLocked(), errors.New("cancel or finish analysis before changing the Screener folder")
	}
	if err = checkDirectory(directory); err != nil {
		return m.infoLocked(), err
	}
	if err = recoverHistoryPublications(directory); err != nil {
		return m.infoLocked(), err
	}
	if err = m.savePreferences(directory, m.concurrency); err != nil {
		return m.infoLocked(), fmt.Errorf("save screener settings: %w", err)
	}
	if directory != m.directory {
		m.cleanupAnalysisLocked()
		m.enrichmentJobs, m.enrichmentRequest = nil, EnrichmentRequest{}
		m.enrichmentActiveDataSource = ""
		m.refreshJobs = nil
	}
	m.directory, m.lastError = directory, ""
	return m.infoLocked(), nil
}

// ConfigureConcurrency changes only the authoritative local preference. UI
// drafts, legacy requests and saved queue metadata cannot overwrite it.
func (m *Manager) ConfigureConcurrency(concurrency int) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if concurrency < 1 || concurrency > MaxConcurrency {
		return m.infoLocked(), errors.New("Screener parallel workers must be between 1 and 20")
	}
	if m.closed {
		return m.infoLocked(), errors.New("screener is closed")
	}
	if m.settingsError != "" {
		return m.infoLocked(), errors.New(m.settingsError)
	}
	if m.active || m.pendingLocked() || m.enrichmentActive || m.refreshActive || m.liveActive || m.analysisActiveLocked() {
		return m.infoLocked(), errors.New("finish or cancel downloads, enrichment, refresh, Live Alerts and Analysis before changing Screener parallel workers")
	}
	if err := m.savePreferences(m.directory, concurrency); err != nil {
		return m.infoLocked(), fmt.Errorf("save Screener parallel workers: %w", err)
	}
	m.concurrency, m.lastError = concurrency, ""
	return m.infoLocked(), nil
}

func checkDirectory(directory string) error {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return fmt.Errorf("create screener folder: %w", err)
	}
	f, err := os.CreateTemp(directory, ".cryptodesk-write-check-*")
	if err != nil {
		return fmt.Errorf("screener folder is not writable: %w", err)
	}
	name := f.Name()
	err = f.Close()
	removeErr := os.Remove(name)
	return errors.Join(err, removeErr)
}

func validateRequest(request Request, now time.Time) error {
	if !validSyntheticSource(request.SyntheticSource) {
		return errors.New("synthetic source must be h1-close or ticks")
	}
	if request.DataSource == "all" {
		_, err := allSourceRequests(request, now)
		return err
	}
	if len(request.SourceSelections) != 0 {
		return errors.New("source selections require All data sources")
	}
	if request.Concurrency < 0 || request.Concurrency > legacyMaxConcurrency {
		return errors.New("invalid legacy download concurrency; use a value between 0 and 20")
	}
	if normalizeDataSource(request.DataSource) == freeCryptoAPISource {
		return validateFreeCryptoAPIRequest(request, now)
	}
	if normalizeDataSource(request.DataSource) == "hyperliquid" {
		return validateHyperliquidRequest(request, now)
	}
	if normalizeDataSource(request.DataSource) != "dukascopy" {
		return errors.New("unsupported download data source")
	}
	catalog := loadCatalog()
	known := make(map[string]bool)
	for _, group := range catalog.Groups {
		for _, instrument := range group.Instruments {
			known[instrument.ID] = true
		}
	}
	if len(request.Symbols) == 0 || len(request.Symbols) > len(known) {
		return errors.New("select at least one supported instrument")
	}
	selected := make(map[string]bool)
	for _, symbol := range request.Symbols {
		if !known[symbol] {
			return fmt.Errorf("unsupported Dukascopy instrument %q", symbol)
		}
		if selected[symbol] {
			return fmt.Errorf("duplicate Dukascopy instrument %q", symbol)
		}
		if calculatedSynthetic(symbol) && request.Timeframe != "d1" && request.Timeframe != "w1" {
			return errors.New("calculated synthetic instruments support only D1 and W1")
		}
		selected[symbol] = true
	}
	supported := false
	for _, timeframe := range catalog.Timeframes {
		if request.Timeframe == timeframe {
			supported = true
			break
		}
	}
	if !supported {
		return fmt.Errorf("unsupported Dukascopy timeframe %q", request.Timeframe)
	}
	from, err := time.Parse("2006-01-02", request.From)
	if err != nil || from.Format("2006-01-02") != request.From {
		return errors.New("from must be a valid UTC date in YYYY-MM-DD format")
	}
	to, err := time.Parse("2006-01-02", request.To)
	if err != nil || to.Format("2006-01-02") != request.To {
		return errors.New("to must be a valid UTC date in YYYY-MM-DD format")
	}
	tomorrow := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	if from.Year() < 1900 || !from.Before(to) || to.After(tomorrow) {
		return errors.New("date range must start in 1900 or later, end after its start, and not extend beyond tomorrow UTC; to is exclusive")
	}
	return nil
}

func (m *Manager) Start(request Request) (Info, error) {
	return m.start(request, false)
}

// StartWithDailyCompanion uses the normal incremental download pipeline while
// including a real D1 source for a selected H1 or W1 history.
func (m *Manager) StartWithDailyCompanion(request Request) (Info, error) {
	if request.Timeframe != "h1" && request.Timeframe != "d1" && request.Timeframe != "w1" {
		return m.Info(), errors.New("daily companion downloads require H1, D1 or W1 candles")
	}
	return m.start(request, true)
}

func (m *Manager) start(request Request, dailyCompanion bool) (Info, error) {
	request.DataSource = normalizeDataSource(request.DataSource)
	if request.DataSource == "all" {
		if dailyCompanion {
			return m.Info(), errors.New("All data sources does not support daily-companion requests")
		}
		return m.startAllSources(request)
	}
	request.Symbols = append([]string(nil), request.Symbols...)
	if err := validateRequest(request, time.Now()); err != nil {
		return m.Info(), err
	}
	var assets map[string]Instrument
	if request.DataSource == "hyperliquid" || request.DataSource == freeCryptoAPISource {
		catalog, err := m.CatalogForSource(context.Background(), request.DataSource)
		if err != nil {
			return m.Info(), err
		}
		assets = map[string]Instrument{}
		for _, g := range catalog.Groups {
			for _, item := range g.Instruments {
				assets[item.ID] = item
			}
		}
		for _, id := range request.Symbols {
			if _, ok := assets[id]; !ok {
				return m.Info(), fmt.Errorf("unsupported Hyperliquid instrument %q", id)
			}
		}
	}
	return m.commitDownloadBatch([]Request{request}, assets, nil, dailyCompanion)
}

func (m *Manager) commitDownloadBatch(requests []Request, assets map[string]Instrument, sourceOrder []string, dailyCompanion bool) (Info, error) {
	return m.commitDownloadBatchOwned(requests, assets, sourceOrder, dailyCompanion, nil)
}

func (m *Manager) commitDownloadBatchOwned(requests []Request, assets map[string]Instrument, sourceOrder []string, dailyCompanion bool, overnight *overnightPlan) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if overnight != nil {
		if !m.overnightEnabled || m.directory != overnight.directory || m.view.SyntheticSource != overnight.syntheticSource || downloadFingerprint(m.jobs) != overnight.previousFingerprint || overnight.ctx != nil && overnight.ctx.Err() != nil {
			return m.infoLocked(), errors.New("overnight plan changed before queue commit; existing work is preserved")
		}
		if message := m.overnightBusyLocked(); message != "" {
			return m.infoLocked(), errors.New(message)
		}
		if m.overnight != nil && m.overnight.SuppressedNight == overnight.night {
			return m.infoLocked(), errors.New("overnight downloads were cancelled for this night")
		}
	}
	if m.closed {
		return m.infoLocked(), errors.New("screener is closed")
	}
	if m.liveActive {
		return m.infoLocked(), errors.New("finish the Live Alerts check before starting downloads")
	}
	if m.active {
		return m.infoLocked(), errors.New("a screener download batch is already running")
	}
	if m.refreshActive {
		return m.infoLocked(), errors.New("finish or cancel the data refresh before starting downloads")
	}
	if m.enrichmentActive || m.analysisActiveLocked() {
		return m.infoLocked(), errors.New("finish or cancel enrichment and Analysis before updating downloaded files")
	}
	if m.invalidDownloads || m.pendingLocked() {
		return m.infoLocked(), errors.New("resume or cancel the saved download queue before starting another batch: " + m.stateError)
	}
	for _, request := range requests {
		if m.runtimeError != "" && request.DataSource == "dukascopy" {
			return m.infoLocked(), errors.New(m.runtimeError)
		}
	}
	if err := checkDirectory(m.directory); err != nil {
		return m.infoLocked(), err
	}
	if err := recoverHistoryPublications(m.directory); err != nil {
		return m.infoLocked(), err
	}
	jobs := []Job{}
	asOf := time.Now().UnixMilli()
	if overnight != nil {
		asOf = overnight.now.UnixMilli()
	}
	for _, request := range requests {
		periods := []string{request.Timeframe}
		if request.Timeframe == "w1" || (dailyCompanion && request.Timeframe == "h1") {
			periods = []string{"d1", request.Timeframe}
		}
		for _, period := range periods {
			for _, symbol := range request.Symbols {
				var id [16]byte
				if _, err := rand.Read(id[:]); err != nil {
					return m.infoLocked(), err
				}
				if request.DataSource == freeCryptoAPISource {
					if err := writeFreeCryptoAPIAsset(m.directory, assets[symbol]); err != nil {
						return m.infoLocked(), err
					}
				}
				if request.DataSource == "hyperliquid" {
					if err := writeHyperliquidAsset(m.directory, assets[symbol]); err != nil {
						return m.infoLocked(), err
					}
				}
				mode := ""
				if _, family := SyntheticDefinitionFor(symbol); request.DataSource == "dukascopy" && family && (period == "d1" || period == "w1") {
					mode = effectiveSyntheticSource(request.SyntheticSource)
				}
				jobs = append(jobs, Job{SyntheticSource: mode, DataSource: request.DataSource, NativeID: assets[symbol].NativeID, Market: assets[symbol].Market, ID: hex.EncodeToString(id[:]), Symbol: symbol, Timeframe: period, From: request.From, To: request.To, AsOf: asOf, Status: "queued", Message: "Waiting for download"})
			}
		}
	}
	if len(jobs) > 40000 {
		return m.infoLocked(), errors.New("combined download queue exceeds 40000 jobs")
	}
	oldJobs, oldDirectory, oldPublication, oldOrder := m.jobs, m.batchDirectory, m.publication, m.sourceOrder
	oldOvernight := copyOvernight(m.overnight)
	m.jobs, m.batchDirectory, m.publication = jobs, m.directory, map[string]string{}
	m.sourceOrder = append([]string(nil), sourceOrder...)
	if overnight != nil {
		if err := m.claimOvernightLocked(overnight); err != nil {
			m.jobs, m.batchDirectory, m.publication, m.sourceOrder, m.overnight = oldJobs, oldDirectory, oldPublication, oldOrder, oldOvernight
			return m.infoLocked(), err
		}
	} else if m.overnight != nil {
		m.overnight.Owner = ""
	}
	if !m.saveDownloadsLocked() {
		m.jobs, m.batchDirectory, m.publication = oldJobs, oldDirectory, oldPublication
		m.sourceOrder, m.overnight = oldOrder, oldOvernight
		return m.infoLocked(), errors.New(m.stateError)
	}
	// A replacement batch discards only this application's old failed scratch
	// files, after its new queue has committed. Completed CSVs are separate links.
	for _, old := range oldJobs {
		m.cleanupJobAt(oldDirectory, old)
	}
	m.beginLocked()
	return m.infoLocked(), nil
}

func (m *Manager) cancelLocked() {
	m.suppressOvernightLocked()
	m.downloadsPaused = false
	if m.cancel != nil {
		m.cancel()
	}
	for i := range m.jobs {
		if m.jobs[i].Status == "queued" || m.jobs[i].Status == "running" || m.jobs[i].Status == "failed" {
			m.jobs[i].Status, m.jobs[i].Message = "cancelled", "Download cancelled"
		}
	}
}
func (m *Manager) Cancel() Info {
	m.mu.Lock()
	m.cancelLocked()
	m.saveDownloadsLocked()
	done := m.batchDone
	m.mu.Unlock()
	if done != nil {
		<-done
	}
	m.mu.Lock()
	if m.saveDownloadsLocked() {
		for _, job := range m.jobs {
			if job.Status == "cancelled" {
				m.cleanupJobAt(m.batchDirectory, job)
			}
		}
	}
	m.mu.Unlock()
	return m.Info()
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	if m.overnightCancel != nil {
		m.overnightCancel()
	}
	if m.liveCancel != nil {
		m.liveCancel()
	}
	if m.refreshCancel != nil {
		m.refreshCancel()
	}
	if m.analysis != nil && m.analysis.cancel != nil {
		m.analysis.cancel()
	}
	if m.enrichmentCancel != nil {
		m.enrichmentCancel()
	}
	if m.cancel != nil {
		m.cancel()
	}
	for i := range m.jobs {
		if m.jobs[i].Status == "running" || m.jobs[i].Status == "queued" {
			m.jobs[i].Status, m.jobs[i].Message = "queued", "Paused; resumes when CryptoDesk starts"
		}
	}
	m.saveDownloadsLocked()
	m.mu.Unlock()
	m.wg.Wait()
	m.mu.Lock()
	m.cleanupAnalysisLocked()
	m.saveDownloadsLocked()
	m.mu.Unlock()
}

func (m *Manager) run(ctx context.Context, directory string, done chan struct{}, workers int) {
	defer m.wg.Done()
	defer func() {
		m.mu.Lock()
		m.active, m.cancel, m.activeDataSource = false, nil, ""
		m.finishOvernightLocked()
		close(done)
		m.mu.Unlock()
	}()
	m.mu.Lock()
	order := append([]string(nil), m.sourceOrder...)
	if len(order) == 0 && len(m.jobs) > 0 {
		order = []string{normalizeDataSource(m.jobs[0].DataSource)}
	}
	m.mu.Unlock()
	for _, source := range order {
		m.mu.Lock()
		pending := false
		for _, job := range m.jobs {
			pending = pending || normalizeDataSource(job.DataSource) == source && job.Status == "queued"
		}
		if ctx.Err() != nil {
			m.mu.Unlock()
			return
		}
		if pending {
			m.activeDataSource = source
		}
		m.mu.Unlock()
		if !pending {
			continue
		}
		if source == freeCryptoAPISource {
			m.runFreeCryptoAPIDownloads(ctx, directory, workers)
		} else if source == "hyperliquid" {
			m.runHyperliquidDownloads(ctx, directory, workers)
		} else {
			m.runDukascopyDownloads(ctx, directory, workers)
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (m *Manager) runDukascopyDownloads(ctx context.Context, directory string, workers int) {
	ctx, cleanup, err := withProviderSessionWithHistory(ctx, m.profile, m.dukascopyHistory)
	if err != nil {
		m.mu.Lock()
		for i := range m.jobs {
			if m.jobs[i].Status == "queued" && normalizeDataSource(m.jobs[i].DataSource) == "dukascopy" {
				m.jobs[i].Status, m.jobs[i].Message = "failed", "Prepare Dukascopy session: "+cleanMessage(err.Error())
			}
		}
		m.saveDownloadsLocked()
		m.mu.Unlock()
		return
	}
	defer cleanup()
	// Each child retains one internal source request at a time. The configured
	// number of independent symbol jobs shares a single provider limiter.
	workers = min(workers, MaxConcurrency)
	sourceBatchSize := 1
	// Weekly aggregation runs only after all retained daily prerequisites finish.
	// Both phases are durable queue jobs, so restart never mistakes a daily
	// publication for a completed weekly conversion.
	for _, weekly := range []bool{false, true} {
		next := 0
		var pool sync.WaitGroup
		pool.Add(workers)
		for range workers {
			go func() {
				defer pool.Done()
				for {
					m.mu.Lock()
					if next >= len(m.jobs) || ctx.Err() != nil {
						m.mu.Unlock()
						return
					}
					i := next
					next++
					if normalizeDataSource(m.jobs[i].DataSource) != "dukascopy" || m.jobs[i].Status != "queued" || (m.jobs[i].Timeframe == "w1") != weekly {
						m.mu.Unlock()
						continue
					}
					if weekly {
						ready := false
						for _, daily := range m.jobs {
							if normalizeDataSource(daily.DataSource) == "dukascopy" && daily.Symbol == m.jobs[i].Symbol && daily.Timeframe == "d1" && daily.Status == "completed" {
								ready = true
							}
						}
						if !ready {
							m.jobs[i].Status, m.jobs[i].Message = "failed", "Daily prerequisite did not complete; retry downloads before converting to w1"
							m.saveDownloadsLocked()
							m.mu.Unlock()
							continue
						}
					}
					m.jobs[i].Status, m.jobs[i].Message = "running", "Starting Dukascopy downloader"
					job := m.jobs[i]
					m.mu.Unlock()
					output, message, err := m.download(ctx, i, job, directory, sourceBatchSize)
					m.mu.Lock()
					if m.jobs[i].Status == "completed" {
						// Publication already committed atomically with its completed status.
					} else if ctx.Err() != nil {
						if m.jobs[i].Status != "cancelled" {
							m.jobs[i].Status, m.jobs[i].Message = "queued", "Paused; resumes from its saved checkpoint"
						}
					} else if err != nil {
						m.jobs[i].Status, m.jobs[i].Message = "failed", cleanMessage(err.Error())
					} else {
						m.jobs[i].Status, m.jobs[i].Progress, m.jobs[i].Message, m.jobs[i].OutputPath = "completed", 100, message, output
					}
					saved := m.saveDownloadsLocked()
					terminal := m.jobs[i].Status == "completed" || m.jobs[i].Status == "cancelled"
					if m.jobs[i].Status == "failed" {
						terminal = !retainedDownloadWork(m.jobDirectory(job))
					}
					m.mu.Unlock()
					if saved && terminal {
						m.cleanupJobAt(directory, job)
					}
				}
			}()
		}
		pool.Wait()
	}
}

type workerEvent struct {
	providerEvent
	Type           string              `json:"type"`
	Progress       float64             `json:"progress"`
	Message        string              `json:"message"`
	Rows           int64               `json:"rows"`
	FirstTimestamp int64               `json:"firstTimestamp"`
	LastTimestamp  int64               `json:"lastTimestamp"`
	Checksum       string              `json:"checksum"`
	CheckedThrough int64               `json:"checkedThrough"`
	Coverage       []dataRange         `json:"coverage"`
	Recipes        []EnrichmentRequest `json:"recipes"`
	NoChange       bool                `json:"noChange"`
	Provenance     *DataProvenance     `json:"provenance,omitempty"`
}

func (m *Manager) download(ctx context.Context, index int, job Job, directory string, sourceBatchSize int) (string, string, error) {
	// Each worker has private WAF/session files. Removing this exclusively-owned
	// directory also cleans atomic token-cache scratch files after cancellation.
	jobDirectory, err := m.prepareJob(job)
	if err != nil {
		return "", "", err
	}
	plan, originals, err := prepareDownloadPlan(job, directory, jobDirectory)
	if err != nil {
		return "", "", err
	}
	dailyPlanFile := ""
	if job.Timeframe == "w1" {
		var dailyOriginals map[string]os.FileInfo
		dailyPlanFile, dailyOriginals, err = prepareWeeklyDailyPlan(job, directory, jobDirectory)
		if err != nil {
			return "", "", err
		}
		for filename, info := range dailyOriginals {
			originals[filename] = info
		}
	}
	partial := filepath.Join(jobDirectory, "data.part")
	if info, e := os.Lstat(partial); e == nil && !info.Mode().IsRegular() {
		return "", "", errors.New("saved download partial must be a regular file")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return "", "", e
	}
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return "", "", err
	}
	if err = f.Close(); err != nil {
		return "", "", err
	}
	// JSON tags in this internal protocol are lowercase; no shell ever interprets
	// symbols, dates, executable paths or destination directories.
	input, _ := json.Marshal(struct {
		SyntheticSource  string           `json:"syntheticSource,omitempty"`
		Symbol           string           `json:"symbol"`
		Timeframe        string           `json:"timeframe"`
		From             string           `json:"from"`
		To               string           `json:"to"`
		Output           string           `json:"output"`
		SourceBatchSize  int              `json:"sourceBatchSize"`
		Resume           bool             `json:"resume"`
		OwnerPipe        bool             `json:"ownerPipe"`
		PlanFile         string           `json:"planFile,omitempty"`
		DailyPlanFile    string           `json:"dailyPlanFile,omitempty"`
		AsOf             int64            `json:"asOf"`
		ProviderSession  *providerSession `json:"providerSession,omitempty"`
		HistoryDirectory string           `json:"historyDirectory"`
	}{effectiveSyntheticSource(job.SyntheticSource), job.Symbol, job.Timeframe, job.From, job.To, partial, sourceBatchSize, true, true, plan.workerFile(jobDirectory), dailyPlanFile, plan.AsOf, sessionFromContext(ctx), directory})
	cmd := exec.CommandContext(ctx, m.runtime.node, m.runtime.worker)
	cmd.Dir = filepath.Dir(m.runtime.worker)
	owner, err := cmd.StdinPipe()
	if err != nil {
		return "", "", err
	}
	defer owner.Close()
	cmd.WaitDelay = 2 * time.Second
	configureProcess(cmd)
	var stderr tailBuffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	if err = cmd.Start(); err != nil {
		return "", "", fmt.Errorf("start downloader: %w", err)
	}
	if _, err = owner.Write(append(input, '\n')); err != nil {
		_ = cmd.Cancel()
		_ = cmd.Wait()
		return "", "", err
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	var done bool
	var result workerEvent
	var finalMessage, workerError string
	progressMessage, waitMessage := "Starting Dukascopy downloader", ""
	replies := newProviderReplies(ctx, owner, func(message string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		waitMessage = message
		if m.jobs[index].Status == "running" {
			m.jobs[index].Message = providerProgressMessage(progressMessage, waitMessage)
		}
	})
	defer replies.close()
	for scanner.Scan() {
		var event workerEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			workerError = "Downloader returned invalid progress data"
			_ = cmd.Cancel()
			break
		}
		switch event.Type {
		case "provider-request":
			if err := replies.handle(event.providerEvent); err != nil {
				workerError = err.Error()
				_ = cmd.Cancel()
			}
		case "progress":
			if math.IsNaN(event.Progress) || math.IsInf(event.Progress, 0) || event.Progress < 0 || event.Progress > 100 {
				continue
			}
			m.mu.Lock()
			if m.jobs[index].Status == "running" {
				m.jobs[index].Progress = math.Max(m.jobs[index].Progress, math.Min(event.Progress, 99))
				progressMessage = cleanMessage(event.Message)
				m.jobs[index].Message = providerProgressMessage(progressMessage, waitMessage)
			}
			m.mu.Unlock()
		case "done":
			done, finalMessage = event.Rows > 0, cleanMessage(event.Message)
			result = event
		case "error":
			workerError = cleanMessage(event.Message)
			_ = cmd.Cancel()
		default:
			workerError = "Downloader returned an unknown progress event"
			_ = cmd.Cancel()
		}
	}
	if scanErr := scanner.Err(); scanErr != nil {
		workerError = "Read downloader progress: " + scanErr.Error()
		_ = cmd.Cancel()
	}
	err = cmd.Wait()
	if sourceErr := checkSDKHistoryContext(ctx); sourceErr != nil {
		return "", "", sourceErr
	}
	if workerError != "" {
		return "", "", errors.New(workerError)
	}
	if err != nil {
		detail := cleanMessage(stderr.String())
		if detail != "" {
			return "", "", fmt.Errorf("downloader failed: %s", detail)
		}
		return "", "", fmt.Errorf("downloader failed: %w", err)
	}
	if !done {
		return "", "", errors.New("downloader exited without confirming any downloaded rows")
	}
	if err := validateSyntheticDataset(job.Symbol, job.Timeframe, result.Provenance); err != nil {
		return "", "", err
	}
	if result.Provenance != nil && result.Checksum == "" {
		return "", "", errors.New("synthetic dataset provenance lacks a content checksum")
	}
	if len(plan.Inputs) > 0 {
		return m.publishExtendedDownload(ctx, index, job, directory, jobDirectory, partial, plan, originals, result)
	}
	if st, err := os.Stat(partial); err != nil || st.Size() == 0 {
		return "", "", errors.New("downloader produced an empty file")
	}
	// Holding the lock makes publication and completion indivisible with Cancel.
	m.mu.Lock()
	defer m.mu.Unlock()
	if sourceErr := checkSDKHistoryContext(ctx); sourceErr != nil {
		return "", "", sourceErr
	}
	for filename, original := range originals {
		if err := unchangedFile(filename, original); err != nil {
			return "", "", err
		}
	}
	name := fmt.Sprintf("%s-%s-%s-%s.csv", job.Symbol, job.Timeframe, job.From, job.To)
	if job.Timeframe == "w1" {
		name, err = canonicalHistoryName(job.Symbol, job.Timeframe, job.From, job.To, nil, fileMetadata{FirstTimestamp: result.FirstTimestamp, LastTimestamp: result.LastTimestamp}, directory)
		if err != nil {
			return "", "", err
		}
	}
	// A source introduced after the plan was frozen must not cause a second
	// history. Retry the request with a new plan instead of inventing a suffix.
	names, err := csvNames(directory)
	if err != nil {
		return "", "", err
	}
	for _, existing := range names {
		match := parseDownloadFilename(directory, existing)
		if match != nil && match[1] == job.Symbol && match[2] == job.Timeframe {
			return "", "", errors.New("another history appeared while downloading; retry to merge its data")
		}
	}
	output := filepath.Join(directory, name)
	if sourceErr := checkSDKHistoryContext(ctx); sourceErr != nil {
		return "", "", sourceErr
	}
	m.publication[job.ID] = name
	if !m.saveDownloadsLocked() {
		return "", "", errors.New(m.stateError)
	}
	if err = os.Link(partial, output); err != nil {
		return "", "", fmt.Errorf("publish downloaded CSV without overwriting existing data: %w", err)
	}
	if result.Checksum != "" {
		if metadataErr := writeDownloadedMetadata(directory, name, partial, result); metadataErr != nil {
			finalMessage += "; coverage metadata was not saved: " + cleanMessage(metadataErr.Error())
		}
	}
	m.jobs[index].Status, m.jobs[index].Progress, m.jobs[index].Message, m.jobs[index].OutputPath = "completed", 100, finalMessage, output
	m.saveDownloadsLocked()
	return output, finalMessage, nil
}

type tailBuffer struct{ data []byte }

func (b *tailBuffer) Write(data []byte) (int, error) {
	n := len(data)
	if len(data) > 4096 {
		data = data[len(data)-4096:]
	}
	b.data = append(b.data, data...)
	if len(b.data) > 4096 {
		b.data = b.data[len(b.data)-4096:]
	}
	return n, nil
}
func (b *tailBuffer) String() string { return string(b.data) }
func cleanMessage(message string) string {
	message = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, message)
	runes := []rune(strings.TrimSpace(message))
	if len(runes) > 1000 {
		runes = runes[:1000]
	}
	return string(runes)
}

func (m *Manager) loadPreferences() error {
	data, err := os.ReadFile(filepath.Join(m.profile, "screener.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) > 16384 {
		return errors.New("screener settings are too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var prefs struct {
		Directory          string          `json:"directory"`
		Concurrency        json.RawMessage `json:"concurrency"`
		OvernightDownloads json.RawMessage `json:"overnightDownloads"`
	}
	if err = decoder.Decode(&prefs); err != nil {
		return err
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing screener settings")
	}
	directory, err := normalizeDirectory(prefs.Directory)
	if err != nil {
		return err
	}
	concurrency := DefaultConcurrency
	if len(prefs.Concurrency) > 0 {
		var saved *int
		if err = json.Unmarshal(prefs.Concurrency, &saved); err != nil || saved == nil || *saved < 1 || *saved > MaxConcurrency {
			return errors.New("saved Screener parallel workers must be an integer between 1 and 20")
		}
		concurrency = *saved
	}
	if len(prefs.OvernightDownloads) > 0 {
		var enabled *bool
		if err := json.Unmarshal(prefs.OvernightDownloads, &enabled); err != nil || enabled == nil {
			return errors.New("saved overnight downloads preference must be boolean")
		}
		m.overnightEnabled = *enabled
	}
	m.directory, m.concurrency = directory, concurrency
	return nil
}
func (m *Manager) savePreferences(directory string, concurrency int) error {
	if err := os.MkdirAll(m.profile, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Directory          string `json:"directory"`
		Concurrency        int    `json:"concurrency"`
		OvernightDownloads bool   `json:"overnightDownloads"`
	}{directory, concurrency, m.overnightEnabled})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(m.profile, ".screener-settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(m.profile, "screener.json")); err != nil {
		return err
	}
	if parent, err := os.Open(m.profile); err == nil {
		_ = parent.Sync()
		_ = parent.Close()
	}
	return nil
}
