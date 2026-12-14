import {forwardRef,useEffect,useImperativeHandle,useRef,useState} from 'react';
import type {Backend,FreeCryptoAPISettingsInfo} from '../types';
import {clearInstrumentCatalog,FREECRYPTOAPI_CONFIGURED} from '../bridge/instruments';

export interface FreeCryptoAPISettingHandle {flush():Promise<void>}
export const FreeCryptoAPISetting=forwardRef<FreeCryptoAPISettingHandle,{api:Backend;visible:boolean}>(function FreeCryptoAPISetting({api,visible},ref){
 const [info,setInfo]=useState<FreeCryptoAPISettingsInfo|null>(null),[key,setKey]=useState(''),[busy,setBusy]=useState(false),[error,setError]=useState(''),[message,setMessage]=useState(''),[retry,setRetry]=useState(0);
 const alive=useRef(true),pending=useRef<Promise<void>|null>(null);
 useEffect(()=>{alive.current=true;return()=>{alive.current=false;};},[]);
 useImperativeHandle(ref,()=>({flush:async()=>{await pending.current;}}),[]);
 useEffect(()=>{if(!visible||info)return;let active=true;void api.GetFreeCryptoAPISettings().then(next=>{if(active){setInfo(next);setError('');}}).catch(()=>{if(active)setError('Could not load FreeCryptoAPI settings. Saved credentials were preserved.');});return()=>{active=false;};},[api,visible,info,retry]);
 const valid=key.trim().length>0&&key.trim().length<=4096&&!/\s/.test(key.trim());
 const perform=(action:'save'|'test'|'remove')=>{
  if(pending.current||!info||action==='save'&&!valid||action==='test'&&(!valid&&!!key.trim()||!valid&&!info.configured))return;
  setBusy(true);setError('');setMessage('');
  let saved=false;const needsSave=action!=='test'||valid;
  const task=Promise.resolve().then(async()=>{
   let next=info;
   if(needsSave){next=await api.ConfigureFreeCryptoAPI(action==='remove'?'':key.trim());saved=true;clearInstrumentCatalog('freecryptoapi');window.dispatchEvent(new Event(FREECRYPTOAPI_CONFIGURED));if(alive.current){setInfo(next);setKey('');}}
   if(action==='test')next=await api.TestFreeCryptoAPI();
   if(alive.current){setInfo(next);setMessage(action==='test'?'FreeCryptoAPI connection verified.':next.configured?'FreeCryptoAPI API key saved.':'FreeCryptoAPI API key removed.');}
  }).catch(()=>{if(alive.current)setError(action==='test'?'Could not verify FreeCryptoAPI access. Check the API key, network and subscription.':'Could not save FreeCryptoAPI settings. Saved credentials were preserved.');if(!saved&&needsSave)throw Error('Could not save FreeCryptoAPI settings.');}).finally(()=>{pending.current=null;if(alive.current)setBusy(false);});
  pending.current=task;void task.catch(()=>{});
 };
 return <form hidden={!visible} className="settings-section" aria-label="FreeCryptoAPI settings" onSubmit={event=>{event.preventDefault();perform('save');}}>
  <h3>FreeCryptoAPI data access</h3>
  <p>Crypto assets priced in USD. Configure your account's API key for charts and downloaded history.</p>
  <p role="status">{info?info.configured?'API key configured.':'No API key configured.':'Loading FreeCryptoAPI settings…'}</p>
  <label className="candle-storage-path"><span>API key</span><input type="password" aria-label="FreeCryptoAPI API key" autoComplete="off" spellCheck={false} maxLength={4096} value={key} placeholder={info?.configured?'Saved key · enter a replacement':''} disabled={!info||busy} onChange={event=>{setKey(event.target.value);setError('');setMessage('');}}/></label>
  <p className="muted">The API key is stored on this computer and included in password-protected workspace ZIP exports. It is never returned to this screen. Intraday OHLC requires the corresponding subscription entitlement; access failures remain visible.</p>
  {error&&<p role="alert" className="candle-storage-error">{error}{!info&&<button type="button" onClick={()=>setRetry(value=>value+1)}>Retry FreeCryptoAPI settings</button>}</p>}
  {message&&<p role="status">{message}</p>}
  <div className="button-row"><button type="submit" disabled={!info||!valid||busy}>{busy?'Working…':'Save API key'}</button><button type="button" disabled={!info||busy||!valid&&!!key.trim()||!info?.configured&&!valid} onClick={()=>perform('test')}>Test connection</button><button type="button" className="danger" disabled={!info?.configured||busy} onClick={()=>perform('remove')}>Remove API key</button></div>
 </form>;
});
