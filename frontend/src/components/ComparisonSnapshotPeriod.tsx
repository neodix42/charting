import {useEffect,useRef,useState} from 'react';
import {createPortal} from 'react-dom';
import type {ComparisonBackend,ComparisonSnapshotPeriodResult,ComparisonView} from '../workspace/comparison';
import {comparisonDate,copyComparisonView} from '../workspace/comparison';
import {errorText} from '../types';

export interface SnapshotPeriodSelection {view:ComparisonView;periods:number[];endTime:number}

export function ComparisonSnapshotPeriod({api,selection,origin,onClose}:{api:ComparisonBackend;selection:SnapshotPeriodSelection;origin:HTMLElement|null;onClose():void}){
 const [days,setDays]=useState('28'),[busy,setBusy]=useState(false),[cancelling,setCancelling]=useState(false),[error,setError]=useState(''),[result,setResult]=useState<ComparisonSnapshotPeriodResult|null>(null);
 const input=useRef<HTMLInputElement>(null),dialog=useRef<HTMLElement>(null),closeButton=useRef<HTMLButtonElement>(null),request=useRef<string|null>(null),alive=useRef(false),cancelLock=useRef(false),close=useRef<()=>void>(()=>{});
 const count=Number(days),valid=Number.isInteger(count)&&count>=1&&count<=366;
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
   catch(reason){if(alive.current){setError(`Could not cancel export: ${errorText(reason)}`);setCancelling(false);setBusy(!!request.current);cancelLock.current=false;}return;}
  }
  if(alive.current)onClose();
 };
 close.current=()=>{void dismiss();};
 const submit=async()=>{
  if(request.current||busy||cancelLock.current||!valid)return;
  const id=`comparison-snapshot-${crypto.randomUUID()}`;request.current=id;setBusy(true);setError('');
  try{
   const value=await api.ExportComparisonSnapshotPeriod(id,copyComparisonView(selection.view),[...selection.periods],selection.endTime,count);
   if(alive.current&&request.current===id){setResult(value);setBusy(false);}
  }catch(reason){if(alive.current&&request.current===id&&!cancelLock.current){setError(errorText(reason));setBusy(false);}}
  finally{if(request.current===id)request.current=null;}
 };
 return createPortal(<div className="modal-backdrop"><section ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" aria-label="Snapshot period" className="modal comparison-snapshot-period-dialog">
  <h2>{result?'Snapshot period complete':'Snapshot period'}</h2>
  {result?<>
   <p><strong>{result.exportedDays} of {result.requestedDays} days exported</strong> · {result.fileCount} files.</p>
   <p>Common start date: <strong>{comparisonDate(result.commonStartTime)} UTC</strong></p>
   {result.exportedDays<result.requestedDays&&<p className="muted">Dates without a shared starting candle or completed close for every selected asset were excluded.</p>}
   <div className="modal-actions"><button ref={closeButton} type="button" onClick={()=>void dismiss()}>Close</button></div>
  </>:<form onSubmit={event=>{event.preventDefault();void submit();}} noValidate>
   <p>Export {selection.periods.length===1?'one file':'four files'} per day, working backward from {comparisonDate(selection.endTime)} UTC.</p>
   <label>Number of days<input ref={input} aria-label="Number of days" type="number" min={1} max={366} step={1} value={days} disabled={busy} aria-invalid={!valid} aria-describedby={!valid?'comparison-snapshot-days-error':undefined} onChange={event=>{setDays(event.target.value);setError('');}}/></label>
   {!valid&&<p id="comparison-snapshot-days-error" role="alert">Choose a whole number from 1 to 366 days.</p>}
   {busy&&<p role="status">{cancelling?'Cancelling export…':'Exporting snapshots…'}</p>}
   {error&&<p className="screener-error" role="alert">{error}</p>}
   <div className="modal-actions"><button type="button" disabled={cancelling} onClick={()=>void dismiss()}>{cancelling?'Cancelling…':'Cancel'}</button><button type="submit" className="primary" disabled={busy||cancelling||!valid}>Export</button></div>
  </form>}
 </section></div>,document.body);
}
