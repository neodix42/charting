import {forwardRef,useEffect,useImperativeHandle,useMemo,useRef,useState} from 'react';
import type {ComparisonAsset,ComparisonBackend,ComparisonCatalog,ComparisonOverview,ComparisonResult,ComparisonView} from '../workspace/comparison';
import {comparisonColor,comparisonDate,comparisonExchange,comparisonFeedIdentity,comparisonIdentity,comparisonLabel,comparisonOptionName,comparisonSelectionAsset,comparisonSelectionLabel,comparisonSeriesLabel,comparisonSource,ComparisonViewWriter,copyComparisonView,defaultComparisonView} from '../workspace/comparison';
import {errorText,type Market} from '../types';
import {AssetPicker} from './AssetPicker';
import {ComparisonChart,type ComparisonCursor} from './ComparisonChart';
import {ComparisonSnapshotPeriod,type SnapshotPeriodSelection} from './ComparisonSnapshotPeriod';
import {ComparisonRotation,type RotationSelection} from './ComparisonRotation';
import {comparisonThirdRiseTimes} from '../workspace/comparisonSignals';
import {rotationSourceID} from '../workspace/rotation';
import {ComparisonDailyMemory,comparisonClosedDay,comparisonMemoryKey} from '../workspace/comparisonCache';
import {ComparisonPercentageDailyShift} from './ComparisonPercentageDailyShift';
import {ComparisonStrategies} from './ComparisonStrategies';
import './Comparison.css';

export interface ComparisonHandle {flush():Promise<void>}
export const Comparison=forwardRef<ComparisonHandle,{api:ComparisonBackend;visible:boolean;suspended?:boolean}>(function Comparison({api,visible,suspended=false},ref){
 const [view,setView]=useState<ComparisonView>(defaultComparisonView),[weeksInput,setWeeksInput]=useState('4'),[ready,setReady]=useState(false),[loading,setLoading]=useState(false),[catalog,setCatalog]=useState<ComparisonCatalog|null>(null),[result,setResult]=useState<ComparisonResult|null>(null);
 const [section,setSection]=useState<'daily'|'shift'|'strategies'>('daily');
 const dailyVisible=visible&&section==='daily';
 const [layout,setLayout]=useState<'overview'|'single'>('overview'),[overview,setOverview]=useState<ComparisonOverview|null>(null),[endTime,setEndTime]=useState(0),[utcRefresh,setUtcRefresh]=useState(0);
 const [viewError,setViewError]=useState(''),[catalogError,setCatalogError]=useState(''),[loadError,setLoadError]=useState(''),[saveError,setSaveError]=useState(''),[reload,setReload]=useState(0),[catalogReload,setCatalogReload]=useState(0),[refresh,setRefresh]=useState(0);
 const [hiddenAssets,setHiddenAssets]=useState<ReadonlySet<string>>(()=>new Set()),[pickerSource,setPickerSource]=useState('all'),[sharedCursor,setSharedCursor]=useState<ComparisonCursor|null>(null);
 const [legendHover,setLegendHover]=useState<{owner:string;id:string}|null>(null);
 const [snapshotBusy,setSnapshotBusy]=useState(false),[snapshotError,setSnapshotError]=useState(''),[snapshotPeriod,setSnapshotPeriod]=useState<SnapshotPeriodSelection|null>(null);
 const snapshotLock=useRef(false),snapshotPeriodOrigin=useRef<HTMLButtonElement>(null);
 const [rotation,setRotation]=useState<RotationSelection|null>(null),rotationOrigin=useRef<HTMLButtonElement>(null);
 const mounted=useRef(false),draft=useRef(view),writer=useRef<ComparisonViewWriter|null>(null),epoch=useRef(0),request=useRef<string|null>(null);
 const memory=useRef(new ComparisonDailyMemory()),displayedKey=useRef<string|null>(null),refreshVersion=useRef(refresh),memoryAPI=useRef(api),catalogMemo=useRef<{api:ComparisonBackend;reload:number;day:number}|null>(null);
 const [catalogDay,setCatalogDay]=useState(0);
 // Pinned historical windows stay fixed when the latest UTC day changes.
 const automaticRefresh=endTime===0?utcRefresh:0;
 if(!writer.current)writer.current=new ComparisonViewWriter(async value=>{const saved=await api.SaveComparisonView(value);if(mounted.current)setSaveError('');return saved;},reason=>{if(mounted.current)setSaveError(errorText(reason));});
 useEffect(()=>{mounted.current=true;return()=>{mounted.current=false;epoch.current++;if(request.current)void api.CancelComparisonRequest(request.current).catch(()=>{});};},[]);
 useImperativeHandle(ref,()=>({flush:async()=>{
  if(ready&&layout==='single'){
   const weeks=Number(weeksInput);
   if(!Number.isInteger(weeks)||weeks<1||weeks>104)throw Error('Choose a whole number from 1 to 104 Comparison weeks.');
   if(weeks!==draft.current.weeks){const next={...draft.current,weeks};draft.current=next;setView(next);writer.current!.edit(next);}
  }
  await writer.current!.flush();
 }}),[ready,weeksInput,layout]);
 useEffect(()=>{
  if(!visible||ready)return;
  let active=true;setViewError('');
  void api.GetComparisonView().then(saved=>{if(active){const value=copyComparisonView(saved);draft.current=value;setView(value);setWeeksInput(String(value.weeks));setReady(true);}}).catch(reason=>{if(active)setViewError(errorText(reason));});
  return()=>{active=false;};
 },[visible,ready,reload,api]);
 useEffect(()=>{
  if(!visible||suspended)return;
  const day=comparisonClosedDay();
  if(catalogMemo.current?.api===api&&catalogMemo.current.reload===catalogReload&&catalogMemo.current.day===day)return;
  let active=true;setCatalogError('');
  void api.GetComparisonCatalog().then(value=>{if(active){catalogMemo.current={api,reload:catalogReload,day};setCatalog(value);setCatalogDay(day);}}).catch(reason=>{if(active)setCatalogError(errorText(reason));});
  return()=>{active=false;};
 },[visible,suspended,catalogReload,utcRefresh,api]);
 useEffect(()=>{
  if(!dailyVisible||suspended||!ready||!catalog||endTime===0&&catalogDay!==comparisonClosedDay())return;
  if(memoryAPI.current!==api||refreshVersion.current!==refresh){memory.current.clear();memoryAPI.current=api;refreshVersion.current=refresh;}
  const key=comparisonMemoryKey(view,layout,endTime||comparisonClosedDay(),catalog),cached=memory.current.get(key);
  if(cached){
   setLoadError('');setLoading(false);
   if(displayedKey.current!==key){if(cached.layout==='overview'){setOverview(cached.overview);setResult(null);}else{setResult(cached.result);setOverview(null);}displayedKey.current=key;}
   return;
  }
  const version=++epoch.current,id=`comparison-${crypto.randomUUID()}`;request.current=id;setLoadError('');
  displayedKey.current=null;
  setResult(null);setOverview(null);setSharedCursor(null);
  if(!view.assets.length){setLoading(false);request.current=null;return;}
  setLoading(true);
  const current=()=>mounted.current&&version===epoch.current;
  const selection=copyComparisonView(view);
  const pending=layout==='overview'?(endTime===0?api.GetComparisonOverview(id,selection):api.GetComparisonOverviewAt(id,selection,endTime)).then(value=>{if(current()){memory.current.remember(key,{layout:'overview',overview:value});displayedKey.current=key;setOverview(value);}}):(endTime===0?api.GetComparisonDailyChanges(id,selection):api.GetComparisonDailyChangesAt(id,selection,endTime)).then(value=>{if(current()){memory.current.remember(key,{layout:'single',result:value});displayedKey.current=key;setResult(value);}});
  void pending.then(()=>{if(current())setLoading(false);}).catch(reason=>{if(current()){setLoadError(errorText(reason));setLoading(false);}}).finally(()=>{if(request.current===id)request.current=null;});
  return()=>{epoch.current++;if(request.current===id)request.current=null;void api.CancelComparisonRequest(id).catch(()=>{});};
 },[dailyVisible,suspended,ready,catalog,catalogDay,view,layout,refresh,automaticRefresh,endTime,api]);
 useEffect(()=>{
  if(!visible||suspended||!ready)return;
  // Closed daily observations change only after the next UTC day boundary.
  const next=(Math.floor(Date.now()/86400000)+1)*86400000+5000;
  const timer=setTimeout(()=>setUtcRefresh(value=>value+1),next-Date.now());return()=>clearTimeout(timer);
 },[visible,suspended,ready,utcRefresh]);
 const edit=(patch:Partial<ComparisonView>)=>{const next={...draft.current,...patch};if(JSON.stringify(next)===JSON.stringify(draft.current))return;draft.current=next;setView(next);writer.current!.edit(next);};
 const toggleAsset=(symbol:string)=>{setSharedCursor(null);setLegendHover(null);setHiddenAssets(previous=>{const next=new Set(previous);if(next.has(symbol))next.delete(symbol);else next.add(symbol);return next;});};
 const moveCursor=(owner:string,position:Omit<ComparisonCursor,'owner'>|null)=>setSharedCursor(previous=>position?(previous?.owner===owner&&previous.time===position.time&&previous.id===position.id&&previous.normalizedY===position.normalizedY?previous:{owner,...position}):previous?.owner===owner?null:previous);
 const hoverLegend=(owner:string,id:string|null)=>setLegendHover(previous=>id===null?(previous?.owner===owner?null:previous):{owner,id});
 useEffect(()=>{setSharedCursor(null);},[visible,suspended,layout]);
 useEffect(()=>{setLegendHover(null);},[visible,suspended,layout,result,overview,snapshotPeriod,rotation]);
 useEffect(()=>{if(!visible||suspended){setSnapshotPeriod(null);setRotation(null);}},[visible,suspended]);
 const weeks=Number(weeksInput),invalidWeeks=!Number.isInteger(weeks)||weeks<1||weeks>104;
 const markets=catalog?.markets??catalog?.assets??[];
 const results=layout==='overview'?overview?.panels??[]:result?[result]:[];
 const riseDays=useMemo(()=>{
  const days=new Map<string,readonly number[]>();
  // A recently listed asset may have no twelve-week baseline. Use its longest
  // valid context, then share those exact dates across overlapping windows.
  const panels=layout==='overview'?[...(overview?.panels??[])].sort((a,b)=>b.weeks-a.weeks):result?[result]:[];
  for(const panel of panels)for(const series of panel.series){
   const id=comparisonIdentity(series.asset);
   if(!days.has(id)&&!series.error&&series.points.some(point=>point.pct!==null))days.set(id,comparisonThirdRiseTimes(series.points));
  }
  return days;
 },[layout,overview,result]);
 const day=86400,latestClosedTime=Math.floor(Date.now()/86400000)*day-day,through=endTime||results[0]?.lastClosedTime||latestClosedTime;
 const navigationDisabled=!ready||suspended||!view.assets.length,firstPossibleEnd=(layout==='overview'?12:view.weeks)*7*day;
 const advanceDate=()=>setEndTime(value=>{
  // A click can cross UTC midnight before the scheduled daily refresh runs.
  const latest=Math.floor(Date.now()/86400000)*day-day;
  return value===0||value+day>=latest?0:value+day;
 });
 const snapshotReady=ready&&!loading&&!suspended&&results.length===(layout==='overview'?4:1)&&results.every(panel=>panel.lastClosedTime===through&&(layout==='overview'||panel.weeks===view.weeks&&!invalidWeeks)&&panel.series.length===view.assets.length&&panel.series.every((series,index)=>comparisonIdentity(series.asset)===view.assets[index]));
 const snapshot=async()=>{if(snapshotLock.current||!snapshotReady)return;snapshotLock.current=true;setSnapshotBusy(true);setSnapshotError('');try{await api.ExportComparisonSnapshots(structuredClone(results));}catch(reason){if(mounted.current)setSnapshotError(errorText(reason));}finally{snapshotLock.current=false;if(mounted.current)setSnapshotBusy(false);}};
 const sourceFor=(id:string):ComparisonAsset|undefined=>{const asset=results.flatMap(panel=>panel.series).find(series=>comparisonIdentity(series.asset)===id)?.asset??[...markets,...(catalog?.assets??[])].find(asset=>comparisonIdentity(asset)===id);return asset?(asset.symbol===id&&id.includes('|')?{...asset,symbol:comparisonSelectionLabel(id)}:asset):comparisonSelectionAsset(id);};
 const selected=new Set(view.assets),selectedFeeds=new Set(view.assets.map(id=>sourceFor(id)).filter((asset):asset is ComparisonAsset=>!!asset).map(comparisonFeedIdentity).filter(id=>id!==undefined)),choices=markets.filter(asset=>!selected.has(comparisonIdentity(asset))&&!selectedFeeds.has(comparisonFeedIdentity(asset)??'')&&(pickerSource==='all'||asset.exchange===pickerSource)).map(asset=>({id:comparisonIdentity(asset),label:comparisonLabel(asset),ariaLabel:comparisonOptionName(asset),market:asset.market as Market,details:`${asset.name} · ${comparisonSource(asset)} · ${asset.nativeId}`,search:`${asset.symbol} ${asset.symbol==='TON'?'GRAM Toncoin':''} ${asset.name} ${asset.nativeId} ${asset.exchange}`}));
 const seriesErrors=result?.series.filter(series=>series.error)??[],hasData=result?.series.some(series=>!series.error&&series.points.some(point=>point.pct!==null));
 return <section hidden={!visible} inert={!!snapshotPeriod||!!rotation} className="comparison" data-layout={layout} role="tabpanel" id="comparison-panel" aria-labelledby="comparison-tab">
  <header className="comparison-heading"><div><span className="analysis-eyebrow">ASSET PERFORMANCE</span><h1>Comparison</h1><p>{section==='strategies'?'Backtest and analyze market-regime momentum strategies.':section==='shift'?'Compare monthly rolling momentum and closing prices.':layout==='overview'?'Compare asset performance over 2, 4, 8 and 12 weeks.':'Compare how assets have moved from the same starting close.'}</p></div><div className="comparison-subtabs" role="tablist" aria-label="Comparison sections"><button type="button" id="comparison-daily-tab" role="tab" aria-selected={section==='daily'} aria-controls="comparison-daily-panel" onClick={()=>setSection('daily')}>Daily change</button><button type="button" id="comparison-percentage-shift-tab" role="tab" aria-selected={section==='shift'} aria-controls="comparison-percentage-shift-panel" onClick={()=>setSection('shift')}>Ranked montly change</button><button type="button" id="comparison-strategies-tab" role="tab" aria-selected={section==='strategies'} aria-controls="comparison-strategies-panel" onClick={()=>setSection('strategies')}>Strategies</button></div></header>
  {viewError&&<p className="screener-error" role="alert">{viewError} <button type="button" onClick={()=>setReload(value=>value+1)}>Retry saved choices</button></p>}
  {saveError&&<p className="screener-error" role="alert">Could not save Comparison choices: {saveError} <button type="button" onClick={()=>void writer.current!.flush().catch(()=>{})}>Retry saving</button></p>}
  <div id="comparison-daily-panel" hidden={section!=='daily'} role="tabpanel" aria-labelledby="comparison-daily-tab">
   <div className="comparison-controls">
    <div className="comparison-main-controls">
    <div className="comparison-quick-weeks" role="group" aria-label="Comparison layout"><button type="button" aria-pressed={layout==='overview'} disabled={suspended} onClick={()=>setLayout('overview')}>Four charts</button><button type="button" aria-pressed={layout==='single'} disabled={suspended} onClick={()=>setLayout('single')}>Single chart</button></div>
    {layout==='single'&&<><label>Weeks<input type="number" aria-label="Comparison weeks" min={1} max={104} step={1} value={weeksInput} disabled={!ready||suspended} onChange={event=>setWeeksInput(event.target.value)} onBlur={()=>{if(!invalidWeeks&&weeks!==view.weeks)edit({weeks});}} onKeyDown={event=>{if(event.key==='Enter'&&!invalidWeeks&&weeks!==view.weeks){edit({weeks});event.currentTarget.blur();}}}/></label>
    <div className="comparison-quick-weeks" aria-label="Common comparison periods">{[1,2,4,8,12,26,52].map(value=><button type="button" key={value} aria-pressed={view.weeks===value} disabled={!ready||suspended} onClick={()=>{setWeeksInput(String(value));edit({weeks:value});}}>{value}w</button>)}</div></>}
    <AssetPicker exchange="hyperliquid" active={visible} choices={choices} selected="" label="Add asset" buttonLabel="Add comparison asset" panelLabel="Comparison assets" title={view.assets.length>=20?'Up to 20 assets can be compared':'Choose an exchange, market and quote for each asset'} notice={<div className="picker-market-filters" role="group" aria-label="Comparison data source"><button type="button" aria-pressed={pickerSource==='all'} onClick={()=>setPickerSource('all')}>All sources</button>{['hyperliquid','binance','bybit','coinbase'].map(source=><button type="button" key={source} aria-pressed={pickerSource===source} disabled={!markets.some(asset=>asset.exchange===source)} onClick={()=>setPickerSource(source)}>{comparisonExchange(source)}</button>)}</div>} loading={!catalog&&!catalogError} disabled={!ready||suspended||view.assets.length>=20} empty={catalogError?'Asset list unavailable':'All available assets are already selected'} onSelect={symbol=>edit({assets:[...draft.current.assets,symbol]})}/>
    <button type="button" disabled={!ready||loading||suspended||!view.assets.length||layout==='single'&&invalidWeeks} onClick={()=>{if(layout==='single'&&weeks!==view.weeks)edit({weeks});else setRefresh(value=>value+1);}}>Refresh</button>
    <button type="button" disabled={!snapshotReady||snapshotBusy} onClick={()=>void snapshot()}>{snapshotBusy?'Saving…':'Snapshot'}</button>
    <button ref={snapshotPeriodOrigin} type="button" disabled={!ready||!catalog||suspended||snapshotBusy||!view.assets.length||layout==='single'&&invalidWeeks} onClick={()=>setSnapshotPeriod({view:copyComparisonView(view),periods:layout==='overview'?[2,4,8,12]:[view.weeks],endTime:through})}>Snapshot period</button>
    <button ref={rotationOrigin} type="button" disabled={!ready||suspended} onClick={()=>{const assets=view.assets.flatMap(id=>{const asset=sourceFor(id);return asset?[{...asset,id:rotationSourceID(asset)??id}]:[];});setRotation({ids:view.assets.map(id=>{const asset=sourceFor(id);return asset?rotationSourceID(asset)??id:id;}),assets});}}>90-Day Rotation</button>
    </div>
    <div className="comparison-date-controls">
     <div className="comparison-quick-weeks comparison-date-navigation" role="group" aria-label="Comparison date navigation"><button type="button" disabled={navigationDisabled||through-day<firstPossibleEnd} onClick={()=>setEndTime(value=>(value||through)-day)}>Prev</button><button type="button" disabled={navigationDisabled||endTime===0||endTime>=latestClosedTime} onClick={advanceDate}>Next</button><button type="button" disabled={navigationDisabled} onClick={()=>{setRefresh(value=>value+1);setEndTime(0);}}>Today</button></div>
     <span className="comparison-end-date">Through {comparisonDate(through)} UTC</span>
    </div>
    {loading&&<span className="muted comparison-toolbar-status" role="status">Loading daily closes…</span>}
    {layout==='single'&&invalidWeeks&&<p className="comparison-input-error" role="alert">Choose a whole number from 1 to 104 weeks.</p>}
   </div>
   {snapshotError&&<p className="screener-error" role="alert">Snapshot failed: {snapshotError}</p>}
   <div className="comparison-assets" aria-label="Selected comparison assets">{view.assets.map(symbol=>{const asset=sourceFor(symbol);return <div className="comparison-asset" key={symbol} data-comparison-id={symbol}><i style={{background:comparisonColor(symbol)}}/><div><strong>{asset?comparisonLabel(asset):comparisonSelectionLabel(symbol)}</strong><small>{asset?comparisonSource(asset):catalogError?'Source unavailable':'Resolving source…'}</small></div><button type="button" aria-label={`Remove ${symbol.includes('|')?(asset?comparisonOptionName(asset):comparisonSelectionLabel(symbol)):symbol} from comparison`} disabled={!ready||suspended} onClick={()=>edit({assets:draft.current.assets.filter(value=>value!==symbol)})}>×</button></div>;})}</div>
   {catalogError&&<p className="screener-error" role="alert">{catalogError} <button type="button" onClick={()=>setCatalogReload(value=>value+1)}>Retry assets</button></p>}
   {catalog?.warnings.map(warning=><p className="comparison-warning" key={warning} role="status">{warning}</p>)}
   {loadError&&<p className="screener-error" role="alert">{loadError} <button type="button" onClick={()=>setRefresh(value=>value+1)}>Retry daily data</button></p>}
   {layout==='single'&&!!seriesErrors.length&&<ul className="comparison-series-errors" aria-label="Unavailable comparison assets">{seriesErrors.map(series=><li key={comparisonIdentity(series.asset)}><strong>{comparisonSeriesLabel(series.asset,result?.series.map(item=>item.asset)??[])}</strong> · {series.error}</li>)}</ul>}
   {layout==='single'&&result?.warnings.filter(warning=>!catalog?.warnings.includes(warning)).map(warning=><p className="comparison-warning" key={warning} role="status">{warning}</p>)}
   {layout==='single'&&dailyVisible&&!suspended&&result&&hasData&&<ComparisonChart result={result} cursor={sharedCursor} onCursorChange={moveCursor} legendHoverId={legendHover?.id} onLegendHover={hoverLegend} riseDays={riseDays} hiddenAssets={hiddenAssets} onToggleAsset={toggleAsset}/>}
   {layout==='overview'&&dailyVisible&&!suspended&&overview&&<div className="comparison-grid" aria-label="Comparison periods">{overview.panels.map(panel=>{
    const errors=panel.series.filter(series=>series.error),available=panel.series.some(series=>!series.error&&series.points.some(point=>point.pct!==null));
    return <section className="comparison-panel" key={panel.weeks} data-comparison-weeks={panel.weeks} aria-label={`${panel.weeks}-week comparison`}>
     {!!errors.length&&<ul className="comparison-series-errors" aria-label="Unavailable comparison assets">{errors.map(series=><li key={comparisonIdentity(series.asset)}><strong>{comparisonSeriesLabel(series.asset,panel.series.map(item=>item.asset))}</strong> · {series.error}</li>)}</ul>}
     {panel.warnings.filter(warning=>!catalog?.warnings.includes(warning)).map(warning=><p className="comparison-warning" key={warning} role="status">{warning}</p>)}
     {available?<ComparisonChart chartId={`weeks-${panel.weeks}`} title={`${panel.weeks} weeks`} fillAvailable result={panel} cursor={sharedCursor} onCursorChange={moveCursor} legendHoverId={legendHover?.id} onLegendHover={hoverLegend} riseDays={riseDays} hiddenAssets={hiddenAssets} onToggleAsset={toggleAsset}/>:<div className="comparison-empty"><h2>{panel.weeks} weeks</h2><p>No comparable daily data. Each asset needs a real closing price on {comparisonDate(panel.baselineTime)} UTC.</p></div>}
    </section>;
   })}</div>}
   {ready&&!view.assets.length&&<div className="comparison-empty"><h2>Add assets to compare</h2><p>Choose assets using Add asset. Your weeks selection will be kept.</p></div>}
   {layout==='single'&&ready&&!loading&&result&&!hasData&&!loadError&&<div className="comparison-empty"><h2>No comparable daily data</h2><p>Each asset needs a real closing price on {comparisonDate(result.baselineTime)} to share the same starting point.</p></div>}
  </div>
  {visible&&!suspended&&section==='shift'&&<ComparisonPercentageDailyShift api={api}/>}
  {visible&&!suspended&&section==='strategies'&&ready&&<ComparisonStrategies api={api} settings={view.strategies} onSettingsChange={strategies=>edit({strategies})}/>}
  {visible&&!suspended&&snapshotPeriod&&<ComparisonSnapshotPeriod api={api} selection={snapshotPeriod} origin={snapshotPeriodOrigin.current} onClose={()=>setSnapshotPeriod(null)}/>}
  {visible&&!suspended&&rotation&&<ComparisonRotation api={api} selection={rotation} origin={rotationOrigin.current} onClose={()=>setRotation(null)}/>}
 </section>;
});
