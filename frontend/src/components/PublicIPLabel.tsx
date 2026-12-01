import {useEffect,useState} from 'react';
import type {Backend,PublicIPInfo} from '../types';
import {utcDate} from '../workspace/time';
import './PublicIPLabel.css';

/** Public network information is independent of saved JForex credentials. */
export function PublicIPLabel({api,visible}:{api:Pick<Backend,'GetPublicIP'>;visible:boolean}){
 const [info,setInfo]=useState<PublicIPInfo|null>(null),[loading,setLoading]=useState(false),[failed,setFailed]=useState(false),[revision,setRevision]=useState(0);
 useEffect(()=>{
  if(!visible)return;
  let current=true;
  setInfo(null);setLoading(true);setFailed(false);
  // StrictMode's probe mount must not send a second external lookup.
  const timer=setTimeout(()=>{
   void api.GetPublicIP().then(value=>{if(current){setInfo(value);setLoading(false);}}).catch(()=>{if(current){setFailed(true);setLoading(false);}});
  },0);
  return()=>{current=false;clearTimeout(timer);};
 },[api,visible,revision]);
 return <section className="public-ip-label" aria-label="Current public IP" aria-live="polite" aria-busy={loading}>
  <div><strong>Current public IP</strong><code aria-label="Current public IP address">{loading?'Checking…':info?.address||'Unavailable'}</code>
   {info&&<small>Checked {utcDate(info.checkedAt)}</small>}
   {failed&&<small className="public-ip-error">Could not determine the public IP. Check the connection and retry.</small>}
  </div>
  <button type="button" disabled={loading} onClick={()=>setRevision(value=>value+1)}>{failed?'Retry IP lookup':'Refresh IP'}</button>
 </section>;
}
