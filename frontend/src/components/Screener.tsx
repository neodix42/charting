import {forwardRef,useEffect,useImperativeHandle,useRef,useState} from 'react';
import type {Backend,ScreenerCatalog,ScreenerDataSource,ScreenerDownloadDataSource,ScreenerInstrument,ScreenerInfo,ScreenerView,SyntheticSource} from '../types';
import {errorText} from '../types';
import {initialScreenerView,normalizeScreenerView,ScreenerViewWriter,syntheticSourceLabel} from '../workspace/screenerView';
import {ScreenerEnrichment} from './ScreenerEnrichment';
import {ScreenerAnalysis,type ScreenerAnalysisHandle} from './ScreenerAnalysis';
import {ScreenerLiveAlerts,type ScreenerLiveAlertsHandle} from './ScreenerLiveAlerts';
import {ScreenerOvernight} from './ScreenerOvernight';
import type {SavedConditionRename} from '../workspace/screenerAnalysis';
import './ScreenerDownloads.css';
import {FREECRYPTOAPI_CONFIGURED} from '../bridge/instruments';
import {calculatedLabel,isCalculatedSymbol,isSyntheticDownloadInstrument,isSyntheticSymbol,SYNTHETIC_CATEGORY,supportedDownloadPeriods} from '../workspace/syntheticInstruments';

const downloadPageSize=10;
const viewReadTimeoutMs=15000;
const catalogReadTimeoutMs=6*60*1000; // Allow the backend's full provider discovery deadline.
const marketCapReadTimeoutMs=3*60*1000;
const marketCapLimits=[20,50,100] as const;
type MarketCapLimit=(typeof marketCapLimits)[number];
type MarketCapRanking={limit:MarketCapLimit}&({status:'loading'}|{status:'ready';ids:string[]}|{status:'failed';error:string});
type DownloadFilter='all'|'queued'|'running'|'completed'|'failed'|'cancelled';
type ScreenerTab='analysis'|'downloader'|'enrichment'|'live-alerts';
const downloadSources:ScreenerDataSource[]=['dukascopy','hyperliquid','freecryptoapi'];
const sourceLabel=(source:ScreenerDataSource)=>({dukascopy:'Dukascopy',hyperliquid:'Hyperliquid',freecryptoapi:'FreeCryptoAPI'})[source];
const selectionKey=(source:ScreenerDataSource,id:string)=>`${source}|${id}`;
interface DownloadInstrument extends ScreenerInstrument {dataSource:ScreenerDataSource;selectionID:string}
interface DownloadCatalog {version:string;timeframes:string[];groups:Array<{name:string;collapseName:string;dataSource:ScreenerDataSource;instruments:DownloadInstrument[]}>}
function combineCatalogs(entries:Array<{dataSource:ScreenerDataSource;catalog:ScreenerCatalog}>,all:boolean):DownloadCatalog {
 return {version:all?entries.map(({dataSource,catalog})=>`${sourceLabel(dataSource)} ${catalog.version}`).join(' · '):entries[0].catalog.version,
  timeframes:entries[0].catalog.timeframes.filter(timeframe=>entries.every(entry=>entry.catalog.timeframes.includes(timeframe))),
  groups:entries.flatMap(({dataSource,catalog})=>catalog.groups.map(group=>({
   name:all?`${sourceLabel(dataSource)} · ${group.name}`:group.name,collapseName:group.name,dataSource,
   instruments:group.instruments.map(instrument=>({...instrument,...(group.name===SYNTHETIC_CATEGORY?{category:SYNTHETIC_CATEGORY}:{}),dataSource,selectionID:selectionKey(dataSource,instrument.id)}))
  })))};
}

function readDownloader<T>(read:()=>Promise<T>,timeoutMs:number,timeoutMessage:string,success:(value:T)=>void,failure:(error:unknown)=>void){
 let active=true;
 const stop=()=>{active=false;clearTimeout(timer);};
 const fail=(error:unknown)=>{if(active){stop();failure(error);}};
 const timer=setTimeout(()=>fail(Error(timeoutMessage)),timeoutMs);
 void Promise.resolve().then(async()=>{
  if(!active)return;
  const value=await read();
  if(active){success(value);stop();}
 }).catch(fail);
 return stop;
}

function Selection({label,checked,partial,disabled,onChange}:{label:string;checked:boolean;partial:boolean;disabled?:boolean;onChange(value:boolean):void}){
 const input=useRef<HTMLInputElement>(null);
 useEffect(()=>{if(input.current)input.current.indeterminate=partial;},[partial]);
 return <label className="screener-selection"><input ref={input} type="checkbox" aria-label={label} checked={checked} disabled={disabled} onChange={event=>onChange(event.target.checked)}/><span>{label}</span></label>;
}

export interface ScreenerHandle {flush():Promise<void>}
export const Screener=forwardRef<ScreenerHandle,{api:Backend;visible:boolean}>(function Screener({api,visible},ref){
 const [tab,setTab]=useState<ScreenerTab>('analysis'),[catalog,setCatalog]=useState<DownloadCatalog|null>(null),[info,setInfo]=useState<ScreenerInfo|null>(null);
 const [view,setView]=useState<ScreenerView>(initialScreenerView),[viewReady,setViewReady]=useState(false),[restoreError,setRestoreError]=useState<string|null>(null),[saveError,setSaveError]=useState(''),[viewReload,setViewReload]=useState(0),[query,setQuery]=useState('');
 const viewAvailable=viewReady||restoreError!==null;
 const draft=useRef(view),writer=useRef<ScreenerViewWriter|null>(null);
 const analysis=useRef<ScreenerAnalysisHandle>(null);
 const liveAlerts=useRef<ScreenerLiveAlertsHandle>(null);
 const [renamedCondition,setRenamedCondition]=useState<SavedConditionRename>();
 const conditionRenamed=async(rename:SavedConditionRename)=>{
  setRenamedCondition(rename);
  try{await liveAlerts.current?.conditionRenamed(rename);}catch(error){throw Error(`Condition was renamed, but Live Alerts could not be updated: ${errorText(error)}`);}
 };
 const dataSource=view.dataSource??'dukascopy',isHyperliquid=dataSource==='hyperliquid',isFreeCryptoAPI=dataSource==='freecryptoapi',isAll=dataSource==='all',sourceName=isAll?'All data sources':sourceLabel(dataSource as ScreenerDataSource);
 const collapsed=new Set(view.collapsedCategories),{timeframe,from,to}=view;
 const [freeConfigured,setFreeConfigured]=useState(false);
 const [marketCapRanking,setMarketCapRanking]=useState<MarketCapRanking|null>(null);
 const stopMarketCapRead=useRef<(()=>void)|null>(null);
 const ranking=isFreeCryptoAPI?marketCapRanking:null;
 const selectMarketCap=(limit:MarketCapLimit|null)=>{
  stopMarketCapRead.current?.();
  if(limit===null){stopMarketCapRead.current=null;setMarketCapRanking(null);return;}
  setMarketCapRanking({limit,status:'loading'});
  stopMarketCapRead.current=readDownloader(()=>api.GetFreeCryptoAPIMarketRanks(limit),marketCapReadTimeoutMs,'Loading the FreeCryptoAPI market-cap ranking timed out.',ids=>{
   stopMarketCapRead.current=null;setMarketCapRanking({limit,status:'ready',ids});
  },error=>{stopMarketCapRead.current=null;setMarketCapRanking({limit,status:'failed',error:errorText(error)});});
 };
 const [catalogError,setCatalogError]=useState(''),[infoError,setInfoError]=useState(''),[actionError,setActionError]=useState(''),[busy,setBusy]=useState(false),[retry,setRetry]=useState(0);
 const sectionNavigation=useRef(0),[sectionError,setSectionError]=useState('');
 const selectSection=async(next:ScreenerTab)=>{
  const request=++sectionNavigation.current;if(next===tab)return;
  try{if(tab==='analysis')await analysis.current?.flushDraft();if(request===sectionNavigation.current&&alive.current){setTab(next);setSectionError('');}}
  catch(error){if(request===sectionNavigation.current&&alive.current)setSectionError(`Could not save before leaving Analysis: ${errorText(error)}`);}
 };
 const [downloadFilter,setDownloadFilter]=useState<DownloadFilter>('all'),[downloadPage,setDownloadPage]=useState(0);
 const alive=useRef(false),lifetime=useRef(0),epoch=useRef(0),actionBusy=useRef(false),overnightWrite=useRef<Promise<void>|null>(null);
 if(!writer.current)writer.current=new ScreenerViewWriter(value=>api.SaveScreenerView(value),error=>{if(alive.current)setSaveError(errorText(error));});
 useImperativeHandle(ref,()=>({flush:async()=>{await overnightWrite.current;await writer.current!.flush();await analysis.current?.flush();await liveAlerts.current?.flush();}}),[]);
 useEffect(()=>{alive.current=true;lifetime.current++;return ()=>{alive.current=false;lifetime.current++;};},[]);
 useEffect(()=>{
  if(!visible||viewReady)return;
  return readDownloader(()=>api.GetScreenerView(),viewReadTimeoutMs,'Loading saved Screener choices timed out.',value=>{
   const next=normalizeScreenerView({...value,to:initialScreenerView().to});
   if(next.dataSource!==draft.current.dataSource){setCatalog(null);setCatalogError('');setQuery('');}
   draft.current=next;setView(next);setViewReady(true);setRestoreError(null);
  },error=>setRestoreError(errorText(error)));
 },[api,visible,viewReady,viewReload]);
 const changeView=(patch:Partial<ScreenerView>)=>{
  const next={...draft.current,...patch};draft.current=next;setView(next);
  // Persist edits only after the saved choices have been read successfully.
  if(viewReady){setSaveError('');writer.current!.edit(next);}
 };
 const selectSource=(next:ScreenerDownloadDataSource)=>{
  if(next===dataSource)return;
  setCatalog(null);setCatalogError('');setQuery('');
  changeView({dataSource:next,...((next==='hyperliquid'||next==='all')&&!['h1','d1','w1'].includes(timeframe)?{timeframe:'d1'}:{})});
 };
 useEffect(()=>{
  if(!visible||!viewAvailable||tab!=='downloader')return;
  const today=initialScreenerView().to;
  if(draft.current.to!==today)changeView({to:today});
 },[visible,viewAvailable,tab]);
 useEffect(()=>{
  if(!visible||!viewAvailable)return;
  setCatalog(null);setCatalogError('');
  return readDownloader(async()=>{
   const configured=isAll||dataSource==='freecryptoapi'?(await api.GetFreeCryptoAPISettings()).configured:false;
   const sources=isAll?downloadSources.filter(source=>source!=='freecryptoapi'||configured):[dataSource as ScreenerDataSource];
   const entries=await Promise.all(sources.map(async source=>{
    try{return {dataSource:source,catalog:await (source!=='dukascopy'?api.GetScreenerCatalogForSource(source):api.GetScreenerCatalog())};}
    catch(error){throw Error(`${sourceLabel(source)} discovery failed: ${errorText(error)}`);}
   }));
   return {configured,catalog:combineCatalogs(entries,isAll)};
  },catalogReadTimeoutMs,`Loading ${sourceName} instruments timed out.`,value=>{
   if(dataSource===draft.current.dataSource){setFreeConfigured(value.configured);setCatalog(value.catalog);}
  },error=>{if(dataSource===draft.current.dataSource)setCatalogError(errorText(error));});
 },[api,visible,retry,viewAvailable,dataSource,isAll,sourceName]);
 useEffect(()=>{
  const configured=()=>{selectMarketCap(null);setRetry(value=>value+1);};
  window.addEventListener(FREECRYPTOAPI_CONFIGURED,configured);
  return ()=>{window.removeEventListener(FREECRYPTOAPI_CONFIGURED,configured);stopMarketCapRead.current?.();};
 },[]);
 useEffect(()=>{
  if(!visible)return;
  let active=true,timer:ReturnType<typeof setTimeout>|undefined;
  const read=async()=>{
   const version=epoch.current;
   try{if(!actionBusy.current){const value=await api.GetScreener();if(active&&version===epoch.current){setInfo(value);setInfoError('');}}}
   catch(error){if(active&&version===epoch.current)setInfoError(errorText(error));}
   finally{if(active)timer=setTimeout(()=>void read(),750);}
  };
  void read();return ()=>{active=false;if(timer)clearTimeout(timer);};
 },[api,visible,retry]);
 const rankOrder=new Map((ranking?.status==='ready'?ranking.ids:[]).map((id,index)=>[id,index]));
 const instrumentGroups=ranking?catalog?.groups.map(group=>({...group,instruments:group.instruments
  .filter(instrument=>rankOrder.has(instrument.id))
  .sort((left,right)=>rankOrder.get(left.id)!-rankOrder.get(right.id)!)})):catalog?.groups;
 const instruments=instrumentGroups?.flatMap(group=>group.instruments)??[],working=!!info?.active||(info?.jobs.some(job=>job.status==='queued'||job.status==='running')??false);
 const savedSelections={dukascopy:new Set(view.symbols),hyperliquid:new Set(view.hyperliquidSymbols??[]),freecryptoapi:new Set(view.freecryptoapiSymbols??[])};
 const selected=new Set(instruments.filter(instrument=>savedSelections[instrument.dataSource].has(instrument.id)).map(instrument=>instrument.selectionID));
 const selectedBySource=downloadSources.map(source=>({dataSource:source,symbols:instruments.filter(instrument=>instrument.dataSource===source&&selected.has(instrument.selectionID)).map(instrument=>instrument.id)}));
 const selectedAssets=instruments.filter(instrument=>selected.has(instrument.selectionID));
 const periodChoices=supportedDownloadPeriods(catalog?.timeframes??['d1'],selectedAssets),periodKey=JSON.stringify(periodChoices);
 const hasSyntheticSelection=selectedAssets.some(instrument=>instrument.dataSource==='dukascopy'&&isSyntheticDownloadInstrument(instrument));
 useEffect(()=>{if(viewAvailable&&catalog&&!working&&!busy&&periodChoices.length&&!periodChoices.includes(timeframe))changeView({timeframe:periodChoices.includes('d1')?'d1':periodChoices[0]});},[viewAvailable,viewReady,catalog,working,busy,timeframe,periodKey]);
 const requiresDukascopy=dataSource==='dukascopy'||isAll&&selectedBySource[0].symbols.length>0;
 const downloaded=new Set(info?.downloadedSymbols??[]),downloadedIDs=instruments.filter(instrument=>downloaded.has(instrument.id)).map(instrument=>instrument.selectionID);
 const selectedDownloaded=downloadedIDs.filter(id=>selected.has(id)).length,onlyDownloaded=downloadedIDs.length>0&&selectedDownloaded===downloadedIDs.length&&selected.size===downloadedIDs.length;
 const downloads=info?.jobs??[],filteredDownloads=downloads.filter(job=>downloadFilter==='all'||job.status===downloadFilter);
 const lastDownloadPage=Math.max(0,Math.ceil(filteredDownloads.length/downloadPageSize)-1),currentDownloadPage=Math.min(downloadPage,lastDownloadPage);
 const visibleDownloads=filteredDownloads.slice(currentDownloadPage*downloadPageSize,(currentDownloadPage+1)*downloadPageSize);
 useEffect(()=>{setDownloadPage(page=>Math.min(page,lastDownloadPage));},[lastDownloadPage]);
 const selectSymbols=(keys:string[])=>{
  const patch:Partial<ScreenerView>={},selection=new Set(keys);
  if(dataSource==='dukascopy'||isAll)patch.symbols=instruments.filter(instrument=>instrument.dataSource==='dukascopy'&&selection.has(instrument.selectionID)).map(instrument=>instrument.id);
  if(isHyperliquid||isAll){patch.hyperliquidSymbols=instruments.filter(instrument=>instrument.dataSource==='hyperliquid'&&selection.has(instrument.selectionID)).map(instrument=>instrument.id);patch.hyperliquidSelectionInitialized=true;}
  if(isFreeCryptoAPI||isAll){
   const freeInstruments=instruments.filter(instrument=>instrument.dataSource==='freecryptoapi');
   const selectedFree=freeInstruments.filter(instrument=>selection.has(instrument.selectionID)).map(instrument=>instrument.id);
   const scopedIDs=new Set(freeInstruments.map(instrument=>instrument.id));
   const savedOutsideRanking=ranking?(draft.current.freecryptoapiSymbols??[]).filter(id=>!scopedIDs.has(id)):[];
   patch.freecryptoapiSymbols=[...savedOutsideRanking,...selectedFree];patch.freecryptoapiSelectionInitialized=true;
  }
  changeView(patch);
 };
 const changeSelection=(keys:string[],checked:boolean)=>{
  const saved={dukascopy:new Set(draft.current.symbols),hyperliquid:new Set(draft.current.hyperliquidSymbols??[]),freecryptoapi:new Set(draft.current.freecryptoapiSymbols??[])},assets=new Map(instruments.map(instrument=>[instrument.selectionID,instrument]));
  for(const key of keys){const instrument=assets.get(key);if(instrument){const selection=saved[instrument.dataSource];if(checked)selection.add(instrument.id);else selection.delete(instrument.id);}}
  changeView({...dataSource==='dukascopy'||isAll?{symbols:[...saved.dukascopy]}:{},...isHyperliquid||isAll?{hyperliquidSymbols:[...saved.hyperliquid],hyperliquidSelectionInitialized:true}:{},...dataSource==='freecryptoapi'||isAll?{freecryptoapiSymbols:[...saved.freecryptoapi],freecryptoapiSelectionInitialized:true}:{}});
 };
 useEffect(()=>{if(viewAvailable&&(isHyperliquid||isAll)&&catalog&&!view.hyperliquidSelectionInitialized)changeView({hyperliquidSymbols:catalog.groups.filter(group=>group.dataSource==='hyperliquid').flatMap(group=>group.instruments.map(instrument=>instrument.id)),hyperliquidSelectionInitialized:true});},[viewAvailable,viewReady,isHyperliquid,isAll,catalog,view.hyperliquidSelectionInitialized]);
 useEffect(()=>{if(viewAvailable&&(dataSource==='freecryptoapi'||isAll)&&catalog&&!view.freecryptoapiSelectionInitialized&&catalog.groups.some(group=>group.dataSource==='freecryptoapi'))changeView({freecryptoapiSymbols:catalog.groups.filter(group=>group.dataSource==='freecryptoapi').flatMap(group=>group.instruments.map(instrument=>instrument.id)),freecryptoapiSelectionInitialized:true});},[viewAvailable,viewReady,dataSource,isAll,catalog,view.freecryptoapiSelectionInitialized]);
 const run=async(operation:()=>Promise<ScreenerInfo>,propagateError=false)=>{
  if(actionBusy.current)return;
  const session=lifetime.current;actionBusy.current=true;epoch.current++;setBusy(true);setActionError('');
  try{const value=await operation();if(alive.current&&session===lifetime.current){setInfo(value);setInfoError('');}}
  catch(error){if(alive.current&&session===lifetime.current)setActionError(errorText(error));if(propagateError)throw error;}
  finally{if(alive.current&&session===lifetime.current){actionBusy.current=false;setBusy(false);}}
 };
 const configureOvernight=(enabled:boolean)=>{
  if(actionBusy.current)return;
  const operation=run(()=>api.ConfigureScreenerOvernightDownloads(enabled),true);
  overnightWrite.current=operation;
  void operation.finally(()=>{if(overnightWrite.current===operation)overnightWrite.current=null;}).catch(()=>{});
 };
 const search=query.trim().toLowerCase();
 const invalidDates=!from||!to||from>=to;
 return <section id="screener-panel" className="screener" role="tabpanel" aria-label="Screener" hidden={!visible}>
  <div className="screener-heading"><div><h1>Screener</h1><p>Historical market data from Dukascopy, Hyperliquid and FreeCryptoAPI</p></div><div role="tablist" aria-label="Screener sections" className="screener-subtabs"><button id="screener-analysis-tab" role="tab" aria-controls="screener-analysis" aria-selected={tab==='analysis'} onClick={()=>void selectSection('analysis')}>Analysis</button><button id="screener-downloader-tab" role="tab" aria-controls="screener-downloader" aria-selected={tab==='downloader'} onClick={()=>void selectSection('downloader')}>Downloader</button><button id="screener-enrichment-tab" role="tab" aria-controls="screener-enrichment" aria-selected={tab==='enrichment'} onClick={()=>void selectSection('enrichment')}>Enrichment</button><button id="screener-live-alerts-tab" role="tab" aria-controls="screener-live-alerts" aria-selected={tab==='live-alerts'} onClick={()=>void selectSection('live-alerts')}>Live Alerts</button></div></div>
  {sectionError&&<div className="screener-error" role="alert">{sectionError}</div>}
  <div id="screener-analysis" role="tabpanel" aria-labelledby="screener-analysis-tab" hidden={tab!=='analysis'} className="screener-analysis"><ScreenerAnalysis ref={analysis} api={api} visible={visible&&tab==='analysis'} onConditionRenamed={conditionRenamed}/></div>
  <div id="screener-enrichment" role="tabpanel" aria-labelledby="screener-enrichment-tab" hidden={tab!=='enrichment'}><ScreenerEnrichment api={api} visible={visible&&tab==='enrichment'} timeframes={['tick','s1','m1','m5','m15','m30','h1','h4','d1','w1','mn1']}/></div>
  <div id="screener-live-alerts" role="tabpanel" aria-labelledby="screener-live-alerts-tab" hidden={tab!=='live-alerts'}><ScreenerLiveAlerts ref={liveAlerts} api={api} visible={visible&&tab==='live-alerts'} renamedCondition={renamedCondition}/></div>
  <div id="screener-downloader" role="tabpanel" aria-labelledby="screener-downloader-tab" hidden={tab!=='downloader'}>
   {info?.overnight&&<ScreenerOvernight info={info.overnight} busy={busy} onToggle={configureOvernight}/>}
   {restoreError!==null&&<div className="screener-error" role="alert">{restoreError} Downloader choices apply for this session until saved choices are restored.<button type="button" disabled={working||busy} onClick={()=>setViewReload(value=>value+1)}>Retry restoring Screener choices</button></div>}
   {saveError&&<div className="screener-error" role="alert">{saveError}<button type="button" onClick={()=>void writer.current!.flush().then(()=>setSaveError('')).catch(error=>setSaveError(errorText(error)))}>Retry saving Screener choices</button></div>}
   {(catalogError||infoError||actionError||info?.error||info&&!info.runtimeAvailable&&requiresDukascopy)&&<div className="screener-error" role="alert">{actionError||catalogError||infoError||info?.error||(requiresDukascopy?info?.runtimeError:'')||'The Dukascopy downloader runtime is unavailable.'}{(catalogError||infoError||(!info?.runtimeAvailable&&requiresDukascopy))&&<button type="button" onClick={()=>setRetry(value=>value+1)}>Retry downloader</button>}</div>}
   <form className="screener-download-controls" aria-label="Download historical data" onSubmit={event=>{event.preventDefault();if(viewAvailable&&selected.size&&periodChoices.includes(timeframe)&&!invalidDates&&!working&&(!requiresDukascopy||info?.runtimeAvailable)&&!busy)void run(async()=>{await writer.current!.flush();const settings=await api.GetScreener();return api.StartScreenerDownload({...isAll?{dataSource:'all' as const,sourceSelections:selectedBySource.filter(selection=>selection.symbols.length),symbols:[]}:dataSource!=='dukascopy'?{dataSource:dataSource as ScreenerDataSource,symbols:selectedBySource.find(selection=>selection.dataSource===dataSource)?.symbols??[]}:{symbols:selectedBySource[0].symbols},...(hasSyntheticSelection?{syntheticSource:view.syntheticSource??'h1-close'}:{}),timeframe,from,to,concurrency:settings.concurrency});});}}>
    <label>Data source<select aria-label="Download data source" value={dataSource} disabled={!viewAvailable||working||busy} onChange={event=>selectSource(event.target.value as ScreenerDownloadDataSource)}><option value="dukascopy">Dukascopy</option><option value="hyperliquid">Hyperliquid</option><option value="freecryptoapi">FreeCryptoAPI</option><option value="all">All data sources</option></select></label>
    <label>Timeframe<select aria-label="Download timeframe" value={timeframe} disabled={!viewAvailable||!catalog||working||busy} onChange={event=>changeView({timeframe:event.target.value})}>{!periodChoices.includes(timeframe)&&<option value={timeframe} disabled>{timeframe} (saved)</option>}{periodChoices.map(value=><option key={value} value={value}>{value}</option>)}</select></label>
    {hasSyntheticSelection&&<label>Synthetic history source<select aria-label="Synthetic history source" value={view.syntheticSource??'h1-close'} disabled={!viewAvailable||working||busy} onChange={event=>changeView({syntheticSource:event.target.value as SyntheticSource})}><option value="h1-close">Fast — hourly observations</option><option value="ticks">Tick observations — slow</option></select></label>}
    <label>From (UTC)<input type="date" aria-label="Download from date" value={from} max={to||undefined} required disabled={!viewAvailable||working||busy} onChange={event=>changeView({from:event.target.value})}/></label>
    <label>To (UTC, exclusive)<input type="date" aria-label="Download to date" value={to} min={from||undefined} required disabled={!viewAvailable||working||busy} onChange={event=>changeView({to:event.target.value})}/></label>
    <button type="submit" className="primary" disabled={!viewAvailable||!selected.size||!periodChoices.includes(timeframe)||invalidDates||working||busy||(requiresDukascopy&&!info?.runtimeAvailable)||!catalog}>{busy&&!working?'Starting…':`Download ${selected.size||''} ${selected.size===1?'symbol':'symbols'}`}</button>
    {(working||info?.jobs.some(job=>job.status==='failed'))&&<button type="button" className="danger" disabled={busy} onClick={()=>void run(()=>api.CancelScreenerDownload())}>Cancel downloads</button>}
    {!info?.active&&(!info?.jobs.some(job=>(job.dataSource??'dukascopy')==='dukascopy'&&(job.status==='failed'||job.status==='queued'))||info?.runtimeAvailable)&&info?.jobs.some(job=>job.status==='failed'||job.status==='queued')&&<button type="button" disabled={busy} onClick={()=>void run(()=>api.ResumeScreenerDownload())}>Resume downloads</button>}
    {isAll&&<small className="screener-download-note" aria-label="Selected data sources">{selectedBySource.map(selection=>`${sourceLabel(selection.dataSource)}: ${selection.symbols.length} selected`).join(' · ')}. Selected Dukascopy symbols download first, then Hyperliquid, then FreeCryptoAPI. Sources with no selected symbols are skipped.</small>}
    <small className="screener-download-directory">CSV destination: <span>{info?.directory||'Loading…'}</span><span>Change the folder in Settings.</span></small>
    <small className="screener-download-note">Existing histories are reused by data source, symbol and timeframe. Download fetches only missing earlier or later ranges, preserves saved data, and recalculates applied indicators. Already covered ranges need no download.</small>
    {(dataSource==='dukascopy'||isAll)&&<small className="screener-download-note">Dukascopy requests share a queue: one request starts every 2 seconds across all workers. Waiting for a turn is normal; progress shows completed source files, requests ahead and estimated wait. More workers share this rate.</small>}
    {(isHyperliquid||isAll)&&<small className="screener-download-note">Hyperliquid retains the latest 5,000 candles per native interval: about 208 days at H1. If From precedes available history, the earliest available bar is used. Files start with hyperliquid; spot and perpetual markets stay separate.</small>}
    {(dataSource==='freecryptoapi'||isAll)&&<small className="screener-download-note">FreeCryptoAPI downloads crypto OHLC history and stores files with the freecryptoapi prefix. Daily candles follow Europe/Istanbul days. Intraday access requires the corresponding subscription: 1m/5m/15m history is limited to 15 days and 1h/4h to 1 year. {isAll&&!freeConfigured?'Configure an API key in Settings → FreeCryptoAPI to include this source.':''}</small>}
    {hasSyntheticSelection&&<small className="screener-download-note" aria-label="Synthetic instrument periods">Synthetic Instruments use D1 and W1. Fast mode builds approximate ratios from closed hourly BID observations; tick mode uses matching tick observations and is slower. Calculated ratios cannot be traded and have no volume. Existing histories and resumed jobs retain their original source.</small>}
    {timeframe==='w1'&&<small className="screener-download-note">Weekly bars start Monday at 00:00 UTC. Existing daily bars are reused; missing daily data is downloaded and kept alongside the weekly CSV.</small>}
    {catalog&&selected.size>0&&!periodChoices.length&&<small role="alert" className="screener-date-error">Selected instruments have no common supported timeframe.</small>}
    {invalidDates&&<small className="screener-date-error">Choose a start date before the end date.</small>}
   </form>
   {!!info?.sourceOrder?.length&&<p className="screener-download-note" role="status" aria-label="Download source sequence">Download order: {info.sourceOrder.map(sourceLabel).join(' → ')}{info.activeDataSource?` · Current source: ${sourceLabel(info.activeDataSource)}`:''}</p>}
   {info?.downloadsPaused&&<p role="status" className="screener-download-note">Downloads are paused for Live Alerts and will resume automatically after the checks finish.</p>}
   <div className="screener-columns">
    <section className="screener-catalog" aria-label={`${sourceName} instruments`}>
     {isFreeCryptoAPI&&<div className="screener-market-cap" role="group" aria-label="FreeCryptoAPI market cap" aria-describedby="freecryptoapi-market-cap-cost">
      <span>Market cap</span>
      <button type="button" aria-pressed={!ranking} disabled={!viewAvailable||working||busy} onClick={()=>{if(ranking)selectMarketCap(null);}}>All assets</button>
      {marketCapLimits.map(limit=><button type="button" key={limit} aria-pressed={ranking?.limit===limit} disabled={!viewAvailable||!catalog||working||busy} onClick={()=>{if(ranking?.limit!==limit)selectMarketCap(limit);}}>Top {limit}</button>)}
      <small id="freecryptoapi-market-cap-cost">Ranking requests use one FreeCryptoAPI credit per returned coin.</small>
     </div>}
     <div className="screener-catalog-toolbar"><Selection label={ranking?'Select all ranked assets':'Select all symbols'} checked={instruments.length>0&&selected.size===instruments.length} partial={selected.size>0&&selected.size<instruments.length} disabled={!viewAvailable||!instruments.length||working||busy} onChange={checked=>changeSelection(instruments.map(instrument=>instrument.selectionID),checked)}/><Selection label="Select all downloaded assets" checked={onlyDownloaded} partial={!onlyDownloaded&&selectedDownloaded>0} disabled={!viewAvailable||!catalog||!info||!downloadedIDs.length||working||busy} onChange={checked=>checked?selectSymbols(downloadedIDs):changeSelection(downloadedIDs,false)}/><span className="muted" aria-label="Selected symbol count">{selected.size} / {instruments.length} selected</span><input type="search" aria-label={`Search ${sourceName} instruments`} placeholder="Search symbols or names…" value={query} onChange={event=>setQuery(event.target.value)}/></div>
     {!catalog&&!catalogError&&<p className="screener-loading" role="status">{viewAvailable?'Loading supported instruments…':'Restoring Screener choices…'}</p>}
     {ranking?.status==='loading'&&<p className="screener-loading" role="status">Loading the FreeCryptoAPI Top {ranking.limit} market-cap ranking…</p>}
     {ranking?.status==='failed'&&<div className="screener-error" role="alert">{ranking.error}<button type="button" disabled={working||busy} onClick={()=>selectMarketCap(ranking.limit)}>Retry market-cap ranking</button></div>}
     {ranking?.status==='ready'&&catalog&&!instruments.length&&<p className="screener-loading" role="status">No supported FreeCryptoAPI assets matched the Top {ranking.limit} ranking.</p>}
     {instrumentGroups?.map(group=>{
      const matches=group.instruments.filter(instrument=>!search||`${group.name} ${instrument.id} ${instrument.nativeId??''} ${instrument.market??''} ${instrument.name}`.toLowerCase().includes(search));
      if(!matches.length)return null;
      const count=group.instruments.filter(instrument=>selected.has(instrument.selectionID)).length;
      return <details className="screener-instrument-group" key={group.name} open={group.dataSource!=='dukascopy'||!collapsed.has(group.collapseName)} onToggle={event=>{const closed=!event.currentTarget.open;const current=new Set(draft.current.collapsedCategories);if(group.dataSource==='dukascopy'&&viewAvailable&&current.has(group.collapseName)!==closed){if(closed)current.add(group.collapseName);else current.delete(group.collapseName);changeView({collapsedCategories:[...current]});}}}><summary><span>{group.name}</span><span className="muted">{count} / {group.instruments.length}</span></summary><div className="screener-group-selection"><Selection label={`Select all ${group.name}`} checked={count===group.instruments.length} partial={count>0&&count<group.instruments.length} disabled={!viewAvailable||working||busy} onChange={checked=>changeSelection(group.instruments.map(instrument=>instrument.selectionID),checked)}/></div><div className="screener-instruments">{matches.map(instrument=><label key={instrument.selectionID} className="screener-instrument"><input type="checkbox" aria-label={`${isAll?sourceLabel(instrument.dataSource)+' · ':''}${(instrument.nativeId??instrument.id).toUpperCase()} — ${instrument.name}`} checked={selected.has(instrument.selectionID)} disabled={!viewAvailable||working||busy} onChange={event=>changeSelection([instrument.selectionID],event.target.checked)}/><span><strong>{instrument.nativeId??instrument.id.toUpperCase()}</strong><small>{instrument.name}</small>{instrument.dataSource==='dukascopy'&&isSyntheticDownloadInstrument(instrument)&&<small>{instrument.synthetic||isCalculatedSymbol(instrument.id)?calculatedLabel:'Native Dukascopy series'} · D1 / W1{instrument.formula?` · ${instrument.formula}`:''}</small>}{instrument.earliestDate&&<small className="screener-earliest">History from {instrument.earliestDate}</small>}</span></label>)}</div></details>;
     })}
     {instrumentGroups&&(!ranking||instruments.length>0)&&!instrumentGroups.some(group=>group.instruments.some(instrument=>!search||`${group.name} ${instrument.id} ${instrument.nativeId??''} ${instrument.market??''} ${instrument.name}`.toLowerCase().includes(search)))&&<p className="screener-loading">No instruments match your search.</p>}
     {catalog&&(!ranking||ranking.status==='ready')&&<p className="screener-catalog-version muted">{isFreeCryptoAPI?sourceName:`${isAll?'':isHyperliquid?'Hyperliquid public API':'dukascopy-node'} ${catalog.version}`} · {instruments.length} {ranking?'ranked':'supported'} instruments</p>}
    </section>
    <section className="screener-jobs" aria-label="Download progress"><div className="screener-jobs-heading"><h2>Downloads</h2><span className="muted" aria-label="Download summary">{downloads.filter(job=>job.status==='completed').length} completed · {downloads.filter(job=>job.status==='failed').length} failed · {downloads.length} total · <span>{info?.concurrency??5} {(info?.concurrency??5)===1?'worker thread':'worker threads'}</span></span></div>
     <div className="screener-jobs-filter"><label>Show downloads<select aria-label="Download status filter" value={downloadFilter} onChange={event=>{setDownloadFilter(event.target.value as DownloadFilter);setDownloadPage(0);}}><option value="all">All statuses</option><option value="queued">Queued</option><option value="running">Running</option><option value="completed">Completed</option><option value="failed">Failed</option><option value="cancelled">Cancelled</option></select></label><span>{filteredDownloads.length} {filteredDownloads.length===1?'download':'downloads'}</span></div>
     {!info?.jobs.length&&<p className="screener-loading">Select symbols and a common timeframe, then download their CSV files.</p>}
     {!!downloads.length&&!filteredDownloads.length&&<p className="screener-loading">No {downloadFilter} downloads.</p>}
     <div aria-live="polite" aria-relevant="additions text">{visibleDownloads.map(job=><article className={`screener-job ${job.status}`} key={job.id} data-symbol={job.symbol} aria-label={`${job.symbol.toUpperCase()} download`}><div className="screener-job-title"><strong>{job.nativeId??job.symbol.toUpperCase()}</strong><span>{sourceLabel(job.dataSource??'dukascopy')}</span><span>{job.timeframe}</span>{(job.dataSource??'dukascopy')==='dukascopy'&&isSyntheticSymbol(job.symbol)&&<span>{syntheticSourceLabel(job.syntheticSource)}</span>}{(job.dataSource??'dukascopy')==='dukascopy'&&isCalculatedSymbol(job.symbol)&&<span>Calculated · Approximate</span>}<span className="screener-job-status">{job.status}</span></div><progress aria-label={`${job.symbol.toUpperCase()} download progress`} max={100} value={Math.min(100,Math.max(0,job.progress||0))}/><div className="screener-job-details"><span>{job.from} → {job.to}</span><span>{Math.round(job.progress||0)}%</span></div>{job.message&&<p>{job.message}</p>}{job.outputPath&&<small className="screener-output">{job.outputPath}</small>}</article>)}</div>
     {!!downloads.length&&<nav className="screener-download-pagination" aria-label="Download pages"><button type="button" disabled={currentDownloadPage===0} onClick={()=>setDownloadPage(currentDownloadPage-1)}>Previous downloads</button><span>{filteredDownloads.length?`${currentDownloadPage*downloadPageSize+1}–${Math.min((currentDownloadPage+1)*downloadPageSize,filteredDownloads.length)} of ${filteredDownloads.length}`:'0'} downloads</span><button type="button" disabled={currentDownloadPage>=lastDownloadPage} onClick={()=>setDownloadPage(currentDownloadPage+1)}>Next downloads</button></nav>}
    </section>
   </div>
  </div>
 </section>;
});
