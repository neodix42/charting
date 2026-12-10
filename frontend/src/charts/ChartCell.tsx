import {TradeLevelLayer} from './TradeLevelLayer';
import {chartTradeLevels,matchesChartTrade} from '../workspace/chartTrades';
import type {TradeRecord} from '../workspace/tradeHistory';
import {chartFontSize} from '../workspace/appearance';
import {getThemePalette} from '../workspace/themes';
import {chartThemeOptions} from './theme';
import {useContext,useEffect,useRef,useState} from 'react';
import {createChart,CandlestickSeries,LineSeries,HistogramSeries,PriceScaleMode,CrosshairMode,type IChartApi,type ISeriesApi,type MouseEventParams,type Time,type UTCTimestamp} from 'lightweight-charts';
import type {Backend,Candle,ChartConfig,DrawingConfig,DrawingType,Exchange,Health,IndicatorConfig,IndicatorType,Instrument,View,Workspace} from '../types';
import {errorText,feedKey,intervals,intervalSeconds} from '../types';
import {CandleBatcher,MarketBridge,marketDiagnostics,mergeBars,keyOf} from '../bridge/market';
import {cachedInstruments,clearInstrumentCatalog,DUCASCOPY_CONFIGURED,FREECRYPTOAPI_CONFIGURED,instruments,refreshDucascopyCatalog,subscribeInstrumentCatalog} from '../bridge/instruments';
import {DEFAULT_CHART_RIGHT_GAP,MAX_DRAWINGS,liveView} from '../workspace/model';
import {tickPrecision} from './format';
import {referencePrice,referencePriceFormat} from './referencePrice';
import {capturePriceScale,chartPriceScaleDiagnostics} from './priceScale';
import {captureTimeViewport,restoreTimeViewport} from './timeViewport';
import {IndicatorDialog,IndicatorOptions,indicatorLabel} from './IndicatorDialog';
import {IndicatorLayer} from './indicators/IndicatorLayer';
import {formatIndicatorValue,type IndicatorReadout} from './indicators/readout';
import {indicatorHistoryLimit,indicatorWarmupBars} from './indicators/math';
import {isCalendarRange,isIntradayPeriod} from '../../../screener-runtime/calendar-ranges.mjs';
import {applyRightGap,chartGapDiagnostics,effectiveRightGapBars,latestCandleVisible,readRightGap} from './rightGap';
import {DrawingToolbar} from './DrawingToolbar';
import {DrawingLayer,drawingDiagnostics} from './drawings/DrawingLayer';
import {historyFrom} from './historyRange';
import {ChartTrading} from './ChartTrading';
import {instrumentLabel} from './instrumentLabel';
import {AssetPicker,marketLabel} from '../components/AssetPicker';
import {DukascopyTradingHours} from './DukascopyTradingHours';
import {DukascopyMarginOverlay} from './DukascopyMarginOverlay';
import {HyperliquidMarginOverlay} from './HyperliquidMarginOverlay';
import {ChartQuoteLegend} from './ChartQuoteLegend';
import {containingCandleTime,WorkspaceCrosshairContext,type WorkspaceCrosshairPosition} from './workspaceCrosshair';
import {calculatedLabel,chartInstrumentIntervals,isCalculatedInstrument,isSyntheticFamily,SYNTHETIC_CATEGORY} from '../workspace/syntheticInstruments';
const matchesDrawing=(drawing:DrawingConfig,config:ChartConfig)=>drawing.exchange===config.exchange&&drawing.market===config.market&&drawing.instrument===config.instrument;
export const viewportCaptures=new Map<string,()=>void>();
export function captureAllViewports(){for(const capture of viewportCaptures.values())capture();}
interface Props {tradeRows:TradeRecord[];tradeError:string;config:ChartConfig;workspace:Workspace;api:Backend;market:MarketBridge;focused:boolean;maximized:boolean;canRemove:boolean;onFocus():void;onChange(patch:Partial<ChartConfig>):void;onRemove():void;onMaximize():void;onReorder(from:string,to:string):void}
const timeNumber=(time:Time|null|undefined)=>typeof time==='number'?Number(time):null;
function formatter(zone:string,withDate=true){const timeZone=zone==='system'?Intl.DateTimeFormat().resolvedOptions().timeZone:zone;return (sec:number)=>new Intl.DateTimeFormat('en-GB',{timeZone,...(withDate?{month:'short',day:'2-digit'} as const:{}),hour:'2-digit',minute:'2-digit',hourCycle:'h23'}).format(new Date(sec*1000));}
function freshness(value:number|string|undefined){if(!value)return 'no messages';const time=typeof value==='number'?(value<1e12?value*1000:value):Date.parse(value);if(!Number.isFinite(time))return String(value);const seconds=Math.max(0,Math.floor((Date.now()-time)/1000));return seconds<60?`${seconds}s ago`:seconds<3600?`${Math.floor(seconds/60)}m ago`:`${Math.floor(seconds/3600)}h ago`;}
export function ChartCell(p:Props){
 const readoutHost=useRef<HTMLDivElement>(null);
 const workspaceCrosshair=useContext(WorkspaceCrosshairContext);
 const refreshSharedCrosshair=useRef<()=>void>(()=>{}),leavePlot=useRef<()=>void>(()=>{});
 const {config:c,api,market}=p;const host=useRef<HTMLDivElement>(null);const chart=useRef<IChartApi|null>(null);const candleSeries=useRef<ISeriesApi<'Candlestick'>|null>(null);const lineSeries=useRef<ISeriesApi<'Line'>|null>(null);const volumeSeries=useRef<ISeriesApi<'Histogram'>|null>(null);const indicatorLayer=useRef<IndicatorLayer|null>(null);const allBars=useRef<Candle[]>([]);const crosshairTime=useRef<number|null>(null);const options=useRef(p);options.current=p;const generation=useRef(0);const applying=useRef(false);const initialized=useRef(false);const restoringHistorical=useRef(false);const viewportTimer=useRef<ReturnType<typeof setTimeout>|undefined>(undefined);const requestOlder=useRef<()=>void>(()=>{});const followingLive=useRef(c.view.mode==='live');const latestRequest=useRef(0);const gapKey=JSON.stringify(p.workspace.chartRightGap??DEFAULT_CHART_RIGHT_GAP);const appliedGapKey=useRef(gapKey);const lastSpacing=useRef(c.view.barSpacing);
 const [health,setHealth]=useState<Health>({state:'loading'}),[readout,setReadout]=useState<Candle|null>(null),[retry,setRetry]=useState(0),[products,setProducts]=useState<Instrument[]>(()=>cachedInstruments(c.exchange)??[]),[catalogError,setCatalogError]=useState(''),[historyState,setHistoryState]=useState(''),[,tick]=useState(0);
 const [indicatorValues,setIndicatorValues]=useState<IndicatorReadout[]>([]);
 const [healthIdentity,setHealthIdentity]=useState(()=>keyOf(feedKey(c)));
 const [indicatorDialog,setIndicatorDialog]=useState<{type:IndicatorType;existing?:IndicatorConfig}|null>(null);
 const [barCount,setBarCount]=useState(0),[warmupReady,setWarmupReady]=useState(0),[warming,setWarming]=useState(false),[warmupError,setWarmupError]=useState('');
 const [discoveryRetry,setDiscoveryRetry]=useState(0),[catalogLoading,setCatalogLoading]=useState(true);
 const forceDiscovery=useRef(false);
 const drawingLayer=useRef<DrawingLayer|null>(null);
 const tradeLayer=useRef<TradeLevelLayer|null>(null);
 const calculated=isCalculatedInstrument(c,products.find(item=>item.nativeId===c.instrument&&item.market===c.market)?.providerMetadata),volumeUnavailable=calculated||c.exchange==='freecryptoapi';
 const tradeLevels=calculated?[]:chartTradeLevels(p.tradeRows,feedKey(c));
 const tradeError=calculated?'':p.tradeError||p.tradeRows.filter(row=>matchesChartTrade(row,feedKey(c))).map(row=>row.error).filter(Boolean).join(' · ');
 const [drawingTool,setDrawingTool]=useState<DrawingType|null>(null);
 const [movingDrawing,setMovingDrawing]=useState(false);
 const [resizingDrawing,setResizingDrawing]=useState(false);
 const [selectedDrawing,setSelectedDrawing]=useState<string|null>(null);
 const visibleDrawings=(c.drawings??[]).filter(drawing=>matchesDrawing(drawing,c));
 const updateDrawings=()=>{const config=options.current.config;drawingLayer.current?.update((config.drawings??[]).filter(drawing=>matchesDrawing(drawing,config)),allBars.current,intervalSeconds[config.timeframe]);};
 const warmupBars=Math.max(0,...(c.indicators??[]).map(indicator=>indicatorWarmupBars(indicator,c.timeframe)));
 const metadata=products.find(i=>i.nativeId===c.instrument&&i.market===c.market);const increment=Number(metadata?.priceIncrement||(c.market==='forex'?'0.00001':'0.01'));const precision=tickPrecision(metadata?.priceIncrement||(c.market==='forex'?'0.00001':'0.01'));const price=(value:unknown)=>c.exchange==='freecryptoapi'?referencePrice(value):Number(value).toLocaleString('en-US',{minimumFractionDigits:precision,maximumFractionDigits:precision});
 const selectedInstrument=metadata?instrumentLabel(c.exchange,metadata):c.instrument;const jforex=c.exchange==='dukascopy',hyperliquid=c.exchange==='hyperliquid';
 const family=isSyntheticFamily(c,metadata?.providerMetadata),chartPeriods=c.exchange==='freecryptoapi'&&metadata?metadata.supportedIntervals:chartInstrumentIntervals(c,metadata?.providerMetadata);
 const refreshReadout=()=>{
  const time=crosshairTime.current??allBars.current.at(-1)?.time??null;
  setReadout(time===null?null:allBars.current.find(bar=>bar.time===time)??null);
  setIndicatorValues(indicatorLayer.current?.readout(time)??[]);
 };
 const readCrosshairAt=(time:number|null)=>{
  if(crosshairTime.current===time)return;
  crosshairTime.current=time;
  refreshReadout();
 };
 const applyWorkspaceGap=()=>{const ca=chart.current,last=allBars.current.at(-1);if(!ca||!last||!followingLive.current)return;applyRightGap(ca.timeScale(),last.time as UTCTimestamp,options.current.workspace.chartRightGap??DEFAULT_CHART_RIGHT_GAP);lastSpacing.current=ca.timeScale().options().barSpacing;};
 const capture=()=>{const chartApi=chart.current,config=options.current.config;if(!chartApi||applying.current)return;const indicators=indicatorLayer.current?.capturePaneLayout(config.indicators??[]);if(!initialized.current||restoringHistorical.current){if(indicators)options.current.onChange({indicators});return;}const ts=chartApi.timeScale(),range=ts.getVisibleRange(),from=timeNumber(range?.from),to=timeNumber(range?.to);const last=allBars.current.at(-1);const live=last?latestCandleVisible(ts,last.time as UTCTimestamp):config.view.mode==='live';followingLive.current=live;const view:View={mode:live?'live':'historical',fromSec:from===null?null:Math.floor(from),toSec:to===null?null:Math.floor(to),barSpacing:Math.min(100,Math.max(1,ts.options().barSpacing)),rightOffset:Math.min(5000,Math.max(-5000,ts.scrollPosition()))};const priceScale=capturePriceScale(chartApi.priceScale('right'),config.priceScale);if(indicators||JSON.stringify(view)!==JSON.stringify(config.view)||JSON.stringify(priceScale)!==JSON.stringify(config.priceScale))options.current.onChange({view,priceScale,...(indicators?{indicators}:{})});};
 const renderBars=(incoming:Candle[],replace:boolean,window?:'oldest'|'newest')=>{
  const ca=chart.current,cs=candleSeries.current,ls=lineSeries.current,vs=volumeSeries.current;if(!ca||!cs||!ls||!vs)return;const before=allBars.current,holdingHistory=!followingLive.current;const policy=window||(holdingHistory?'oldest':'newest');const merged=mergeBars(replace&&!initialized.current?[]:before,incoming,indicatorHistoryLimit(options.current.config.indicators??[],options.current.config.timeframe),policy);const lastTime=before.at(-1)?.time??-1;const canIncrement=!replace&&incoming.length>0&&incoming.every(b=>b.time>=lastTime)&&merged.length>=before.length&&(!before.length||merged[0]?.time===before[0].time)&&incoming.every(b=>merged.some(v=>v.time===b.time));const palette=getThemePalette(options.current.workspace.theme);
  const preserveViewport=holdingHistory&&initialized.current&&!restoringHistorical.current;
  const retainedTimes=preserveViewport?new Set(merged.map(bar=>bar.time)):null;
  const anchor=retainedTimes?before.find(bar=>retainedTimes.has(bar.time)):undefined;
  const viewport=preserveViewport?captureTimeViewport(ca.timeScale(),anchor?.time as UTCTimestamp|undefined):null;
  applying.current=true;
  try{
   if(options.current.config.exchange==='freecryptoapi'){const priceFormat=referencePriceFormat(merged);if(cs.options().priceFormat.type!=='custom'||cs.options().priceFormat.minMove!==priceFormat.minMove){cs.applyOptions({priceFormat});ls.applyOptions({priceFormat});}}
   if(canIncrement){for(const bar of [...incoming].sort((a,b)=>a.time-b.time)){const accepted=merged.find(b=>b.time===bar.time);if(accepted!==bar)continue;const value={time:bar.time as UTCTimestamp,open:Number(bar.open),high:Number(bar.high),low:Number(bar.low),close:Number(bar.close)};cs.update(value);ls.update({time:value.time,value:value.close});vs.update(bar.volumeUnavailable?{time:value.time}:{time:value.time,value:Number(bar.volume),color:`${value.close>=value.open?palette.up:palette.danger}66`});}}
   else{cs.setData(merged.map(b=>({time:b.time as UTCTimestamp,open:Number(b.open),high:Number(b.high),low:Number(b.low),close:Number(b.close)})));ls.setData(merged.map(b=>({time:b.time as UTCTimestamp,value:Number(b.close)})));vs.setData(merged.map(b=>b.volumeUnavailable?{time:b.time as UTCTimestamp}:{time:b.time as UTCTimestamp,value:Number(b.volume),color:`${Number(b.close)>=Number(b.open)?palette.up:palette.danger}66`}));}
   allBars.current=merged;setBarCount(merged.length);indicatorLayer.current?.update(merged,options.current.config.indicators??[],options.current.config.timeframe,!followingLive.current);updateDrawings();refreshReadout();
   if((!initialized.current||restoringHistorical.current)&&merged.length){const config=options.current.config;const view=config.view;followingLive.current=view.mode==='live';ca.timeScale().applyOptions({barSpacing:view.barSpacing,rightOffset:view.rightOffset});lastSpacing.current=view.barSpacing;if(view.mode==='historical'&&view.fromSec!==null&&view.toSec!==null){const overlaps=merged.some(b=>b.time>=view.fromSec!&&b.time<=view.toSec!);if(overlaps){ca.timeScale().setVisibleRange({from:view.fromSec as UTCTimestamp,to:view.toSec as UTCTimestamp});restoringHistorical.current=false;}}else{applyWorkspaceGap();restoringHistorical.current=false;}if(!config.priceScale.autoScale&&config.priceScale.manualRange)ca.priceScale('right').setVisibleRange({from:config.priceScale.manualRange.min,to:config.priceScale.manualRange.max});initialized.current=true;}
   else if(!followingLive.current)restoreTimeViewport(ca.timeScale(),viewport);
   else if(followingLive.current)applyWorkspaceGap();
  }finally{applying.current=false;}
  refreshSharedCrosshair.current();
 };
 const renderRef=useRef(renderBars);renderRef.current=renderBars;
 useEffect(()=>{
  if(!host.current)return;marketDiagnostics.chartInstances++;
  const palette=getThemePalette(options.current.workspace.theme),themeOptions=chartThemeOptions(palette);
  const ca=createChart(host.current,{...themeOptions,autoSize:false,layout:{...themeOptions.layout,fontFamily:'Inter, system-ui, sans-serif',fontSize:chartFontSize(11,options.current.workspace.fontSize),attributionLogo:true},crosshair:{...themeOptions.crosshair,mode:CrosshairMode.Normal},rightPriceScale:{...themeOptions.rightPriceScale,scaleMargins:{top:.12,bottom:.23}},timeScale:{...themeOptions.timeScale,timeVisible:true,secondsVisible:false,shiftVisibleRangeOnNewBar:true,rightBarStaysOnScroll:true,minBarSpacing:1,maxBarSpacing:100}});chart.current=ca;candleSeries.current=ca.addSeries(CandlestickSeries,{upColor:palette.up,downColor:palette.danger,borderVisible:false,wickUpColor:palette.up,wickDownColor:palette.danger});lineSeries.current=ca.addSeries(LineSeries,{color:palette.accent,lineWidth:2,visible:false});volumeSeries.current=ca.addSeries(HistogramSeries,{priceScaleId:'volume',priceFormat:{type:'volume'},lastValueVisible:false,priceLineVisible:false});ca.priceScale('volume').applyOptions({scaleMargins:{top:.82,bottom:0}});
  indicatorLayer.current=new IndicatorLayer(ca,candleSeries.current,capture);
  tradeLayer.current=new TradeLevelLayer(candleSeries.current);
  drawingLayer.current=new DrawingLayer(ca,candleSeries.current,(type,points)=>{const config=options.current.config,drawings=config.drawings??[];if(drawings.length<MAX_DRAWINGS)options.current.onChange({drawings:[...drawings,{id:crypto.randomUUID(),type,exchange:config.exchange,market:config.market,instrument:config.instrument,points}]});setDrawingTool(null);},()=>setDrawingTool(null),(id,points)=>{const config=options.current.config,drawings=config.drawings??[];if(!drawings.some(drawing=>drawing.id===id&&matchesDrawing(drawing,config)))return;options.current.onChange({drawings:drawings.map(drawing=>drawing.id===id?{...drawing,points}:drawing)});},(active,editing=false)=>{setMovingDrawing(active&&!editing);setResizingDrawing(active&&editing);},setSelectedDrawing,id=>{const config=options.current.config,drawings=config.drawings??[];if(!drawings.some(drawing=>drawing.id===id&&matchesDrawing(drawing,config)))return;options.current.onChange({drawings:drawings.filter(drawing=>drawing.id!==id)});});
  if(window.__CRYPTO_TEST__)drawingDiagnostics.set(c.id,drawingLayer.current);
  const target=host.current,scale=ca.timeScale();
  let showingPeerCrosshair=false,refreshFrame:number|undefined;
  let localPointer:{point:NonNullable<MouseEventParams<Time>['point']>;paneIndex?:number}|null=null;
  const publishLocalPointer=()=>{
   if(!workspaceCrosshair||!localPointer)return;
   const {point:{x,y},paneIndex=0}=localPointer;
   if(paneIndex>0&&paneIndex>=ca.panes().length){workspaceCrosshair.clear(c.id);return;}
   const pane=ca.paneSize(paneIndex),time=scale.coordinateToTime(x);
   if(typeof time==='number'&&x>=0&&x<pane.width&&y>=0&&y<pane.height){
    workspaceCrosshair.move(c.id,{time,heightRatio:Math.min(1,y/Math.max(1,pane.height-1))});
   }else workspaceCrosshair.clear(c.id);
  };
  leavePlot.current=()=>{
   localPointer=null;
   workspaceCrosshair?.clear(c.id);
   if(!showingPeerCrosshair)readCrosshairAt(null);
  };
  const clearPeerCrosshair=()=>{
   if(!showingPeerCrosshair)return;
   showingPeerCrosshair=false;
   ca.clearCrosshairPosition();
   readCrosshairAt(null);
  };
  const applyPeerCrosshair=(position:WorkspaceCrosshairPosition|null)=>{
   if(position)localPointer=null;
   if(!position||!allBars.current.length||!target.clientWidth||!target.clientHeight){clearPeerCrosshair();return;}
   const config=options.current.config,series=config.chartType==='line'?lineSeries.current:candleSeries.current;
   const time=scale.timeToIndex(position.time,false)!==null?position.time:containingCandleTime(allBars.current,position.time,intervalSeconds[config.timeframe]);
   const pane=ca.paneSize(),x=time===null?null:scale.timeToCoordinate(time);
   // Guard the native fallback to a neighboring bar or a viewport edge.
   if(!series||time===null||x===null||x<0||x>=pane.width||pane.height<=0){clearPeerCrosshair();return;}
   const price=series.coordinateToPrice(position.heightRatio*(pane.height-1));
   if(price===null||!Number.isFinite(price)){clearPeerCrosshair();return;}
   ca.setCrosshairPosition(price,time,series);
   showingPeerCrosshair=true;
   readCrosshairAt(time);
  };
  const unregisterCrosshair=workspaceCrosshair?.register(c.id,applyPeerCrosshair);
  refreshSharedCrosshair.current=()=>{
   if(!workspaceCrosshair||refreshFrame!==undefined)return;
   refreshFrame=requestAnimationFrame(()=>{
    refreshFrame=undefined;
    if(workspaceCrosshair.owns(c.id))publishLocalPointer();
    else workspaceCrosshair.refresh(c.id);
   });
  };
  const resize=new ResizeObserver(entries=>{const rect=entries[0]?.contentRect;if(rect&&rect.width>0&&rect.height>0){ca.resize(Math.floor(rect.width),Math.floor(rect.height));if(followingLive.current){applying.current=true;try{applyWorkspaceGap();}finally{applying.current=false;}}}refreshSharedCrosshair.current();});resize.observe(target);
  const sizeChange=()=>{if(!followingLive.current)return;applying.current=true;try{applyWorkspaceGap();}finally{applying.current=false;}};scale.subscribeSizeChange(sizeChange);
  const crosshair=(event:MouseEventParams<Time>)=>{
   if(event.sourceEvent&&event.point){
    showingPeerCrosshair=false;
    localPointer={point:event.point,paneIndex:event.paneIndex};
    publishLocalPointer();
   }else if(showingPeerCrosshair){
    // Data and layout updates can move a native cursor by pixel. Restore its
    // shared time after the model finishes updating without taking ownership.
    refreshSharedCrosshair.current();
    return;
   }else if(!event.point){
    localPointer=null;
    workspaceCrosshair?.clear(c.id);
    if(readoutHost.current?.matches(':hover'))return;
   }
   readCrosshairAt(timeNumber(event.time));
  };
  const rangeChange=()=>{refreshSharedCrosshair.current();if(applying.current)return;const spacing=scale.options().barSpacing,zoomed=Math.abs(spacing-lastSpacing.current)>.00001;lastSpacing.current=spacing;if(zoomed&&followingLive.current){applying.current=true;try{applyWorkspaceGap();}finally{applying.current=false;}}else if(initialized.current&&!restoringHistorical.current){const last=allBars.current.at(-1);if(last&&followingLive.current&&!latestCandleVisible(scale,last.time as UTCTimestamp))followingLive.current=false;}if(viewportTimer.current)clearTimeout(viewportTimer.current);viewportTimer.current=setTimeout(capture,80);const range=scale.getVisibleLogicalRange();if(range&&range.from<40)requestOlder.current();};
  const pointerUp=()=>capture();ca.subscribeCrosshairMove(crosshair);ca.timeScale().subscribeVisibleLogicalRangeChange(rangeChange);host.current.addEventListener('pointerup',pointerUp);viewportCaptures.set(c.id,capture);
  if(window.__CRYPTO_TEST__){chartPriceScaleDiagnostics.set(c.id,ca.priceScale('right'));chartGapDiagnostics.set(c.id,{read:()=>{const last=allBars.current.at(-1);if(!last)return null;const geometry=readRightGap(ca.timeScale(),last.time as UTCTimestamp);if(!geometry)return null;const gap=options.current.workspace.chartRightGap??DEFAULT_CHART_RIGHT_GAP;return {...geometry,id:c.id,...gap,effectiveGapBars:effectiveRightGapBars(gap,geometry.barSpacing,geometry.timeScaleWidth),followingLive:followingLive.current,latestTime:last.time};},zoom:barSpacing=>{ca.timeScale().applyOptions({barSpacing});},pan:position=>{ca.timeScale().scrollToPosition(position,false);}});}
  return ()=>{unregisterCrosshair?.();refreshSharedCrosshair.current=()=>{};leavePlot.current=()=>{};if(refreshFrame!==undefined)cancelAnimationFrame(refreshFrame);capture();viewportCaptures.delete(c.id);chartGapDiagnostics.delete(c.id);chartPriceScaleDiagnostics.delete(c.id);drawingDiagnostics.delete(c.id);if(viewportTimer.current)clearTimeout(viewportTimer.current);resize.disconnect();target.removeEventListener('pointerup',pointerUp);ca.unsubscribeCrosshairMove(crosshair);scale.unsubscribeVisibleLogicalRangeChange(rangeChange);scale.unsubscribeSizeChange(sizeChange);tradeLayer.current?.dispose();tradeLayer.current=null;drawingLayer.current?.dispose();drawingLayer.current=null;indicatorLayer.current?.dispose();indicatorLayer.current=null;ca.remove();chart.current=null;candleSeries.current=null;lineSeries.current=null;volumeSeries.current=null;marketDiagnostics.chartInstances--;};
 },[workspaceCrosshair]);
 useEffect(()=>{const layer=tradeLayer.current,series=c.chartType==='line'?lineSeries.current:candleSeries.current;if(!layer||!series)return;layer.setSeries(series);layer.update(tradeLevels,getThemePalette(p.workspace.theme));},[c.exchange,c.market,c.instrument,c.chartType,p.tradeRows,p.workspace.theme,calculated]);
 useEffect(()=>{drawingLayer.current?.setSeries(c.chartType==='line'?lineSeries.current!:candleSeries.current!);updateDrawings();},[c.drawings,c.chartType,c.indicators]);
 useEffect(()=>{drawingLayer.current?.setTool(drawingTool);},[drawingTool]);
 useEffect(()=>{applying.current=true;try{indicatorLayer.current?.update(allBars.current,c.indicators??[],c.timeframe,!followingLive.current);refreshReadout();if(followingLive.current)applyWorkspaceGap();}finally{applying.current=false;}},[c.indicators]);
 useEffect(()=>{let cancelled=false;const cached=cachedInstruments(c.exchange),force=forceDiscovery.current&&c.exchange==='dukascopy';forceDiscovery.current=false;setProducts(cached??[]);setCatalogError('');setCatalogLoading(!cached);const unsubscribe=subscribeInstrumentCatalog(c.exchange,list=>{if(!cancelled)setProducts(list);});const request=force?refreshDucascopyCatalog(api,true):instruments(api,c.exchange);request.then(list=>{if(!cancelled)setProducts(list);}).catch(e=>{if(!cancelled)setCatalogError(errorText(e));}).finally(()=>{if(!cancelled)setCatalogLoading(false);});return ()=>{cancelled=true;unsubscribe();};},[api,c.exchange,retry,discoveryRetry]);
 useEffect(()=>{if(c.exchange!=='dukascopy')return;let current=true;const refresh=()=>{void instruments(api,'dukascopy').then(()=>refreshDucascopyCatalog(api)).then(()=>{if(current)setCatalogError('');}).catch(error=>{if(current&&cachedInstruments('dukascopy')?.length)setCatalogError(`Could not update saved JForex instruments: ${errorText(error)}`);});};refresh();const timer=setInterval(refresh,5*60000);return()=>{current=false;clearInterval(timer);};},[api,c.exchange,c.instrument,c.market,retry]);
 useEffect(()=>{if(c.exchange!=='dukascopy'&&c.exchange!=='freecryptoapi')return;const event=c.exchange==='freecryptoapi'?FREECRYPTOAPI_CONFIGURED:DUCASCOPY_CONFIGURED;const configured=()=>{clearInstrumentCatalog(c.exchange);setRetry(value=>value+1);};window.addEventListener(event,configured);return()=>window.removeEventListener(event,configured);},[c.exchange]);
 useEffect(()=>{
  const ca=chart.current;if(!ca)return;const palette=getThemePalette(p.workspace.theme),range=ca.timeScale().getVisibleLogicalRange();
  applying.current=true;
  try{
   const appearance=chartThemeOptions(palette);ca.applyOptions({...appearance,layout:{...appearance.layout,fontSize:chartFontSize(11,p.workspace.fontSize)}});
   candleSeries.current?.applyOptions({upColor:palette.up,downColor:palette.danger,wickUpColor:palette.up,wickDownColor:palette.danger});
   lineSeries.current?.applyOptions({color:palette.accent});
   volumeSeries.current?.setData(allBars.current.map(bar=>bar.volumeUnavailable?{time:bar.time as UTCTimestamp}:{time:bar.time as UTCTimestamp,value:Number(bar.volume),color:`${Number(bar.close)>=Number(bar.open)?palette.up:palette.danger}66`}));
   if(range)ca.timeScale().setVisibleLogicalRange(range);
  }finally{applying.current=false;}
 },[p.workspace.theme,p.workspace.fontSize]);
 useEffect(()=>{const ca=chart.current;if(!ca)return;ca.applyOptions({localization:{timeFormatter:(time:Time)=>formatter(p.workspace.displayTimezone)(Number(time))},timeScale:{tickMarkFormatter:(time:Time,type:number)=>{const zone=p.workspace.displayTimezone==='system'?Intl.DateTimeFormat().resolvedOptions().timeZone:p.workspace.displayTimezone;return new Intl.DateTimeFormat('en-GB',{timeZone:zone,...(type===0?{year:'numeric'} as const:type===1?{month:'short',year:'2-digit'} as const:type===2?{day:'2-digit',month:'short'} as const:{hour:'2-digit',minute:'2-digit',hourCycle:'h23'} as const)}).format(new Date(Number(time)*1000));},shiftVisibleRangeOnNewBar:c.view.mode==='live'}});ca.priceScale('right',0).applyOptions({mode:c.priceScale.mode==='log'?PriceScaleMode.Logarithmic:PriceScaleMode.Normal,autoScale:c.priceScale.autoScale});const minMove=Number.isFinite(increment)&&increment>0?increment:.01;const priceFormat=c.exchange==='freecryptoapi'?referencePriceFormat(allBars.current):{type:'price' as const,minMove,precision};candleSeries.current?.applyOptions({visible:c.chartType==='candlestick',priceFormat});lineSeries.current?.applyOptions({visible:c.chartType==='line',priceFormat});volumeSeries.current?.applyOptions({visible:c.showVolume&&!volumeUnavailable});if(!c.priceScale.autoScale&&c.priceScale.manualRange)ca.priceScale('right').setVisibleRange({from:c.priceScale.manualRange.min,to:c.priceScale.manualRange.max});},[p.workspace.displayTimezone,c.chartType,c.showVolume,c.priceScale.mode,c.priceScale.autoScale,c.view.mode,increment,precision,calculated,c.exchange,volumeUnavailable]);
 useEffect(()=>{
  workspaceCrosshair?.clear(c.id);
  const gen=++generation.current;let cancelled=false,inHistory=false,moreHistory=true;setHealth({state:'loading'});setHealthIdentity(keyOf(feedKey(c)));setHistoryState('');initialized.current=false;restoringHistorical.current=c.view.mode==='historical';followingLive.current=c.view.mode==='live';allBars.current=[];crosshairTime.current=null;setBarCount(0);candleSeries.current?.setData([]);lineSeries.current?.setData([]);volumeSeries.current?.setData([]);indicatorLayer.current?.update([],c.indicators??[],c.timeframe);drawingLayer.current?.setTool(null);setDrawingTool(null);updateDrawings();refreshReadout();refreshSharedCrosshair.current();
  const key=feedKey(c),step=intervalSeconds[c.timeframe],to=c.view.mode==='historical'&&c.view.toSec!==null?c.view.toSec+step:Math.floor(Date.now()/1000),from=c.view.mode==='historical'&&c.view.fromSec!==null?Math.max(0,c.view.fromSec-step*30):historyFrom(c.exchange,c.timeframe,to,500);
  const batch=new CandleBatcher(bars=>{if(!cancelled&&generation.current===gen)renderRef.current(bars,false);});
  const subscription=market.attach(c.id,gen,key,from,to,(snapshot,replace)=>{if(cancelled||generation.current!==gen)return;if(snapshot.health)setHealth(snapshot.health);if(replace){batch.flush();renderRef.current(snapshot.bars??[],true);}else batch.push(snapshot.bars??[]);});
  subscription.ready.then(async()=>{if(cancelled)return;if(restoringHistorical.current){const requestId=crypto.randomUUID();const result=await api.GetHistory(requestId,key,from,to,1000);if(cancelled||generation.current!==gen||result.requestId!==requestId)return;batch.flush();renderRef.current(result.bars??[],false);if(restoringHistorical.current)setHistoryState('Saved date range has no available history');}if(!cancelled)setWarmupReady(value=>value+1);}).catch(e=>{if(!cancelled){setHistoryState(`Saved range: ${errorText(e)}`);setHealth({state:'failed',reason:errorText(e)});}});
  requestOlder.current=()=>{
   const oldest=allBars.current[0]?.time;if(cancelled||inHistory||!moreHistory||oldest===undefined)return;inHistory=true;setHistoryState('Loading older history…');const requestId=crypto.randomUUID();
   api.GetHistory(requestId,key,historyFrom(key.exchange,key.timeframe,oldest,500),oldest,500).then(result=>{if(cancelled||generation.current!==gen||result.requestId!==requestId||keyOf(result.feedKey)!==keyOf(key))return;batch.flush();const older=(result.bars??[]).filter(b=>b.time<oldest);if(!older.length||!result.moreHistory)moreHistory=false;if(older.length)renderRef.current(older,false,followingLive.current?'newest':'oldest');setHistoryState(moreHistory?(allBars.current.length>=indicatorHistoryLimit(options.current.config.indicators??[],options.current.config.timeframe)?`${allBars.current.length.toLocaleString('en-US')}-bar window · older history remains available`:''):'Beginning of available history');}).catch(e=>{if(!cancelled)setHistoryState(`History: ${errorText(e)}`);}).finally(()=>{inHistory=false;});
  };
  return ()=>{cancelled=true;generation.current++;requestOlder.current=()=>{};batch.close();subscription.close();};
 },[market,api,c.id,c.exchange,c.market,c.instrument,c.timeframe,retry,workspaceCrosshair]);
 useEffect(()=>{
  let cancelled=false;const gen=generation.current,key=feedKey(c);setWarmupError('');setWarming(false);if(!warmupBars||!allBars.current.length||allBars.current.length>=warmupBars)return;
  setWarming(true);void(async()=>{try{
   for(let page=0;page<32&&!cancelled&&generation.current===gen;page++){
    const current=allBars.current;if(current.length>=warmupBars)return;const oldest=current[0]?.time;if(oldest===undefined||oldest<=0)break;
    const count=Math.min(1000,warmupBars-current.length),requestId=crypto.randomUUID();const result=await api.GetHistory(requestId,key,historyFrom(key.exchange,key.timeframe,oldest,count),oldest,1000);
    if(cancelled||generation.current!==gen)return;if(result.requestId!==requestId||keyOf(result.feedKey)!==keyOf(key))throw Error('History response did not match the requested chart.');
    const older=(result.bars??[]).filter(bar=>bar.time<oldest);if(!older.length)break;
    renderRef.current(older,false,followingLive.current?'newest':'oldest');
    if(allBars.current.length<=current.length||!result.moreHistory)break;
   }
   if(!cancelled&&generation.current===gen&&allBars.current.length<warmupBars)setWarmupError('Not enough earlier history is available. Indicators appear after their required bars are loaded.');
  }catch(error){if(!cancelled&&generation.current===gen)setWarmupError(`Indicator history: ${errorText(error)}`);}finally{if(!cancelled&&generation.current===gen)setWarming(false);}})();
  return ()=>{cancelled=true;};
 },[api,c.id,c.exchange,c.market,c.instrument,c.timeframe,warmupBars,warmupReady]);
 useEffect(()=>{const timer=setInterval(()=>tick(t=>t+1),10000);return ()=>clearInterval(timer);},[]);
 const updateFeed=(patch:Partial<ChartConfig>)=>{const changed=(patch.exchange??c.exchange)!==c.exchange||(patch.market??c.market)!==c.market||(patch.instrument??c.instrument)!==c.instrument;p.onChange({...patch,view:liveView(),...(changed?{priceScale:{...c.priceScale,autoScale:true,manualRange:null}}:{})});};
 const refreshLatest=()=>{const gen=generation.current,key=feedKey(options.current.config),requestId=crypto.randomUUID(),sequence=++latestRequest.current,to=Math.floor(Date.now()/1000);void api.GetHistory(requestId,key,historyFrom(key.exchange,key.timeframe,to,500),to,500).then(result=>{if(generation.current!==gen||sequence!==latestRequest.current||result.requestId!==requestId||keyOf(result.feedKey)!==keyOf(key)||!followingLive.current)return;renderRef.current(result.bars??[],false,'newest');applying.current=true;try{applyWorkspaceGap();}finally{applying.current=false;}}).catch(e=>{if(generation.current===gen&&sequence===latestRequest.current)setHistoryState(`Latest history: ${errorText(e)}`);});};
 const returnLive=()=>{restoringHistorical.current=false;followingLive.current=true;p.onChange({view:liveView()});applying.current=true;try{applyWorkspaceGap();}finally{applying.current=false;}refreshLatest();};
 useEffect(()=>{if(appliedGapKey.current===gapKey)return;appliedGapKey.current=gapKey;const wasHistorical=!followingLive.current||restoringHistorical.current;restoringHistorical.current=false;followingLive.current=true;applying.current=true;try{applyWorkspaceGap();}finally{applying.current=false;}if(wasHistorical)refreshLatest();},[gapKey]);
 const status=health.state||'loading';const failed=['failed','unavailable','unknownInstrument','restricted','rateLimited','rate-limited','disconnected','stale','offline'].includes(status);
 const choices=products.map(i=>({category:isSyntheticFamily({exchange:c.exchange,instrument:i.nativeId},i.providerMetadata)?SYNTHETIC_CATEGORY:undefined,id:`${i.market}|${i.nativeId}`,label:instrumentLabel(c.exchange,i),market:i.market,details:`${isCalculatedInstrument({exchange:c.exchange,instrument:i.nativeId},i.providerMetadata)?calculatedLabel+' · ':''}${i.providerMetadata?.syntheticCategory==='true'?'D1 / W1 · ':''}${i.baseAsset} / ${i.quoteAsset}${hyperliquid?` · ${i.nativeId}`:''}${!['available','trading','online'].includes(i.availability.toLowerCase())?` · ${i.availability}`:''}`,search:`${i.nativeId} ${i.providerMetadata?.description??''} ${i.providerMetadata?.assetType??''} ${i.providerMetadata?.baseFullName??''} ${i.providerMetadata?.quoteFullName??''}`}));
 const catalogWarning=Array.from(new Set(products.map(i=>i.providerMetadata?.catalogWarning).filter(Boolean))).join(' ');
 const retryDiscovery=()=>{if(c.exchange==='dukascopy')forceDiscovery.current=true;else clearInstrumentCatalog(c.exchange);setDiscoveryRetry(x=>x+1);};
 return <section className={`chart-cell ${p.focused?'focused':''}`} data-testid="chart-cell" data-chart-id={c.id} data-chart-font-size={chartFontSize(11,p.workspace.fontSize)} onPointerDown={p.onFocus}>
  <header className="chart-header" draggable onPointerDown={()=>{if(movingDrawing||resizingDrawing||selectedDrawing||drawingTool){drawingLayer.current?.setTool(null);setDrawingTool(null);}}} onDragStart={event=>{event.dataTransfer.setData('application/cryptodesk-chart',c.id);event.dataTransfer.effectAllowed='move';}} onDragOver={event=>{if(event.dataTransfer.types.includes('application/cryptodesk-chart'))event.preventDefault();}} onDrop={event=>{const from=event.dataTransfer.getData('application/cryptodesk-chart');if(from){event.preventDefault();p.onReorder(from,c.id);}}}>
   <span className="drag-handle" title="Drag header to reorder">⠿</span><select aria-label="Exchange" value={c.exchange} onChange={e=>{const exchange=e.target.value as Exchange;updateFeed({exchange,market:exchange==='dukascopy'?'forex':exchange==='hyperliquid'?'perpetual':'spot',instrument:exchange==='dukascopy'?'EURUSD':exchange==='coinbase'?'BTC-USD':exchange==='hyperliquid'||exchange==='freecryptoapi'?'BTC':'BTCUSDT'});}}><option value="binance">Binance</option><option value="bybit">Bybit</option><option value="coinbase">Coinbase</option><option value="dukascopy">Dukascopy</option><option value="hyperliquid">Hyperliquid</option><option value="freecryptoapi">FreeCryptoAPI</option></select>
   <AssetPicker placement="chart" exchange={c.exchange} choices={choices} selected={`${c.market}|${c.instrument}`} label={selectedInstrument} title={`${selectedInstrument} · ${marketLabel(c.market)}${calculated?' · Calculated':jforex?' · Bid':''}`} loading={catalogLoading} empty={catalogError?'Instrument discovery failed. Retry discovery above.':'No available instruments'} onSelect={id=>{const instrument=products.find(item=>`${item.market}|${item.nativeId}`===id);if(instrument)updateFeed({instrument:instrument.nativeId,market:instrument.market,...(isSyntheticFamily({exchange:c.exchange,instrument:instrument.nativeId},instrument.providerMetadata)&&!['1d','1w'].includes(c.timeframe)?{timeframe:'1d' as const}:{})});}} notice={<>{jforex&&<p className="catalog-note">All available instruments from the connected JForex account · Bid prices. Synthetic Instruments also include approximate, non-tradable D1/W1 calculations.{products.length>0&&!catalogError&&<> · Saved list <button type="button" className="text-button" onClick={retryDiscovery}>Refresh list</button></>}</p>}{c.exchange==='freecryptoapi'&&<p className="catalog-note">Aggregated crypto prices in USD · Daily candles follow Europe/Istanbul days · No executable Bid/Ask · API key in Settings → FreeCryptoAPI · Intraday access depends on your subscription.</p>}{hyperliquid&&<p className="catalog-note">Spot and perpetual markets, including builder DEXs · Trade candles · Native history: latest 5,000 bars · Monday weeks derived from daily · Live Bid / Ask</p>}{catalogWarning&&<div className="catalog-warning" role="alert">{catalogWarning}<button type="button" onClick={retryDiscovery}>Retry discovery</button></div>}{catalogError&&<div className="inline-error" role="alert">{catalogError}{products.length>0&&' · The saved list remains available.'}<button type="button" onClick={retryDiscovery}>Retry discovery</button></div>}</>}/><span className="market-label" aria-label="Selected market">{marketLabel(c.market)}</span>{family&&<span className="market-label" aria-label="Instrument category">{SYNTHETIC_CATEGORY}</span>}
   <div className="timeframe-buttons" role="group" aria-label="Timeframe">{!chartPeriods.includes(c.timeframe)&&<span aria-label="Saved native timeframe" title="Restored native timeframe; new family selections use D1 or W1.">{c.timeframe} (saved)</span>}{chartPeriods.map(i=><button key={i} type="button" aria-label={`Timeframe ${i}`} aria-pressed={c.timeframe===i} className={c.timeframe===i?'selected':''} onClick={()=>{if(c.timeframe!==i)updateFeed({timeframe:i});}}>{i}</button>)}</div>
   <select className="indicator-select" aria-label="Indicators" title={(c.indicators?.length??0)>=12?'Maximum 12 indicators per chart':'Add an indicator'} value="" disabled={(c.indicators?.length??0)>=12} onChange={event=>{if(event.target.value)setIndicatorDialog({type:event.target.value as IndicatorType});}}><IndicatorOptions rangesDisabled={!isIntradayPeriod(c.timeframe)}/></select><span className="toolbar-spacer"/>
   <button className={`icon ${c.showVolume&&!volumeUnavailable?'selected':''}`} disabled={volumeUnavailable} title={calculated?'Volume is unavailable for calculated ratios':c.exchange==='freecryptoapi'?'Volume is unavailable for FreeCryptoAPI OHLC':'Toggle volume'} aria-label="Toggle volume" onClick={()=>p.onChange({showVolume:!c.showVolume})}>Vol</button><button className="icon" title="Toggle candlestick / line" aria-label="Chart style" onClick={()=>p.onChange({chartType:c.chartType==='line'?'candlestick':'line'})}>{c.chartType==='line'?'⌁':'▥'}</button><button className={`icon ${c.priceScale.mode==='log'?'selected':''}`} aria-label="Toggle logarithmic scale" onClick={()=>p.onChange({priceScale:{...c.priceScale,mode:c.priceScale.mode==='log'?'linear':'log'}})}>Log</button><button className="icon" aria-label="Autoscale price" title="Autoscale price" onClick={()=>p.onChange({priceScale:{...c.priceScale,autoScale:true,manualRange:null}})}>A</button><button className="icon" aria-label="Return to live" title="Return to live" onClick={returnLive}>→|</button><button className="icon" aria-label={p.maximized?'Restore chart':'Maximize chart'} onClick={p.onMaximize}>{p.maximized?'⊡':'⛶'}</button><button type="button" className="icon danger chart-close" aria-label="Remove chart" title={p.canRemove?'Remove chart':'Keep at least one chart'} disabled={!p.canRemove} onClick={p.onRemove}><span aria-hidden="true">×</span></button>
  </header>
  <DrawingToolbar tool={drawingTool} moving={movingDrawing} resizing={resizingDrawing} selected={!!selectedDrawing} selectedType={visibleDrawings.find(drawing=>drawing.id===selectedDrawing)?.type} count={visibleDrawings.length} total={c.drawings?.length??0} onDelete={()=>drawingLayer.current?.deleteSelected()} onTool={tool=>{drawingLayer.current?.setTool(tool);setDrawingTool(tool);}} onUndo={()=>{drawingLayer.current?.setTool(null);setDrawingTool(null);const last=visibleDrawings.at(-1);if(last)p.onChange({drawings:(c.drawings??[]).filter(drawing=>drawing.id!==last.id)});}} onClear={()=>{drawingLayer.current?.setTool(null);setDrawingTool(null);p.onChange({drawings:(c.drawings??[]).filter(drawing=>!matchesDrawing(drawing,c))});}}/>
  {!!c.indicators?.length&&<div className="indicator-list" aria-label="Applied indicators">{c.indicators.map(indicator=><span className="indicator-chip" key={indicator.id} data-indicator-type={indicator.type}><button className="indicator-edit" style={{borderLeftColor:indicator.color}} aria-label={`Edit ${indicatorLabel(indicator)}`} title={barCount<indicatorWarmupBars(indicator,c.timeframe)?`${barCount} bars loaded; ${indicatorWarmupBars(indicator,c.timeframe)} required. ${warming?'Loading older history…':warmupError||'Waiting for market history.'}`:'Edit indicator parameters'} onClick={()=>setIndicatorDialog({type:indicator.type,existing:indicator})}>{indicatorLabel(indicator)}{isCalendarRange(indicator.type)&&!isIntradayPeriod(c.timeframe)&&<span className="indicator-warmup"> · intraday only</span>}{barCount<indicatorWarmupBars(indicator,c.timeframe)&&<span className="indicator-warmup"> · needs {indicatorWarmupBars(indicator,c.timeframe)} bars</span>}</button><button className="indicator-remove" aria-label={`Remove ${indicatorLabel(indicator)}`} title="Remove indicator" onClick={()=>p.onChange({indicators:(c.indicators??[]).filter(value=>value.id!==indicator.id)})}>×</button></span>)}{warmupError&&barCount<warmupBars&&<button className="text-button indicator-history-retry" title={warmupError} aria-label="Retry indicator history" onClick={()=>setWarmupReady(value=>value+1)}>Retry history</button>}</div>}
  {indicatorDialog&&<IndicatorDialog key={indicatorDialog.existing?.id??indicatorDialog.type} {...indicatorDialog} onClose={()=>setIndicatorDialog(null)} onSave={indicator=>{const configs=options.current.config.indicators??[],current=indicatorLayer.current?.capturePaneLayout(configs)??configs;p.onChange({indicators:indicatorDialog.existing?current.map(value=>value.id===indicator.id?{...indicator,...(value.paneStretchFactor!==undefined?{paneStretchFactor:value.paneStretchFactor}:{})}:value):[...current,indicator]});setIndicatorDialog(null);}}/>}

  <div className="chart-plot" onPointerLeave={()=>leavePlot.current()} onPointerCancel={()=>leavePlot.current()}>
  <div className="chart-canvas" ref={host} data-testid="chart-canvas"/>
  <div className="chart-readout-overlay">
   <div className="ohlcv" ref={readoutHost} aria-label="OHLCV" onWheel={event=>event.stopPropagation()} data-readout-time={crosshairTime.current??readout?.time??''}>{calculated?<span className="quote-type" aria-label="Calculated instrument" title={[metadata?.providerMetadata?.formula,metadata?.providerMetadata?.observationResolution].filter(Boolean).join(' · ')}>{calculatedLabel}</span>:jforex&&<span className="quote-type" aria-label="Price side">Bid</span>}{readout?<>{!calculated&&(readout.synthetic||readout.approximate)&&<span className="quote-type" aria-label="Approximate history">Calculated · Approximate history</span>}<span>O <b>{price(readout.open)}</b></span><span>H <b>{price(readout.high)}</b></span><span>L <b>{price(readout.low)}</b></span><span>C <b className={Number(readout.close)>=Number(readout.open)?'up':'down'}>{price(readout.close)}</b></span>{c.showVolume&&!calculated&&!readout.volumeUnavailable&&<span>V <b>{Number(readout.volume).toLocaleString('en-US',{maximumSignificantDigits:8})}</b> {metadata?.providerMetadata?.volumeUnit||(jforex?'provider units':metadata?.baseAsset||'base')}</span>}</>:<span className="muted">{selectedInstrument} · {c.timeframe} · awaiting {calculated?'downloaded calculated history':jforex?'JForex data':'public market data'}</span>}{indicatorValues.map(item=><span key={`${item.indicatorId}:${item.component}`} data-indicator-id={item.indicatorId} data-component={item.component} title={item.label}>{item.label} <b>{formatIndicatorValue(item.value)}</b></span>)}{readout?.quality!=='authoritative'&&<span className="quality">{readout?.quality}</span>}</div>
   <div className="chart-top-panels">
    <div className="chart-top-left">
   {jforex&&!calculated&&<DukascopyTradingHours instrument={metadata} loading={catalogLoading}/>}
   {c.exchange==='freecryptoapi'?<span>Aggregated USD prices · No executable Bid/Ask or volume</span>:<ChartQuoteLegend health={healthIdentity===keyOf(feedKey(c))?health:{state:'loading'}} price={price} calculated={calculated}/>}
  </div>
    <div className="chart-overlays">
  {(tradeLevels.length>0||tradeError)&&<aside className="chart-trade-levels" aria-label="Last trade levels">{tradeLevels.length>0&&<><div className="muted">Last trade</div><ul>{tradeLevels.map(level=><li key={level.id} className={level.kind}><span>{level.title}</span><strong>{price(level.price)}</strong></li>)}</ul></>}{tradeError&&<p role="status">Trade levels: {tradeError}</p>}</aside>}
  </div>
   </div>
  </div>
  {jforex&&!calculated&&<DukascopyMarginOverlay api={api} feedKey={feedKey(c)} trades={p.tradeRows}/>}
  {hyperliquid&&<HyperliquidMarginOverlay feedKey={feedKey(c)} instrument={metadata} loading={catalogLoading}/>}
  {(failed||(status==='loading'&&barCount===0))&&<div className={`chart-message ${barCount?'compact':''}`}><span className={`status-dot ${status}`}/><strong>{status==='loading'?(calculated?'Loading calculated candle data…':jforex?'Connecting to JForex Bid feed…':`Connecting to public ${c.market} feed…`):status}</strong>{health.reason&&<p>{health.reason}</p>}{calculated&&barCount===0&&status!=='loading'&&<p>Calculated charts use downloaded D1/W1 history. Download {selectedInstrument} in Screener, then retry.</p>}{status!=='loading'&&<button onClick={()=>setRetry(x=>x+1)}>Retry feed</button>}</div>}
  </div>
  <ChartTrading api={api} feedKey={feedKey(c)} target={host} quoteCurrency={metadata?.quoteAsset} health={health} providerMetadata={metadata?.providerMetadata}/>
  <footer className="chart-status" title={`Feed message: ${freshness(health.lastMessageAt)} · Last ${jforex?'quote':'trade'}: ${health.lastTradeAt?freshness(health.lastTradeAt):'unknown'} · ${warmupError||health.reason||''}`}><span className={`status-dot ${status}`}/><span title={health.reason}>{status}{health.reason?` · ${health.reason}`:''}</span><span className="toolbar-spacer"/><span>{warming?'Loading older history for indicators…':warmupError&&barCount<warmupBars?'More history needed for indicators':historyState||`${c.view.mode==='live'?'Following live':'Historical viewport'} · Feed ${freshness(health.lastMessageAt)}${jforex?'':` · trade ${health.lastTradeAt?freshness(health.lastTradeAt):'unknown'}`}`}</span>{jforex&&!calculated&&<span aria-label="Last quote">Quote {health.lastTradeAt?freshness(health.lastTradeAt):'unknown'}</span>}<span>{p.workspace.displayTimezone}</span></footer>
 </section>;
}
