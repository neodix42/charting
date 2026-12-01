import type {ScreenerOvernightInfo} from '../types';

const localTime=(value:number)=>new Intl.DateTimeFormat(undefined,{year:'numeric',month:'short',day:'2-digit',hour:'2-digit',minute:'2-digit',hourCycle:'h23',timeZoneName:'short'}).format(value);
const statusLabel=(status:string)=>status.replaceAll('-',' ').replace(/^./,value=>value.toUpperCase());

/** The backend owns scheduling; this panel only displays its saved state. */
export function ScreenerOvernight({info,busy,onToggle}:{info:ScreenerOvernightInfo;busy:boolean;onToggle(enabled:boolean):void}){
 return <section className="screener-overnight" aria-label="Overnight downloads">
  <div className="screener-overnight-heading"><h2>Overnight D1 / W1 update</h2><label className="screener-selection"><input type="checkbox" aria-label="Automatically update D1 and W1 overnight" checked={info.enabled} disabled={busy} onChange={event=>onToggle(event.target.checked)}/><span>Enabled on this computer</span></label></div>
  <p>While CryptoDesk is running, update existing Hyperliquid and Dukascopy D1/W1 downloads between <strong>00:00 and 04:00 local time</strong>, including a final 04:00 catch-up. A started batch can finish later.</p>
  <p className="muted">All published D1/W1 assets in the download folder are included, independently of the selected symbols or visible tab. Saved history and indicators are retained; new assets are not downloaded automatically.</p>
  <div className="screener-overnight-state" role="status" aria-live="polite" aria-label="Overnight download status"><strong>{statusLabel(info.status||'waiting')}</strong>{info.message&&<span>{info.message}</span>}{info.total>0&&<span>{info.completed} completed · {info.failed} failed · {info.total} jobs</span>}</div>
  <dl>
   <div><dt>Schedule time zone</dt><dd>{info.timeZone||'Computer local time'}</dd></div>
   {info.nextRun!==undefined&&info.nextRun>0&&<div><dt>Next check (local)</dt><dd><time dateTime={new Date(info.nextRun).toISOString()}>{localTime(info.nextRun)}</time></dd></div>}
   {info.lastStarted!==undefined&&info.lastStarted>0&&<div><dt>Last started (local)</dt><dd><time dateTime={new Date(info.lastStarted).toISOString()}>{localTime(info.lastStarted)}</time></dd></div>}
   {info.lastCompleted!==undefined&&info.lastCompleted>0&&<div><dt>Last completed (local)</dt><dd><time dateTime={new Date(info.lastCompleted).toISOString()}>{localTime(info.lastCompleted)}</time></dd></div>}
   {info.cutoff&&<div><dt>Requested daily cutoff (UTC, exclusive)</dt><dd>{info.cutoff} 00:00 UTC</dd></div>}
  </dl>
  <p className="muted">Daily data uses completed candles only. The current weekly bar may still be developing and is excluded from completed-week analysis. Source errors and unavailable candles remain visible in Downloads.</p>
 </section>;
}
