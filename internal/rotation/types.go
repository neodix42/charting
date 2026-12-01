// Package rotation evaluates read-only one-holding momentum strategies. It has
// no market transport, persistence, UI or broker dependencies.
package rotation

import "cryptodesk/internal/domain"

const Day = int64(86400)
const MomentumDays = 90

type Asset struct {
	ID         string `json:"id"`
	Symbol     string `json:"symbol"`
	Exchange   string `json:"exchange"`
	Market     string `json:"market"`
	NativeID   string `json:"nativeId"`
	QuoteAsset string `json:"quoteAsset"`
}

// Calendar coverage is [From,To), expressed in UTC daily candle starts.
// Scheduled calendars explicitly enumerate each trading day; missing days are
// closures only inside verified coverage. Unknown coverage proves no absence.
type Calendar struct {
	Kind     string  `json:"kind"` // continuous, scheduled, unknown
	Verified bool    `json:"verified"`
	From     int64   `json:"from"`
	To       int64   `json:"to"`
	OpenDays []int64 `json:"openDays,omitempty"`
}

type FXClose struct {
	Time        int64   `json:"time"`
	USDPerQuote float64 `json:"usdPerQuote"`
}

type AssetInput struct {
	Asset    Asset
	Bars     []domain.Candle
	Calendar Calendar
	// Pending is a temporary retrieval/validation failure; ineligible denotes
	// a proven permanent exclusion, never an inferred missing listing date.
	DataStatus         string
	Reason             string
	FirstAvailableTime int64
	// Dated quote-to-USD rates. USD itself needs no conversion. No implicit
	// stablecoin parity is assumed. Conversion bars use the same daily starts.
	FX []FXClose
	// Retrieval diagnostics preserve exact failed sources/ranges when transport
	// validation prevented raw observations from reaching the pure engine.
	Issues []DataIssue
}

// DataIssue explains a prerequisite independently of recommendation generation.
// Dates are UTC D1 candle starts; AvailableAt is an absolute completion instant.
// A wait for a future close is distinct from missing or invalid provider data.
type DataIssue struct {
	Stage       string  `json:"stage"` // signal, execution, portfolio, stop
	Code        string  `json:"code"`
	AssetID     string  `json:"assetId,omitempty"`
	Dates       []int64 `json:"dates,omitempty"`
	FromTime    int64   `json:"fromTime,omitempty"`
	ToTime      int64   `json:"toTime,omitempty"`
	Count       int     `json:"count,omitempty"`
	AvailableAt int64   `json:"availableAt,omitempty"`
	Message     string  `json:"message"`
	Action      string  `json:"action"`
	Blocking    bool    `json:"blocking"`
}

type Config struct {
	Mode                string   `json:"mode"`           // latest (default), monthly
	CurrentHolding      string   `json:"currentHolding"` // CASH or exact selected ID
	PortfolioValue      float64  `json:"portfolioValue"`
	FeePercent          float64  `json:"feePercent"`
	TrailingStopPercent float64  `json:"trailingStopPercent"`
	HighWatermark       *float64 `json:"highWatermark,omitempty"`
	// PortfolioValue is a completed daily closing equity only when EquityTime
	// is explicitly supplied. WatermarkTime identifies the preceding closing
	// equity through which HighWatermark is known. This avoids inventing state.
	EquityTime        int64 `json:"equityTime,omitempty"`
	WatermarkTime     int64 `json:"watermarkTime,omitempty"`
	StopTriggeredTime int64 `json:"stopTriggeredTime,omitempty"`
	LastStopExitTime  int64 `json:"lastStopExitTime,omitempty"`
}

func DefaultConfig() Config {
	return Config{Mode: "latest", CurrentHolding: "CASH", PortfolioValue: 10000, FeePercent: 0.1, TrailingStopPercent: 30}
}

type Input struct {
	Now    int64
	Assets []AssetInput
	Config Config
}

type AssetMomentumResult struct {
	Asset             Asset       `json:"asset"`
	Rank              int         `json:"rank"`
	HistoricalPrice   *float64    `json:"historicalPrice"`
	LatestPrice       *float64    `json:"latestPrice"`
	Return90d         *float64    `json:"return90d"`
	StartTime         int64       `json:"startTime"`
	EndTime           int64       `json:"endTime"`
	ExecutionPrice    *float64    `json:"executionPrice"`
	ExecutionTime     int64       `json:"executionTime"`
	EstimatedUSDPrice *float64    `json:"estimatedUSDPrice"`
	Completeness      string      `json:"completeness"`
	Eligibility       string      `json:"eligibility"` // eligible, ineligible, pending
	Status            string      `json:"status"`
	NormalizedQuote   string      `json:"normalizedQuote"`
	ExpectedCloses    int         `json:"expectedCloses"`
	ValidCloses       int         `json:"validCloses"`
	Issues            []DataIssue `json:"issues"`
}

type Recommendation struct {
	Action            string   `json:"action"`
	Instrument        *Asset   `json:"instrument"`
	CurrentHolding    string   `json:"currentHolding"`
	AllocationPercent float64  `json:"allocationPercent"`
	Reason            string   `json:"reason"`
	Steps             []string `json:"steps"`
}

type PortfolioEstimate struct {
	Available         bool     `json:"available"`
	Reason            string   `json:"reason"`
	GrossSaleProceeds float64  `json:"grossSaleProceeds"`
	SellingFee        float64  `json:"sellingFee"`
	PurchaseBudget    float64  `json:"purchaseBudget"`
	BuyingFee         float64  `json:"buyingFee"`
	PurchasedUnits    float64  `json:"purchasedUnits"`
	RemainingCash     float64  `json:"remainingCash"`
	ValueAfterFees    float64  `json:"valueAfterFees"`
	PurchasePrice     *float64 `json:"purchasePrice"`
}

type StopResult struct {
	Evaluated       bool     `json:"evaluated"`
	Triggered       bool     `json:"triggered"`
	Reason          string   `json:"reason"`
	HighWatermark   *float64 `json:"highWatermark"`
	StopLevel       *float64 `json:"stopLevel"`
	EquityTime      int64    `json:"equityTime"`
	ExitTime        int64    `json:"exitTime"`
	ExitReady       bool     `json:"exitReady"`
	CashLockedUntil int64    `json:"cashLockedUntil"`
}

type Result struct {
	Mode                 string                `json:"mode"`
	AsOf                 int64                 `json:"asOf"`
	ReviewTime           int64                 `json:"reviewTime"`
	SignalStart          int64                 `json:"signalStart"`
	SignalEnd            int64                 `json:"signalEnd"`
	NextReviewTime       int64                 `json:"nextReviewTime"`
	ExecutionTime        int64                 `json:"executionTime"`
	ExecutionReady       bool                  `json:"executionReady"`
	MonthlyActionAllowed bool                  `json:"monthlyActionAllowed"`
	Assets               []AssetMomentumResult `json:"assets"`
	Recommendation       Recommendation        `json:"recommendation"`
	Portfolio            PortfolioEstimate     `json:"portfolio"`
	Stop                 StopResult            `json:"stop"`
	Warnings             []string              `json:"warnings"`
	SignalReady          bool                  `json:"signalReady"`
	ReadyAssets          int                   `json:"readyAssets"`
	PendingAssets        int                   `json:"pendingAssets"`
	IneligibleAssets     int                   `json:"ineligibleAssets"`
	Issues               []DataIssue           `json:"issues"`
}
