import {useEffect,useId,useRef,useState,type ReactNode} from 'react';
import {createPortal} from 'react-dom';
import {
 PORTABLE_PASSWORD_MIN_LENGTH,PORTABLE_RESTART_MESSAGE,portableBytes,portableError,
 type PortableWorkspaceBackend,type PortableWorkspaceEstimate,type PortableWorkspaceImportResult,type PortableWorkspaceSelection,
} from '../workspace/portableWorkspace';
import './PortableWorkspace.css';

interface DialogProps {title:string;origin:HTMLElement|null;locked:boolean;onClose():void;children:ReactNode}
function PortableDialog({title,origin,locked,onClose,children}:DialogProps){
 const dialog=useRef<HTMLElement>(null),close=useRef(onClose),lock=useRef(locked),heading=useId();
 close.current=onClose;lock.current=locked;
 useEffect(()=>{
  dialog.current?.focus();
  const key=(event:KeyboardEvent)=>{
   if(event.key==='Escape'){
    event.preventDefault();event.stopImmediatePropagation();
    if(!lock.current)close.current();
   }
   if(event.key!=='Tab')return;
   const items=[...(dialog.current?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled),[tabindex="0"]')??[])].filter(item=>item.getClientRects().length>0);
   const first=items[0],last=items.at(-1),focused=document.activeElement as HTMLElement;
   if(!items.length){event.preventDefault();dialog.current?.focus();}
   else if(!items.includes(focused)){event.preventDefault();(event.shiftKey?last:first)?.focus();}
   else if(event.shiftKey&&focused===first){event.preventDefault();last?.focus();}
   else if(!event.shiftKey&&focused===last){event.preventDefault();first?.focus();}
  };
  document.addEventListener('keydown',key,true);
  return()=>{
   document.removeEventListener('keydown',key,true);
   // The next microtask follows removal of the background's inert attribute.
   queueMicrotask(()=>{if(!dialog.current?.isConnected&&origin?.isConnected&&!origin.hasAttribute('disabled')&&origin.getClientRects().length)origin.focus({preventScroll:true});});
  };
 },[origin]);
 return createPortal(<div className="modal-backdrop portable-workspace-backdrop"><section ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby={heading} className="modal portable-workspace-dialog">
  <h2 id={heading}>{title}</h2>{children}
 </section></div>,document.body);
}

interface TransferProps {api:PortableWorkspaceBackend;origin:HTMLElement|null;beforeTransfer():Promise<void>;onClose():void}
export function PortableWorkspaceExport({api,origin,beforeTransfer,onClose,onExported}:TransferProps&{onExported(path:string):void}){
 const [includeData,setIncludeData]=useState(false),[password,setPassword]=useState(''),[confirmation,setConfirmation]=useState('');
 const [settingsEstimate,setSettingsEstimate]=useState<PortableWorkspaceEstimate|null>(null),[dataEstimate,setDataEstimate]=useState<PortableWorkspaceEstimate|null>(null);
 const [estimating,setEstimating]=useState(false),[settingsError,setSettingsError]=useState(''),[dataError,setDataError]=useState(''),[error,setError]=useState('');
 const [busy,setBusy]=useState(''),[prepared,setPrepared]=useState(false);
 const alive=useRef(false),started=useRef(false),generation=useRef(0),working=useRef(false),prepare=useRef(beforeTransfer),passwordInput=useRef<HTMLInputElement>(null);
 prepare.current=beforeTransfer;
 useEffect(()=>{alive.current=true;return()=>{alive.current=false;};},[]);
 const refreshSizes=async()=>{
  if(working.current)return;
  const version=++generation.current,current=()=>alive.current&&generation.current===version;
  setEstimating(true);setSettingsError('');setDataError('');setError('');setSettingsEstimate(null);setDataEstimate(null);setPrepared(false);
  try{
   await prepare.current();
   if(!current())return;
   setPrepared(true);
   await Promise.allSettled([
    api.GetPortableWorkspaceEstimate(false).then(value=>{if(current())setSettingsEstimate(value);}).catch(reason=>{if(current())setSettingsError(portableError(reason,'Could not estimate settings size. Retry before exporting.'));}),
    api.GetPortableWorkspaceEstimate(true).then(value=>{if(current())setDataEstimate(value);}).catch(reason=>{if(current())setDataError(portableError(reason,'Could not estimate downloaded data. Check your data folders and retry.'));}),
   ]);
  }catch{if(current())setError('Could not save current settings before export. Save any pending changes and retry.');}
  finally{if(current())setEstimating(false);}
 };
 useEffect(()=>{if(!started.current){started.current=true;void refreshSizes();}},[]);
 useEffect(()=>{if(prepared)passwordInput.current?.focus();},[prepared]);
 const selectedEstimate=includeData?dataEstimate:settingsEstimate;
 const validPassword=password.trim().length>0&&[...password].length>=PORTABLE_PASSWORD_MIN_LENGTH&&new TextEncoder().encode(password).length<=1024,mismatch=confirmation.length>0&&password!==confirmation;
 const valid=prepared&&!!selectedEstimate&&validPassword&&password===confirmation;
 const dismiss=()=>{if(working.current)return;setPassword('');setConfirmation('');onClose();};
 const submit=async()=>{
  if(working.current||!valid)return;
  working.current=true;setBusy('Saving current settings…');setError('');
  const secret=password,withData=includeData;
  setPassword('');setConfirmation('');
  let saved=false;
  try{
   await prepare.current();saved=true;
   if(!alive.current)return;
   setBusy('Encrypting workspace ZIP…');
   const path=await api.ExportPortableWorkspace(secret,withData);
   if(alive.current){if(path)onExported(path);onClose();}
  }catch(reason){if(alive.current)setError(saved?portableError(reason,'Could not export workspace. Check the destination and saved data folders.'):'Could not save current settings before export. Save any pending changes and retry.');}
  finally{working.current=false;if(alive.current)setBusy('');}
 };
 return <PortableDialog title="Export protected workspace" origin={origin} locked={!!busy} onClose={dismiss}>
  <form onSubmit={event=>{event.preventDefault();void submit();}} noValidate>
   <p>The ZIP includes all saved exchange/API credentials, Telegram settings, chart layouts, appearance and tool preferences.</p>
   <label className="portable-data-toggle"><input type="checkbox" aria-label="Export downloaded data" checked={includeData} disabled={!!busy} onChange={event=>setIncludeData(event.target.checked)}/><span><strong>Export downloaded data</strong><small>Include the data saved in your configured download and cache folders.</small></span></label>
   <dl className="portable-sizes" aria-label="Approximate export sizes" aria-live="polite">
    <div><dt>Saved settings and credentials</dt><dd>{settingsEstimate?portableBytes(settingsEstimate.settingsBytes):settingsError?'Unavailable':'Calculating…'}</dd></div>
    <div><dt>Downloaded data available</dt><dd>{dataEstimate?portableBytes(dataEstimate.dataBytes):dataError?'Unavailable':'Calculating…'}</dd></div>
    <div><dt>Estimated ZIP size</dt><dd data-testid="portable-zip-size">{selectedEstimate?`≈ ${portableBytes(selectedEstimate.estimatedZipBytes)}`:(includeData?dataError:settingsError)?'Unavailable':'Calculating…'}</dd></div>
   </dl>
   <p className="portable-help">The ZIP estimate {includeData?'includes downloaded data':'covers settings only'}. Its final size depends on compression and changes to saved data.</p>
   {(settingsError||dataError)&&<div className="portable-error" role="alert">{settingsError&&<p>{settingsError}</p>}{dataError&&<p>{dataError}</p>}</div>}
   <button type="button" className="text-button" disabled={!!busy||estimating} onClick={()=>void refreshSizes()}>{estimating?'Calculating sizes…':'Refresh size estimate'}</button>
   <label className="portable-password"><span>Archive password</span><input ref={passwordInput} type="password" aria-label="Archive password" aria-describedby="portable-password-help" minLength={PORTABLE_PASSWORD_MIN_LENGTH} maxLength={1024} autoComplete="new-password" autoCapitalize="off" spellCheck={false} value={password} disabled={!!busy} onChange={event=>{setPassword(event.target.value);setError('');}}/></label>
   <label className="portable-password"><span>Confirm archive password</span><input type="password" aria-label="Confirm archive password" aria-describedby="portable-password-help" aria-invalid={mismatch} minLength={PORTABLE_PASSWORD_MIN_LENGTH} maxLength={1024} autoComplete="new-password" autoCapitalize="off" spellCheck={false} value={confirmation} disabled={!!busy} onChange={event=>{setConfirmation(event.target.value);setError('');}}/></label>
   <p id="portable-password-help" className="portable-help">Use at least {PORTABLE_PASSWORD_MIN_LENGTH} characters. You will need this password to import the ZIP on another computer. CryptoDesk does not save it.</p>
   {mismatch&&<p className="portable-error" role="alert">The passwords do not match.</p>}
   {error&&<p className="portable-error" role="alert">{error}</p>}
   {!!busy&&<p role="status" aria-live="polite">{busy}</p>}
   <div className="modal-actions"><button type="button" disabled={!!busy} onClick={dismiss}>Cancel</button><button type="submit" className="primary" disabled={!!busy||!valid}>Export ZIP…</button></div>
  </form>
 </PortableDialog>;
}

export function PortableWorkspaceImport({api,origin,beforeTransfer,onClose,onImported}:TransferProps&{onImported(result:PortableWorkspaceImportResult):void}){
 const [selection,setSelection]=useState<PortableWorkspaceSelection|null>(null),[password,setPassword]=useState(''),[busy,setBusy]=useState<'choose'|'import'|null>(null),[error,setError]=useState(''),[notice,setNotice]=useState(''),[result,setResult]=useState<PortableWorkspaceImportResult|null>(null);
 const alive=useRef(false),started=useRef(false),working=useRef<'choose'|'import'|null>(null),token=useRef(''),prepare=useRef(beforeTransfer),passwordInput=useRef<HTMLInputElement>(null),doneButton=useRef<HTMLButtonElement>(null);
 prepare.current=beforeTransfer;
 useEffect(()=>{alive.current=true;return()=>{alive.current=false;if(token.current&&working.current!=='import'){void api.CancelPortableWorkspaceImport(token.current).catch(()=>{});token.current='';}};},[api]);
 const choose=async()=>{
  if(working.current)return;
  working.current='choose';setBusy('choose');setError('');setNotice('');setPassword('');
  try{
   if(token.current){await api.CancelPortableWorkspaceImport(token.current);token.current='';}
   setSelection(null);
   await prepare.current();
   if(!alive.current)return;
   const value=await api.ChoosePortableWorkspaceImport();
   if(!alive.current){if(value.token)void api.CancelPortableWorkspaceImport(value.token).catch(()=>{});return;}
   if(!value.token){onClose();return;}
   token.current=value.token;setSelection(value);
  }catch(reason){if(alive.current)setError(portableError(reason,'Could not open a workspace file. Save any pending changes and choose the file again.'));}
  finally{working.current=null;if(alive.current)setBusy(null);}
 };
 useEffect(()=>{if(!started.current){started.current=true;void choose();}},[]);
 useEffect(()=>{if(selection?.passwordRequired&&!busy)passwordInput.current?.focus();},[selection,busy]);
 useEffect(()=>{if(result)doneButton.current?.focus();},[result]);
 const dismiss=()=>{if(working.current==='import')return;setPassword('');onClose();};
 const submit=async()=>{
  if(working.current||!selection||selection.passwordRequired&&!password)return;
  working.current='import';setBusy('import');setError('');setNotice('');
  const secret=password,id=selection.token;setPassword('');
  let saved=false;
  try{
   await prepare.current();saved=true;
   if(!alive.current)return;
   const value=await api.ImportPortableWorkspace(id,secret);
   if(value.imported)token.current='';
   if(alive.current){
    if(value.imported){setResult(value);setSelection(null);onImported(value);}
    else setNotice('Import cancelled.');
   }else if(token.current){void api.CancelPortableWorkspaceImport(token.current).catch(()=>{});token.current='';}
  }catch(reason){if(alive.current)setError(saved?portableError(reason,'Could not import workspace. The file may be invalid, damaged, or too large.'):'Could not save current settings before import. Save any pending changes and retry.');}
  finally{working.current=null;if(alive.current)setBusy(null);else if(token.current){void api.CancelPortableWorkspaceImport(token.current).catch(()=>{});token.current='';}}
 };
 return <PortableDialog title={result?'Workspace import ready':'Import workspace'} origin={origin} locked={busy==='import'} onClose={dismiss}>
  {result?<><p role="status">{result.restartRequired?PORTABLE_RESTART_MESSAGE:'Workspace imported successfully.'}</p><p>The import was validated and your previous settings will be backed up before replacement.</p><div className="modal-actions"><button ref={doneButton} type="button" className="primary" onClick={dismiss}>Done</button></div></>:<form onSubmit={event=>{event.preventDefault();void submit();}} noValidate>
   {selection?<>
    <p>Selected file: <strong className="portable-filename">{selection.filename}</strong></p>
    {selection.passwordRequired?<>
     <p>Enter the password chosen when this workspace ZIP was exported.</p>
     <label className="portable-password"><span>Archive password</span><input ref={passwordInput} type="password" aria-label="Archive password" maxLength={1024} autoComplete="off" autoCapitalize="off" spellCheck={false} value={password} disabled={!!busy} onChange={event=>{setPassword(event.target.value);setError('');setNotice('');}}/></label>
    </>:<p>Legacy JSON restores the saved chart layout and appearance. Existing credentials and downloaded data are preserved.</p>}
    <p className="portable-help">After validation, review and confirm the replacement. Restart CryptoDesk to apply the import.</p>
   </>:<p>Choose a password-protected workspace ZIP or a legacy workspace JSON file.</p>}
   {busy&&<p role="status" aria-live="polite">{busy==='choose'?'Opening workspace file…':'Validating and preparing import…'}</p>}
   {error&&<p className="portable-error" role="alert">{error}</p>}
   {notice&&<p role="status">{notice}</p>}
   <div className="modal-actions"><button type="button" disabled={!!busy} onClick={()=>void choose()}>{selection?'Choose another file…':'Choose file…'}</button><button type="button" disabled={busy==='import'} onClick={dismiss}>Cancel</button>{selection&&<button type="submit" className="primary" disabled={!!busy||selection.passwordRequired&&!password}>Import and review…</button>}</div>
  </form>}
 </PortableDialog>;
}
