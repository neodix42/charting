import type {TradeHistoryBackend} from './workspace/tradeHistory';
import type {ScreenerAnalysisBackend} from './workspace/screenerAnalysis';
import type {ScreenerLiveAlertsBackend} from './workspace/screenerLiveAlerts';
import type {PredictionsBackend} from './workspace/predictions';
import type {ComparisonBackend} from './workspace/comparison';
import type {PortableWorkspaceBackend} from './workspace/portableWorkspace';
import type {ThemeName} from './workspace/themes';

export type Exchange = 'binance'|'bybit'|'coinbase'|'dukascopy'|'hyperliquid'|'freecryptoapi';
export type Market = 'spot'|'perpetual'|'forex'|'metal'|'cfd';
export type Interval = '1m'|'5m'|'15m'|'1h'|'4h'|'1d'|'1w';
export const intervals: Interval[] = ['1m','5m','15m','1h','4h','1d','1w'];
export const intervalSeconds: Record<Interval,number> = {'1m':60,'5m':300,'15m':900,'1h':3600,'4h':14400,'1d':86400,'1w':604800};
export type IndicatorType = 'sma'|'ema'|'low'|'high'|'ichimoku'|'macd'|import('../../screener-runtime/calendar-ranges.mjs').CalendarRangeType;
export interface IndicatorParameters {period?:number;conversion?:number;base?:number;spanB?:number;displacement?:number;fast?:number;slow?:number;signal?:number}
export type IndicatorLineWidth = 1|2|3|4;
export type IndicatorComponent = 'conversion'|'base'|'spanA'|'spanB'|'lagging'|'cloud'|'midpoint'|'macd'|'signal'|'histogram'|'zero';
export type IndicatorVisibility = Partial<Record<IndicatorComponent,boolean>>;
export interface IndicatorConfig {id:string;type:IndicatorType;parameters:IndicatorParameters;color?:string;lineWidth?:IndicatorLineWidth;paneStretchFactor?:number;visibility?:IndicatorVisibility}
export interface FeedKey {exchange:Exchange; market:Market; instrument:string; timeframe:Interval}
export type DrawingType = 'arrowUp'|'arrowDown'|'horizontal'|'trendline';
export interface DrawingPoint {time:number;price:number}
export interface DrawingConfig {id:string;type:DrawingType;exchange:Exchange;market:Market;instrument:string;points:DrawingPoint[]}
export interface View {mode:'live'|'historical'; fromSec:number|null; toSec:number|null; barSpacing:number; rightOffset:number}
export interface ChartConfig extends FeedKey {id:string; chartType:'candlestick'|'line'; showVolume:boolean; priceScale:{mode:'linear'|'log'; autoScale:boolean; manualRange:{min:number;max:number}|null}; view:View; indicators?:IndicatorConfig[];drawings?:DrawingConfig[]}
export interface Grid {rows:number;columns:number;rowFractions:number[];columnFractions:number[]}
export interface Tab {id:string;name:string;grid:Grid;charts:ChartConfig[]}
export interface ChartRightGap {unit:'bars'|'pixels';value:number}
export interface Workspace {schemaVersion:1;app:'cryptodesk';id:string;theme:ThemeName;fontSize?:number;displayTimezone:string;chartRightGap?:ChartRightGap;activeTabId:string;window:{width:number;height:number;maximized:boolean};tabs:Tab[]}
export interface Candle {synthetic?:boolean;approximate?:boolean;volumeUnavailable?:boolean;time:number;open:number|string;high:number|string;low:number|string;close:number|string;volume:number|string;closed:boolean;quality:string;sourceRevision:number}
export interface Quote {bid:number|null;ask:number|null;time:number}
export interface Health {quote?:Quote;state:string;reason?:string;lastMessageAt?:number|string;lastTradeAt?:number|string}
export interface Snapshot {leaseId:string;revision:number;bars:Candle[];health:Health}
export interface MarketEvent extends Snapshot {chartId:string;generation:number;feedKey:FeedKey;kind:'bars'|'health'|'resyncRequired'}
export interface Instrument {nativeId:string;market:Market;baseAsset:string;quoteAsset:string;priceIncrement:string;sizeIncrement:string;availability:string;supportedIntervals:Interval[];providerMetadata?:Record<string,string>}
export interface LoadResult {workspace:Workspace;revision:number;recovery?:string}
export interface StartupTask {id:string;message:string;state:'loading'|'ready'|'error';elapsedMs:number;error?:string}
export interface StartupStatus {workspaceReady:boolean;ready:boolean;phase:string;elapsedMs:number;tasks:StartupTask[];error?:string}
export interface SaveResult {revision:number;acceptedEditSequence:number}
export interface CandleStorageInfo {enabled:boolean;directory:string;sizeBytes:number;pending?:boolean;error?:string}
export interface TelegramBotSettings {apiToken:string;recipient:string}
export interface TelegramBotIdentity {id:number;username:string}
export interface TelegramTestResult {sent:boolean;code?:string;botUsername?:string;messageId?:number;sentCount?:number;totalRecipients?:number}
export interface DucascopySettings {username:string;password:string;environment:'demo'|'live';clearPassword?:boolean}
export interface DucascopyInfo {username:string;environment:'demo'|'live';passwordConfigured:boolean;runtimeAvailable:boolean;runtimeDirectory:string;javaPath:string;connected:boolean;instrumentCount:number;error?:string}
export interface PublicIPInfo {address:string;checkedAt:number}
export interface FreeCryptoAPISettingsInfo {configured:boolean;message?:string}
export interface HyperliquidSettings {accountAddress:string;privateKey:string;network:'mainnet'|'testnet';clearPrivateKey?:boolean}
export interface HyperliquidInfo {accountAddress:string;agentAddress:string;network:'mainnet'|'testnet';privateKeyConfigured:boolean;connected:boolean;error?:string}
export interface TradingStatus {configured:boolean;enabled:boolean;environment:string;canBuy:boolean;canSell:boolean;leverageSupported:boolean;maxLeverage:number;protectiveOrdersSupported:boolean;quantityLabel:string;error?:string}
export interface TradeRequest {feedKey:FeedKey;side:'buy'|'sell';quantity:string;stopLoss:string;takeProfit:string;leverage:number}
export interface TradeValuation {bidPrice?:string;askPrice?:string;referenceOnly?:boolean;valuationSource?:string;valuationNotice?:string;maxLeverage?:number;accountCurrency?:string;profitPerPriceUnit?:string;valuationTime?:number;valuationError?:string}
export interface TradeEstimate extends TradeValuation {feedKey:FeedKey;side:'buy'|'sell';entryPrice:string}
export interface TradeAccountMetrics {riskSizingQuantity?:string;riskSizingSafeQuantity?:string;riskSizingLoss?:string;riskSizingLiquidationPrice?:string;riskSizingCanTarget?:boolean;riskSizingError?:string;riskSizingBasis?:string;accountLeverage?:number;weekendLeverage?:number;instrumentMaxLeverage?:number;effectiveLeverage?:number;marginCutUsePercent?:number;accountEquityStopLoss?:string;marginPerUnit?:string;quantityStep?:number;availableBalance?:string;availableBalanceCurrency?:string;availableBalanceError?:string;availableBalanceBasis?:string;accountBalance?:string;equity?:string;usedMargin?:string;maximumQuantity?:string;maximumQuantityError?:string;maximumQuantityBasis?:string;marginRequired?:string;marginRequiredCurrency?:string;marginError?:string;marginBasis?:string;liquidationPrice?:string;liquidationError?:string;liquidationBasis?:string;liquidationKind?:'estimate'|'not-applicable'|'unavailable';metricsTime?:number}
export interface TradeMetrics extends TradeAccountMetrics {feedKey:FeedKey;side:'buy'|'sell';quantity:string;leverage:number;entryPrice:string}
export interface TradePreview extends TradeValuation,TradeAccountMetrics {id:string;feedKey:FeedKey;side:'buy'|'sell';quantity:string;entryPrice:string;stopLoss:string;takeProfit:string;leverage:number;environment:string;expiresAt:number;warnings:string[]}
export interface TradeResult {status:'submitted'|'rejected'|'uncertain'|'partial';orderIds:string[];message:string}
export interface HyperliquidTokenBalance {token:number;coin:string;tokenId:string;szDecimals:number;weiDecimals:number;total?:string;held?:string;available?:string;equity?:string;usedMargin?:string;observedAt:number;error?:string;availableError?:string;basis?:string}
export interface HyperliquidVenueBalance {dex:string;name:string;market:'perpetual'|'spot';collateralToken?:number;balances:HyperliquidTokenBalance[];shared:boolean;error?:string}
export interface HyperliquidBalances {accountAddress:string;network:'mainnet'|'testnet';accountMode:string;shared:boolean;observedAt:number;venues:HyperliquidVenueBalance[];tokens:HyperliquidTokenBalance[];notice?:string}
export interface HyperliquidTransferRequest {sourceDex:string;destinationDex:string;token:number;amount:string}
export interface HyperliquidTransferPreview {id:string;sourceDex:string;sourceName:string;destinationDex:string;destinationName:string;token:number;coin:string;tokenId:string;amount:string;availableBefore:string;availableAfter:string;observedAt:number;expiresAt:number;accountAddress:string;network:'mainnet'|'testnet';warnings:string[]}
export interface HyperliquidTransferResult {id:string;status:'confirmed'|'rejected'|'uncertain';message:string}
export interface TradingBackend {OpenHyperliquidHelp(kind:'api'|'testnetApi'|'docs'):Promise<void>;GetHyperliquid():Promise<HyperliquidInfo>;ConfigureHyperliquid(settings:HyperliquidSettings):Promise<HyperliquidInfo>;TestHyperliquidConnection():Promise<HyperliquidInfo>;GetHyperliquidBalances():Promise<HyperliquidBalances>;PreviewHyperliquidTransfer(request:HyperliquidTransferRequest):Promise<HyperliquidTransferPreview>;SubmitHyperliquidTransfer(previewID:string):Promise<HyperliquidTransferResult>;GetTradingStatus(key:FeedKey):Promise<TradingStatus>;EstimateTrade(key:FeedKey,side:'buy'|'sell'):Promise<TradeEstimate>;GetTradeMetrics(request:TradeRequest):Promise<TradeMetrics>;PreviewTrade(request:TradeRequest):Promise<TradePreview>;SubmitTrade(previewID:string):Promise<TradeResult>}
export type ScreenerDataSource='dukascopy'|'hyperliquid'|'freecryptoapi';
export type ScreenerDownloadDataSource=ScreenerDataSource|'all';
export type SyntheticSource='h1-close'|'ticks';
export type ScreenerEnrichmentDataSource=ScreenerDataSource|'all';
export interface ScreenerSourceSelection {dataSource:ScreenerDataSource;symbols:string[]}
export interface SyntheticProvenance {syntheticSource?:SyntheticSource;version:number;kind:'native'|'synchronized-bid-ratio'|'mixed-native-ratio';segments?:Array<{from:number;to:number;kind:'native'|'synchronized-bid-ratio'}>;numerator:string;denominator?:string;priceType:string;maxQuoteAgeMs:number;sessionPolicy:string;volume:'provider'|'unavailable';approximate?:boolean;observationResolution?:string;historySource?:'dukascopy-node'|'jforex-sdk'|'mixed'}
export interface ScreenerInstrument {id:string;name:string;earliestDate:string;nativeId?:string;market?:string;synthetic?:boolean;calculated?:boolean;category?:string;supportedTimeframes?:string[];formula?:string;note?:string}
export interface ScreenerCatalog {version:string;groups:Array<{name:string;instruments:ScreenerInstrument[]}>;timeframes:string[]}
export interface ScreenerDownloadRequest {syntheticSource?:SyntheticSource;dataSource?:ScreenerDownloadDataSource;sourceSelections?:ScreenerSourceSelection[];symbols:string[];timeframe:string;from:string;to:string;concurrency:number}
export interface ScreenerView extends ScreenerDownloadRequest {collapsedCategories:string[];hyperliquidSymbols?:string[];hyperliquidSelectionInitialized?:boolean;freecryptoapiSymbols?:string[];freecryptoapiSelectionInitialized?:boolean}
export interface ScreenerJob {syntheticSource?:SyntheticSource;dataSource?:ScreenerDataSource;nativeId?:string;market?:string;id:string;symbol:string;timeframe:string;from:string;to:string;status:'queued'|'running'|'completed'|'failed'|'cancelled';progress:number;message:string;outputPath?:string}
export interface ScreenerOvernightInfo {enabled:boolean;timeZone:string;status:string;message:string;nextRun?:number;lastStarted?:number;lastCompleted?:number;cutoff?:string;total:number;completed:number;failed:number}
export interface ScreenerInfo {directory:string;runtimeAvailable:boolean;runtimeError?:string;error?:string;concurrency:number;maxConcurrency:number;active:boolean;downloadsPaused?:boolean;jobs:ScreenerJob[];downloadedSymbols?:string[];sourceOrder?:ScreenerDataSource[];activeDataSource?:ScreenerDataSource;overnight?:ScreenerOvernightInfo}
export interface IndicatorParameter {key:string;label:string;default:number;min:number;max:number;step:number}
export interface ScreenerIndicator {id:string;name:string;category:string;input:'price'|'low'|'high'|'open'|'close'|'hl'|'hlc'|'hlcv'|'ohlcv'|'timestamp';parameters:IndicatorParameter[];note?:string;intradayOnly?:boolean}
export interface ScreenerIndicators {version:string;indicators:ScreenerIndicator[]}
export interface ScreenerDataFile {dataSource?:ScreenerDataSource;id:string;name:string;symbol?:string;timeframe?:string;from?:string;to?:string;firstTimestamp?:number;lastTimestamp?:number;fields:string[];bytes:number;error?:string;synthetic?:boolean;provenance?:SyntheticProvenance}
export interface ScreenerFilePage {directory:string;files:ScreenerDataFile[];total:number;allTotal?:number;offset:number;limit:number;periodCounts?:Record<string,number>}
export interface ScreenerEnrichmentRequest {dataSource?:ScreenerEnrichmentDataSource;indicator:string;group?:string;parameters:Record<string,number>;source:string;period?:string}
export interface ScreenerEnrichmentJob {dataSource?:ScreenerDataSource;id:string;fileId:string;name:string;status:'queued'|'running'|'completed'|'failed'|'cancelled';progress:number;rows:number;message:string;columns:string[];backupPath?:string}
export interface ScreenerEnrichmentInfo {directory:string;active:boolean;runtimeAvailable:boolean;runtimeError?:string;indicator:string;total:number;completed:number;failed:number;cancelled:number;currentFile:string;currentProgress:number;progress?:number;sourceOrder?:ScreenerDataSource[];activeDataSource?:ScreenerDataSource;jobs:ScreenerEnrichmentJob[]}
export interface ScreenerRefreshJob extends ScreenerEnrichmentJob {addedRows:number;updatedRows:number}
export interface ScreenerRefreshInfo {directory:string;active:boolean;asOf?:number;runtimeAvailable:boolean;runtimeError?:string;total:number;completed:number;failed:number;cancelled:number;currentFile:string;currentProgress:number;progress?:number;jobs:ScreenerRefreshJob[]}
export interface HistoryResult {requestId:string;feedKey:FeedKey;bars:Candle[];moreHistory:boolean}
export interface Backend extends TradeHistoryBackend,TradingBackend,ScreenerAnalysisBackend,ScreenerLiveAlertsBackend,PredictionsBackend,ComparisonBackend,PortableWorkspaceBackend {
 GetStartupStatus():Promise<StartupStatus>;
 LoadWorkspace():Promise<LoadResult>; SaveWorkspace(revision:number,sessionId:string,sequence:number,workspace:Workspace):Promise<SaveResult>;
 ListInstruments(exchange:Exchange):Promise<Instrument[]>;
 RefreshDucascopyInstruments(force:boolean):Promise<Instrument[]>;
 AttachChart(id:string,generation:number,key:FeedKey,fromSec:number,toSec:number):Promise<Snapshot>; DetachChart(leaseId:string):Promise<void>;
 GetFeedSnapshot(leaseId:string,revision:number):Promise<Snapshot>;
 GetHistory(requestId:string,key:FeedKey,fromSec:number,toSec:number,maxBars:number):Promise<HistoryResult>;
 GetCandleStorage():Promise<CandleStorageInfo>;ConfigureCandleStorage(enabled:boolean,directory:string):Promise<CandleStorageInfo>;ChooseCandleStorageDirectory():Promise<string>;
 GetTelegramBotSettings():Promise<TelegramBotSettings>;ConfigureTelegramBot(token:string):Promise<TelegramBotSettings>;ConfigureTelegramBotSettings(token:string,recipient:string):Promise<TelegramBotSettings>;GetTelegramBotIdentity(token:string):Promise<TelegramBotIdentity>;TestTelegramBot():Promise<TelegramTestResult>;
 GetDucascopy():Promise<DucascopyInfo>;ConfigureDucascopy(settings:DucascopySettings):Promise<DucascopyInfo>;TestDucascopyConnection():Promise<DucascopyInfo>;GetDucascopyLoginChallenge():Promise<{imageDataUrl:string}>;TestDucascopyConnectionWithPIN(pin:string):Promise<DucascopyInfo>;CancelDucascopyConnectionTest():Promise<DucascopyInfo>;
 GetPublicIP():Promise<PublicIPInfo>;
 GetFreeCryptoAPISettings():Promise<FreeCryptoAPISettingsInfo>;ConfigureFreeCryptoAPI(apiKey:string):Promise<FreeCryptoAPISettingsInfo>;TestFreeCryptoAPI():Promise<FreeCryptoAPISettingsInfo>;
 GetFreeCryptoAPIMarketRanks(limit:number):Promise<string[]>;
 GetScreenerCatalog():Promise<ScreenerCatalog>;GetScreenerCatalogForSource(source:ScreenerDataSource):Promise<ScreenerCatalog>;GetScreener():Promise<ScreenerInfo>;ConfigureScreenerDirectory(directory:string):Promise<ScreenerInfo>;ChooseScreenerDirectory():Promise<string>;
 ConfigureScreenerConcurrency(concurrency:number):Promise<ScreenerInfo>;
 ConfigureScreenerOvernightDownloads(enabled:boolean):Promise<ScreenerInfo>;
 StartScreenerDownload(request:ScreenerDownloadRequest):Promise<ScreenerInfo>;CancelScreenerDownload():Promise<ScreenerInfo>;
 ResumeScreenerDownload():Promise<ScreenerInfo>;GetScreenerView():Promise<ScreenerView>;SaveScreenerView(view:ScreenerView):Promise<ScreenerView>;
 GetScreenerIndicators():Promise<ScreenerIndicators>;GetScreenerFiles(offset:number,limit:number):Promise<ScreenerFilePage>;GetScreenerFilesForPeriod(offset:number,limit:number,period:string):Promise<ScreenerFilePage>;GetScreenerFilesForSource(offset:number,limit:number,period:string,source:ScreenerEnrichmentDataSource):Promise<ScreenerFilePage>;
 GetScreenerEnrichment(fileIDs:string[]):Promise<ScreenerEnrichmentInfo>;StartScreenerEnrichment(request:ScreenerEnrichmentRequest):Promise<ScreenerEnrichmentInfo>;CancelScreenerEnrichment():Promise<ScreenerEnrichmentInfo>;
 GetScreenerRefresh(fileIDs:string[]):Promise<ScreenerRefreshInfo>;StartScreenerRefresh():Promise<ScreenerRefreshInfo>;CancelScreenerRefresh():Promise<ScreenerRefreshInfo>;
 GetDiagnostics():Promise<Record<string,unknown>>; ImportWorkspace():Promise<LoadResult>;ExportWorkspace():Promise<string>;ResetWorkspace():Promise<LoadResult>;
 GetBackups():Promise<Array<{id:number;reason:string;createdAt:string}>>;RecoverWorkspace(id:number):Promise<LoadResult>;
 StartupPainted():Promise<void>; FrontendReady():Promise<void>; ConfirmClose(token:string,discard:boolean):Promise<void>;OpenTradingView():Promise<void>;
}
export interface Runtime {EventsOn(name:string,callback:(...args:any[])=>void):()=>void;OnFileDrop?(callback:(x:number,y:number,paths:string[])=>void,useDropTarget:boolean):void;OnFileDropOff?():void}
declare global {interface Window {go?:{main?:{App?:Backend}};runtime?:Runtime;__CRYPTO_TEST__?:boolean;__cryptodeskDiagnostics?:()=>Record<string,unknown>}}
export const errorText=(e:unknown)=> e instanceof Error?e.message:typeof e==='string'?e:JSON.stringify(e);
export const feedKey=(c:FeedKey):FeedKey=>({exchange:c.exchange,market:c.market,instrument:c.instrument,timeframe:c.timeframe});
