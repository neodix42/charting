import {calculatedLabel,isCalculatedSymbol} from '../workspace/syntheticInstruments';
import {useEffect,useRef,useState} from 'react';
import type {Backend,ScreenerEnrichmentDataSource,ScreenerEnrichmentInfo,ScreenerFilePage,ScreenerIndicator,ScreenerIndicators,ScreenerRefreshInfo} from '../types';
import {errorText} from '../types';
import {utcDate as utcTime} from '../workspace/time';
import './ScreenerRefresh.css';
import {isIntradayPeriod} from '../../../screener-runtime/calendar-ranges.mjs';

const pageSize=5;
const sourceNames={dukascopy:'Dukascopy',hyperliquid:'Hyperliquid',freecryptoapi:'FreeCryptoAPI',all:'Dukascopy, Hyperliquid and FreeCryptoAPI'};
const requirements={low:'low',high:'high',open:'open',close:'close',price:'close, bidPrice or askPrice',hl:'high, low',hlc:'high, low, close',hlcv:'high, low, close, volume',ohlcv:'open, high, low, close, volume',timestamp:'timestamp (UTC); no price fields required'};
function size(bytes:number){return bytes<1024?`${bytes} B`:bytes<1024*1024?`${(bytes/1024).toFixed(1)} KiB`:`${(bytes/1024/1024).toFixed(1)} MiB`;}
function terminalCount(info:{completed:number;failed:number;cancelled:number}){return info.completed+info.failed+info.cancelled;}
function renamedJobs(jobs:{id:string;fileId:string}[],ids:string[],seen:Set<string>){
 let changed=false;
 for(const job of jobs){
  const key=`${job.id}:${job.fileId}`;
  if(!ids.includes(job.fileId)&&!seen.has(key)){seen.add(key);changed=true;}
 }
 return changed;
}

export function ScreenerEnrichment({api,visible,timeframes}:{api:Backend;visible:boolean;timeframes:string[]}){
 const [catalog,setCatalog]=useState<ScreenerIndicators|null>(null),[files,setFiles]=useState<ScreenerFilePage|null>(null),[info,setInfo]=useState<ScreenerEnrichmentInfo|null>(null);
 const [refreshInfo,setRefreshInfo]=useState<ScreenerRefreshInfo|null>(null),[refreshError,setRefreshError]=useState(''),[lastAction,setLastAction]=useState<'enrichment'|'refresh'>('enrichment');
 const [dataSource,setDataSource]=useState<ScreenerEnrichmentDataSource>('dukascopy');
 const [indicator,setIndicator]=useState('sma'),[parameters,setParameters]=useState<Record<string,string>>({}),[source,setSource]=useState('auto'),[period,setPeriod]=useState('all');
 const [page,setPage]=useState(0),[reload,setReload]=useState(0),[busy,setBusy]=useState(false);
 const [catalogError,setCatalogError]=useState(''),[fileError,setFileError]=useState(''),[infoError,setInfoError]=useState(''),[actionError,setActionError]=useState('');
 const mounted=useRef(false),lifetime=useRef(0),actionBusy=useRef(false),epoch=useRef(0),completed=useRef(0),refreshed=useRef(0),seenRenames=useRef(new Set<string>());
 useEffect(()=>{mounted.current=true;lifetime.current++;return ()=>{mounted.current=false;lifetime.current++;epoch.current++;};},[]);
 useEffect(()=>{
  if(!visible)return;
  let current=true;
  void api.GetScreenerIndicators().then(value=>{if(current){setCatalog(value);setCatalogError('');}}).catch(error=>{if(current)setCatalogError(errorText(error));});
  return ()=>{current=false;};
 },[api,visible,reload]);
 useEffect(()=>{
  if(!visible)return;
  let current=true;
  void api.GetScreenerFilesForSource(page*pageSize,pageSize,period,dataSource).then(value=>{
   if(!current)return;
   if(page>0&&page*pageSize>=value.total){setPage(Math.max(0,Math.ceil(value.total/pageSize)-1));return;}
   setFiles(value);setFileError('');
  }).catch(error=>{if(current)setFileError(errorText(error));});
  return ()=>{current=false;};
 },[api,visible,page,period,dataSource,reload]);
 const fileIDs=files?.files.map(file=>file.id).join(',')??'';
 useEffect(()=>{
  if(!visible)return;
  let current=true,timer:ReturnType<typeof setTimeout>|undefined;
  const poll=async()=>{
   const version=epoch.current;
   try{
    if(!actionBusy.current){
     const ids=fileIDs?fileIDs.split(','):[];
     const [enrichment,refresh]=await Promise.allSettled([api.GetScreenerEnrichment(ids),api.GetScreenerRefresh(ids)]);
     if(current&&version===epoch.current){
      if(enrichment.status==='fulfilled'){
       const value=enrichment.value;setInfo(value);setInfoError('');
       const count=terminalCount(value),renamed=renamedJobs(value.jobs,ids,seenRenames.current);
       if(count!==completed.current||renamed){completed.current=count;setReload(value=>value+1);}
      }else setInfoError(errorText(enrichment.reason));
      if(refresh.status==='fulfilled'){
       const value=refresh.value;setRefreshInfo(value);setRefreshError('');
       const count=terminalCount(value),renamed=renamedJobs(value.jobs,ids,seenRenames.current);
       if(count!==refreshed.current||renamed){refreshed.current=count;setReload(value=>value+1);}
      }else setRefreshError(errorText(refresh.reason));
     }
    }
   }catch(error){if(current&&version===epoch.current)setInfoError(errorText(error));}
   finally{if(current)timer=setTimeout(()=>void poll(),750);}
  };
  void poll();return ()=>{current=false;if(timer)clearTimeout(timer);};
 },[api,visible,fileIDs]);
 const group=indicator.startsWith('group:')?indicator.slice(6):'';
 const members=group?catalog?.indicators.filter(item=>item.category===group)??[]:[];
 const definition:ScreenerIndicator|undefined=group&&members.length?{
  id:indicator,name:group,category:group,parameters:[],
  input:members.some(item=>item.input==='price')?'price':members.every(item=>item.input==='timestamp')?'timestamp':'hl',
  intradayOnly:members.some(item=>item.intradayOnly),
  note:`Adds all ${members.length} indicators using their default parameters: ${members.map(item=>`${item.name}${item.parameters.length?` (${item.parameters.map(parameter=>`${parameter.label}: ${parameter.default}`).join(', ')})`:''}`).join('; ')}.`,
 }:catalog?.indicators.find(item=>item.id===indicator);
 const required=group?`${definition?.intradayOnly?'timestamp (UTC), ':''}${[...new Set(members.map(item=>requirements[item.input]))].join('; ')}${definition?.intradayOnly?'; candle periods below D1':''}`:definition?.intradayOnly?`timestamp (UTC), ${requirements[definition.input]}; candle periods below D1`:definition?requirements[definition.input]:'Loading indicators…';
 const values=Object.fromEntries((definition?.parameters??[]).map(param=>[param.key,parameters[param.key]??String(param.default)]));
 const invalid=definition?.parameters.some(param=>values[param.key]===''||!Number.isFinite(Number(values[param.key]))||Number(values[param.key])<param.min||Number(values[param.key])>param.max||(param.step===1&&!Number.isInteger(Number(values[param.key]))))??true;
 const invalidPeriods='fast' in values&&Number(values.fast)>=Number(values.slow);
 const run=async(operation:()=>Promise<ScreenerEnrichmentInfo>)=>{
  if(actionBusy.current)return;
  const session=lifetime.current;
  actionBusy.current=true;epoch.current++;seenRenames.current.clear();setBusy(true);setActionError('');
  try{const value=await operation();if(mounted.current&&session===lifetime.current){completed.current=terminalCount(value);setLastAction('enrichment');setInfo(value);setInfoError('');setReload(value=>value+1);}}
  catch(error){if(mounted.current&&session===lifetime.current)setActionError(errorText(error));}
  finally{actionBusy.current=false;if(mounted.current&&session===lifetime.current)setBusy(false);}
 };
 const runRefresh=async(cancel=false)=>{
  if(actionBusy.current)return;
  const session=lifetime.current;actionBusy.current=true;epoch.current++;seenRenames.current.clear();setBusy(true);setActionError('');
  try{const value=await(cancel?api.CancelScreenerRefresh():api.StartScreenerRefresh());if(mounted.current&&session===lifetime.current){refreshed.current=terminalCount(value);setLastAction('refresh');setRefreshInfo(value);setRefreshError('');setReload(value=>value+1);}}
  catch(error){if(mounted.current&&session===lifetime.current)setActionError(errorText(error));}
  finally{actionBusy.current=false;if(mounted.current&&session===lifetime.current)setBusy(false);}
 };
 const showRefresh=refreshInfo?.active||(lastAction==='refresh'&&!!refreshInfo?.total);
 const jobs=new Map((showRefresh?refreshInfo?.jobs:info?.jobs)?.map(job=>[job.fileId,job])??[]),working=!!(info?.active||refreshInfo?.active);
 const availableIndicators=catalog?.indicators.filter(item=>!item.intradayOnly||period==='all'||isIntradayPeriod(period))??[];
 const categories=[...new Set(availableIndicators.map(item=>item.category))];
 const calendarFields=catalog?.indicators.filter(item=>item.input==='timestamp').length??0;
 const rangeFields=catalog?.indicators.filter(item=>item.intradayOnly).length??0;
 const error=actionError||catalogError||fileError||infoError||refreshError||info?.runtimeError||refreshInfo?.runtimeError;
 const finished=(info?.completed??0)+(info?.failed??0)+(info?.cancelled??0);
 const refreshFinished=(refreshInfo?.completed??0)+(refreshInfo?.failed??0)+(refreshInfo?.cancelled??0);
 const allFiles=files?.allTotal??files?.total??0;
 const selectedFiles=definition?.intradayOnly?Object.entries(files?.periodCounts??{}).reduce((count,[timeframe,total])=>count+((period==='all'||period===timeframe)&&isIntradayPeriod(timeframe)?total:0),0):period==='all'?allFiles:files?.periodCounts?.[period]??0;
 return <div className="screener-enrichment">
  {error&&<div className="screener-error" role="alert">{error}<button type="button" onClick={()=>{setActionError('');setReload(value=>value+1);}}>Retry loading</button></div>}
  <form className="screener-download-controls enrichment-controls" aria-label="Enrich downloaded data" onSubmit={event=>{
   event.preventDefault();if(definition&&!invalid&&!invalidPeriods&&selectedFiles&&!working&&!busy&&info?.runtimeAvailable)void run(()=>api.StartScreenerEnrichment({...(dataSource!=='dukascopy'?{dataSource}:{}),indicator:group?'':indicator,...(group?{group}:{}),parameters:Object.fromEntries(Object.entries(values).map(([key,value])=>[key,Number(value)])),source:definition.input==='price'?source:'auto',...(period==='all'?{}:{period})}));
  }}>
   <label>Data source<select aria-label="Enrichment data source" value={dataSource} disabled={working||busy} onChange={event=>{const next=event.target.value as ScreenerEnrichmentDataSource;setDataSource(next);setPage(0);setFiles(null);setFileError('');if(next==='hyperliquid'&&!['all','h1','d1','w1'].includes(period))setPeriod('all');}}><option value="dukascopy">Dukascopy</option><option value="hyperliquid">Hyperliquid</option><option value="freecryptoapi">FreeCryptoAPI</option><option value="all">All data sources</option></select></label>
   <label>Period<select aria-label="Enrichment period" value={period} disabled={!timeframes.length||working||busy} onChange={event=>{setPeriod(event.target.value);if(definition?.intradayOnly&&event.target.value!=='all'&&!isIntradayPeriod(event.target.value)){setIndicator('sma');setParameters({});}setPage(0);setFiles(null);setFileError('');}}><option value="all">All periods</option>{(dataSource==='hyperliquid'?['h1','d1','w1']:timeframes).map(timeframe=><option key={timeframe} value={timeframe}>{timeframe}</option>)}</select></label>
   <label>Indicator<select aria-label="Enrichment indicator" value={indicator} disabled={!catalog||working||busy} onChange={event=>{setIndicator(event.target.value);setParameters({});}}>{categories.map(category=><optgroup key={category} label={category}><option value={`group:${category}`}>All {category} indicators</option>{availableIndicators.filter(item=>item.category===category).map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</optgroup>)}</select></label>
   {definition?.parameters.map(param=><label key={param.key}>{param.label}<input type="number" aria-label={param.label} min={param.min} max={param.max} step={param.step} required value={values[param.key]} disabled={working||busy} onChange={event=>setParameters(current=>({...current,[param.key]:event.target.value}))}/></label>)}
   <label>Price source<select aria-label="Enrichment price source" value={definition?.input==='price'?source:'auto'} disabled={working||busy||definition?.input!=='price'} onChange={event=>setSource(event.target.value)}><option value="auto">{definition?.input==='timestamp'?'Not applicable (timestamp only)':'Auto (close / bid / ask)'}</option><option value="close">Close</option><option value="open">Open</option><option value="high">High</option><option value="low">Low</option><option value="bidprice">Bid price (ticks)</option><option value="askprice">Ask price (ticks)</option></select></label>
   <button type="submit" className="primary" disabled={!definition||invalid||invalidPeriods||!selectedFiles||working||busy||!info?.runtimeAvailable}>{busy&&!working?'Starting…':`Enrich ${selectedFiles} ${selectedFiles===1?'file':'files'}`}</button>
   {info?.active&&<button type="button" className="danger" disabled={busy} onClick={()=>void run(()=>api.CancelScreenerEnrichment())}>Cancel enrichment</button>}
   <div className="enrichment-help"><span>Requires: {required}. {definition?.intradayOnly?'Applies only to intraday candle files; daily, weekly, monthly, tick and custom files are excluded.':period==='all'?`Applies to all ${sourceNames[dataSource]} CSV files currently in this folder.`:`Applies only to ${sourceNames[dataSource]} ${period} files in this folder.`}</span>{dataSource==='all'&&<span>Enriches Dukascopy, then Hyperliquid, then FreeCryptoAPI, using the same indicator settings. Sources without matching files are skipped.</span>}<span aria-label="Enrichment file scope">{selectedFiles} of {allFiles} files selected · {period==='all'?'All periods':period}</span><span>Originals are backed up. Matching indicator columns are recalculated; warm-up and undefined values stay blank.</span>{definition?.note&&<span>{definition.note}</span>}<span className="muted">{catalog&&`trading-signals ${catalog.version} · ${catalog.indicators.length-calendarFields-rangeFields} indicators${calendarFields?` + ${calendarFields} UTC calendar fields`:''}${rangeFields?` + ${rangeFields} intraday day/week ranges`:''}`}</span></div>
   {invalidPeriods&&<small className="screener-date-error">Fast period must be smaller than slow period.</small>}
  </form>
  {info&&info.total>0&&!showRefresh&&<section className="enrichment-progress" aria-label="Enrichment progress" aria-live="polite"><div><strong>{info.active?'Enriching files':'Enrichment finished'}</strong><span>{info.completed} / {info.total} complete · {info.failed} failed{info.cancelled?` · ${info.cancelled} cancelled`:''}</span></div><progress aria-label="Overall enrichment progress" max={100} value={info.progress??(finished+(info.currentProgress||0)/100)/info.total*100}/>{!!info.sourceOrder?.length&&<p aria-label="Enrichment source progress">Source order: {info.sourceOrder.map(source=>sourceNames[source]).join(' → ')}{info.activeDataSource?` · Current source: ${sourceNames[info.activeDataSource]}`:''}</p>}{info.currentFile&&<p>{info.currentFile} · {Math.round(info.currentProgress)}%</p>}</section>}
  {refreshInfo&&refreshInfo.total>0&&showRefresh&&<section className="enrichment-progress" aria-label="Data refresh progress" aria-live="polite"><div><strong>{refreshInfo.active?'Refreshing data and indicators':'Data refresh finished'}</strong><span>{refreshInfo.completed} / {refreshInfo.total} complete · {refreshInfo.failed} failed{refreshInfo.cancelled?` · ${refreshInfo.cancelled} cancelled`:''}</span></div><progress aria-label="Overall data refresh progress" max={100} value={refreshInfo.progress??(refreshFinished+(refreshInfo.currentProgress||0)/100)/refreshInfo.total*100}/>{refreshInfo.currentFile&&<p>{refreshInfo.currentFile} · {Math.round(refreshInfo.currentProgress)}%</p>}</section>}
  <section className="enrichment-files" aria-label="Downloaded data files"><div className="enrichment-files-heading"><div><h2>Downloaded data files</h2><p>{files?.directory||'Loading Screener folder…'}</p></div><div className="enrichment-file-actions"><button type="button" disabled={working||busy} onClick={()=>setReload(value=>value+1)}>Reload file list</button>{dataSource==='dukascopy'&&<button type="button" className="primary" disabled={!allFiles||working||busy||!refreshInfo?.runtimeAvailable} onClick={()=>void runRefresh()}>Refresh Dukascopy data and indicators</button>}{refreshInfo?.active&&<button type="button" className="danger" disabled={busy} onClick={()=>void runRefresh(true)}>{busy?'Cancelling refresh…':'Cancel refresh'}</button>}</div></div>
   <p className="enrichment-refresh-help muted">The file list follows the selected data source and period. Refresh includes Dukascopy files across all periods. Each Refresh worker downloads missing and new data through the time you click, then recalculates that file’s applied indicators. Enrich and Refresh first merge overlapping files into one history per asset and timeframe; filenames follow the expanded range. New candles must be closed; ticks are included up to that time. The first refresh verifies saved history. Update Hyperliquid history with Downloader; Live Alerts also fetches required new bars. Original backups are retained.{refreshInfo?.asOf?` This refresh checks through ${utcTime(refreshInfo.asOf)}.`:''}</p>
   {!files&&!fileError&&<p className="screener-loading" role="status">Reading downloaded CSV headers…</p>}
   {files?.total===0&&<p className="screener-loading">{allFiles===0?'No downloaded CSV files. Download historical data in the Downloader tab first.':`No downloaded ${period} CSV files. Choose another period or download ${period} history in the Downloader tab.`}</p>}
   {!!files?.files.length&&<div className="enrichment-table-scroll"><table><thead><tr><th>File</th><th>UTC period</th><th>Available fields</th><th>{showRefresh?'Data refresh':'Enrichment'}</th></tr></thead><tbody>{files.files.map(file=>{
    const job=jobs.get(file.id);
    return <tr key={file.id} data-file={file.name}><td><strong>{file.name}</strong>{(file.dataSource??'dukascopy')==='dukascopy'&&(file.synthetic||isCalculatedSymbol(file.symbol))&&<small>{calculatedLabel} · Volume unavailable</small>}<small>{dataSource==='all'?`${sourceNames[file.dataSource??'dukascopy']} · `:''}{file.timeframe||'Custom CSV'} · {size(file.bytes)}</small></td><td>{file.firstTimestamp!==undefined&&file.lastTimestamp!==undefined?<><time>{utcTime(file.firstTimestamp)}</time><span> → </span><time>{utcTime(file.lastTimestamp)}</time><small>{file.timeframe==='tick'?'Available tick times':'Available bar open times'}</small></>:<span className="muted">Period unavailable</span>}</td><td><code>{file.fields.join(', ')}</code>{file.error&&<p className="enrichment-file-error">{file.error}</p>}</td><td className={`enrichment-file-status ${job?.status??''}`}>{job?<><span>{job.status} · {Math.round(job.progress)}%</span><progress aria-label={`${file.name} ${showRefresh?'refresh':'enrichment'} progress`} max={100} value={job.progress}/><small>{job.message}</small>{showRefresh&&'addedRows' in job&&'updatedRows' in job&&<small>{String(job.addedRows)} rows added · {String(job.updatedRows)} rows updated</small>}{!!job.columns.length&&<code>{job.columns.join(', ')}</code>}{job.backupPath&&<small title={job.backupPath}>Original backup retained</small>}</>:<span className="muted">Ready</span>}</td></tr>;
   })}</tbody></table></div>}
   {!!files?.total&&<nav className="enrichment-pagination" aria-label="Data file pages"><button type="button" disabled={page===0} onClick={()=>setPage(value=>value-1)}>Previous files</button><span aria-live="polite">{page*pageSize+1}–{Math.min((page+1)*pageSize,files.total)} of {files.total} files</span><button type="button" disabled={(page+1)*pageSize>=files.total} onClick={()=>setPage(value=>value+1)}>Next files</button></nav>}
  </section>
 </div>;
}
