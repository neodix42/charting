import {useEffect,useRef,useState} from 'react';
import {createPortal} from 'react-dom';
import type {ComparisonBackend,ComparisonSnapshotPeriodCoverage,ComparisonSnapshotPeriodResult,ComparisonView} from '../workspace/comparison';
import {COMPARISON_MAX_HISTORY_DAYS,COMPARISON_MAX_SNAPSHOT_DAYS,comparisonDate,comparisonIdentity,comparisonLabel,comparisonSource,comparisonExchange,copyComparisonView} from '../workspace/comparison';
import {errorText} from '../types';

export interface SnapshotPeriodSelection {view:ComparisonView;periods:number[];endTime:number}

function SnapshotHistoryCoverage({value}:{value:ComparisonSnapshotPeriodCoverage}){
 const missing=value.assets.filter(item=>!item.error&&item.missingDays>0),failed=value.assets.filter(item=>!!item.error),complete=value.assets.length-missing.length-failed.length;
 return <section role="region" aria-label="Snapshot history coverage" aria-live="polite" className="comparison-snapshot-history">
  <h3>History for {value.requestedDays} snapshot days</h3>
  <p>Required daily history: <strong>{comparisonDate(value.requiredStartTime)} – {comparisonDate(value.lastEndTime)} UTC</strong>, including the {value.chartWeeks}-week chart baseline.</p>
  <p>{complete} of {value.assets.length} selected assets have complete daily history in this range.</p>
  {!failed.length&&<p>{value.eligibleDays} of {value.requestedDays} snapshot dates have the required starting and ending closes for every asset. Interior gaps are exported as NA.</p>}
  {!!missing.length&&<>
   <h4>Assets with missing historical data ({missing.length})</h4>
   <ul aria-label="Assets with missing historical data">{missing.map(item=><li key={comparisonIdentity(item.asset)}>
    <strong>{comparisonLabel(item.asset)}</strong><small>{comparisonSource(item.asset)} · {item.asset.nativeId}</small>
    <p>{item.missingDays} daily closes missing; {item.excludedDays} of {value.requestedDays} snapshot dates unavailable for this asset.</p>
    <p>{item.availableDays?<>Available in the checked range: {comparisonDate(item.firstAvailableTime??0)} – {comparisonDate(item.lastAvailableTime??0)} UTC ({item.availableDays} daily closes).</>:'No completed daily closes returned in the checked range.'}</p>
    {item.asset.exchange==='hyperliquid'?<p>Download missing D1 history in <strong>Screener → Downloader</strong>. Choose <strong>Hyperliquid</strong>, the exact {item.asset.market==='perpetual'?'Perpetual':'Spot'} market <strong>{item.asset.nativeId}</strong>, From <strong>{comparisonDate(value.requiredStartTime)} UTC</strong> and To <strong>{comparisonDate(value.lastEndTime+86400)} UTC (exclusive)</strong>, then check history again.</p>:<p>Check history already requests available history directly from {comparisonExchange(item.asset.exchange)}. Retry to download missing candles, or select a source with longer history. Screener Downloader does not support this source.</p>}
   </li>)}</ul>
   <p className="muted">A download can only recover candles the provider supplies. Missing data may reflect listing dates, provider retention or gaps; the first returned date is only the first observation in this checked range.</p>
  </>}
  {!!failed.length&&<>
   <h4>Assets that could not be checked ({failed.length})</h4>
   <ul aria-label="Assets that could not be checked">{failed.map(item=><li key={comparisonIdentity(item.asset)}><strong>{comparisonLabel(item.asset)}</strong><small>{comparisonSource(item.asset)} · {item.asset.nativeId}</small><p>{item.error}</p></li>)}</ul>
   <p>History availability is unknown for these assets. Resolve the source error and check history again.</p>
  </>}
 </section>;
}

export function ComparisonSnapshotPeriod({api,selection,origin,onClose}:{api:ComparisonBackend;selection:SnapshotPeriodSelection;origin:HTMLElement|null;onClose():void}){
 const [days,setDays]=useState('28'),[busy,setBusy]=useState<'export'|'history'|null>(null),[cancelling,setCancelling]=useState(false),[error,setError]=useState(''),[result,setResult]=useState<ComparisonSnapshotPeriodResult|null>(null),[coverage,setCoverage]=useState<ComparisonSnapshotPeriodCoverage|null>(null);
 const input=useRef<HTMLInputElement>(null),dialog=useRef<HTMLElement>(null),closeButton=useRef<HTMLButtonElement>(null),request=useRef<string|null>(null),work=useRef<'export'|'history'|null>(null),alive=useRef(false),cancelLock=useRef(false),close=useRef<()=>void>(()=>{});
 const count=Number(days),whole=Number.isInteger(count)&&count>=1,valid=whole&&count<=COMPARISON_MAX_SNAPSHOT_DAYS,canCheck=whole&&count<=COMPARISON_MAX_HISTORY_DAYS;
 useEffect(()=>{
  alive.current=true;
  input.current?.focus();input.current?.select();
  const key=(event:KeyboardEvent)=>{
   if(event.key==='Escape'){event.preventDefault();event.stopImmediatePropagation();close.current();}
   if(event.key==='Tab'){
    const items=[...(dialog.current?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled)')??[])],first=items[0],last=items.at(-1);
    if(!items.length){event.preventDefault();dialog.current?.focus();}
    else if(!items.includes(document.activeElement as HTMLElement)){event.preventDefault();(event.shiftKey?last:first)?.focus();}
    else if(event.shiftKey&&document.activeElement===first){event.preventDefault();last?.focus();}
    else if(!event.shiftKey&&document.activeElement===last){event.preventDefault();first?.focus();}
   }
  };
  document.addEventListener('keydown',key,true);
  return()=>{
   alive.current=false;document.removeEventListener('keydown',key,true);
   if(request.current){const id=request.current;request.current=null;void api.CancelComparisonRequest(id).catch(()=>{});}
   if(origin?.isConnected&&!origin.hasAttribute('disabled')&&origin.getClientRects().length)origin.focus();
  };
 },[api,origin]);
 useEffect(()=>{if(result)closeButton.current?.focus();},[result]);
 const dismiss=async()=>{
  if(cancelLock.current)return;
  const id=request.current;
  if(id){
   cancelLock.current=true;setCancelling(true);
   try{await api.CancelComparisonRequest(id);if(request.current===id)request.current=null;}
   catch(reason){if(alive.current){setError(`Could not cancel ${work.current==='history'?'history check':'export'}: ${errorText(reason)}`);setCancelling(false);setBusy(request.current?work.current:null);cancelLock.current=false;}return;}
  }
  if(alive.current)onClose();
 };
 close.current=()=>{void dismiss();};
 const submit=async()=>{
  if(request.current||busy||cancelLock.current||!valid)return;
  const id=`comparison-snapshot-${crypto.randomUUID()}`;request.current=id;work.current='export';setBusy('export');setError('');
  try{
   const value=await api.ExportComparisonSnapshotPeriod(id,copyComparisonView(selection.view),[...selection.periods],selection.endTime,count);
   if(alive.current&&request.current===id){setResult(value);setBusy(null);}
  }catch(reason){if(alive.current&&request.current===id&&!cancelLock.current){setError(errorText(reason));setBusy(null);}}
  finally{if(request.current===id)request.current=null;}
 };
 const checkHistory=async()=>{
  if(request.current||busy||cancelLock.current||!canCheck)return;
  const id=`comparison-snapshot-history-${crypto.randomUUID()}`;request.current=id;work.current='history';setBusy('history');setError('');setCoverage(null);
  try{
   const value=await api.CheckComparisonSnapshotPeriod(id,copyComparisonView(selection.view),[...selection.periods],selection.endTime,count);
   if(alive.current&&request.current===id&&!cancelLock.current){setCoverage(value);setBusy(null);}
  }catch(reason){if(alive.current&&request.current===id&&!cancelLock.current){setError(errorText(reason));setBusy(null);}}
  finally{if(request.current===id)request.current=null;}
 };
 return createPortal(<div className="modal-backdrop"><section ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" aria-label="Snapshot period" className="modal comparison-snapshot-period-dialog">
  <h2>{result?'Snapshot period complete':'Snapshot period'}</h2>
  {result?<>
   <p><strong>{result.exportedDays} of {result.requestedDays} days exported</strong> · {result.fileCount} files.</p>
   <p className="comparison-snapshot-destination">Saved in <code aria-label="Snapshot files location">{result.directory}</code></p>
   <p>Common start date: <strong>{comparisonDate(result.commonStartTime)} UTC</strong></p>
   {result.exportedDays<result.requestedDays&&<p className="muted">Dates without a shared starting candle or completed close for every selected asset were excluded.</p>}
   <div className="modal-actions"><button ref={closeButton} type="button" onClick={()=>void dismiss()}>Close</button></div>
  </>:<form onSubmit={event=>{event.preventDefault();void submit();}} noValidate>
   <p>Export {selection.periods.length===1?'one file':'four files'} per day, working backward from {comparisonDate(selection.endTime)} UTC.</p>
   <p id="comparison-snapshot-limit" className="muted">The 366-day maximum is a fixed limit per export batch to bound the number of files created (up to 1,464 in Four charts mode). It is independent of asset history. For a longer range, export separate batches using an earlier Through date.</p>
   <label>Number of days<input ref={input} aria-label="Number of days" type="number" min={1} max={COMPARISON_MAX_HISTORY_DAYS} step={1} value={days} disabled={!!busy} aria-invalid={!valid} aria-describedby={`comparison-snapshot-limit comparison-snapshot-check-help${!valid?' comparison-snapshot-days-error':''}`} onChange={event=>{setDays(event.target.value);setError('');setCoverage(null);}}/></label>
   {!valid&&<p id="comparison-snapshot-days-error" role="alert">Choose a whole number from 1 to 366 days for export. You can still check history for up to 3,650 days.</p>}
   <p id="comparison-snapshot-check-help" className="muted">Check history for all selected assets, including hidden assets, before exporting. Checks support 1–3,650 days and include the extra history needed for chart baselines.</p>
   {busy&&<p role="status">{cancelling?(busy==='history'?'Cancelling history check…':'Cancelling export…'):busy==='history'?'Checking history…':'Exporting snapshots…'}</p>}
   {error&&<p className="screener-error" role="alert">{error}</p>}
   {coverage&&<SnapshotHistoryCoverage value={coverage}/>}
   <div className="modal-actions"><button type="button" disabled={!!busy||cancelling||!canCheck} onClick={()=>void checkHistory()}>Check history</button><button type="button" disabled={cancelling} onClick={()=>void dismiss()}>{cancelling?'Cancelling…':'Cancel'}</button><button type="submit" className="primary" disabled={!!busy||cancelling||!valid}>Export</button></div>
  </form>}
 </section></div>,document.body);
}
