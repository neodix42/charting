import {useEffect,useState} from 'react';
import type {ComparisonBackend,ComparisonSeries} from '../workspace/comparison';
import {comparisonDate,comparisonIdentity,comparisonLabel,comparisonPercent,comparisonPrice,comparisonSource} from '../workspace/comparison';
import {errorText} from '../types';
import './ComparisonPercentageDailyShift.css';

const DAY=86400;
const months=['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];
const lookbacks=[7,14,30,60,90,180,365];
const sizes=[30,50,100];
const displayPercent=(value:number|null)=>value!==null&&value!==0&&Math.abs(value)<.005?(value>0?'+':'−')+'<0.01%':comparisonPercent(value);

export function ComparisonPercentageDailyShift({api}:{api:ComparisonBackend}){
 const currentYear=new Date().getUTCFullYear();
 const [year,setYear]=useState(currentYear),[lookback,setLookback]=useState(90),[size,setSize]=useState(30),[refresh,setRefresh]=useState(0);
 const [rows,setRows]=useState<ComparisonSeries[]>([]),[busy,setBusy]=useState(true),[error,setError]=useState('');
 const times=months.map((_,index)=>Date.UTC(year,index,1)/1000-2*DAY);
 useEffect(()=>{
  let active=true,started=false;
  const id='comparison-rotation-shift-'+crypto.randomUUID();
  setRows([]);setBusy(true);setError('');
  // StrictMode's probe cleanup must not start a competing request.
  const timer=setTimeout(()=>{
   started=true;
   void api.GetComparisonPercentageDailyShift(id,year,lookback,size).then(value=>{
    if(active)setRows(value);
   }).catch(reason=>{if(active)setError(errorText(reason));}).finally(()=>{if(active)setBusy(false);});
  },0);
  return()=>{active=false;clearTimeout(timer);if(started)void api.CancelComparisonRequest(id).catch(()=>{});};
 },[api,year,lookback,size,refresh]);
 const leaders=times.map(at=>{
  let winner:ComparisonSeries|undefined,best=0;
  for(const row of rows){
   const pct=row.points.find(point=>point.time===at)?.pct;
   if(typeof pct==='number'&&Number.isFinite(pct)&&pct>best){best=pct;winner=row;}
  }
  return winner?{id:comparisonIdentity(winner.asset),label:comparisonLabel(winner.asset),pct:best}:null;
 });
 return <section id="comparison-percentage-shift-panel" role="tabpanel" aria-labelledby="comparison-percentage-shift-tab" className="percentage-shift">
  <div className="comparison-controls percentage-shift-controls">
   <label>Year<select aria-label="Percentage shift year" value={year} disabled={busy} onChange={event=>setYear(Number(event.target.value))}>{Array.from({length:currentYear-2008},(_,i)=>currentYear-i).map(value=><option key={value} value={value}>{value}</option>)}</select></label>
   <label>Lookback (days)<select aria-label="Percentage shift lookback" value={lookback} disabled={busy} onChange={event=>setLookback(Number(event.target.value))}>{lookbacks.map(value=><option key={value} value={value}>{value}</option>)}</select></label>
   <label>Assets<select aria-label="Percentage shift assets" value={size} disabled={busy} onChange={event=>setSize(Number(event.target.value))}>{sizes.map(value=><option key={value} value={value}>Top {value}</option>)}</select></label>
   <button type="button" className="percentage-shift-refresh" disabled={busy} onClick={()=>setRefresh(value=>value+1)}>Refresh momentum</button>
  </div>
  <p className="comparison-note">Top {size} eligible cryptoassets by market cap (CoinGecko snapshot, 12 Dec 2026). Stablecoins, gold and tokenized investment products are excluded. Gaps in rank indicate unavailable markets. Each month uses the first-of-month UTC review with a one-day signal lag. The signal candle opens two days before review. Momentum = (signal close / close {lookback} calendar days earlier − 1) × 100. Each window requires {lookback+1} consecutive authoritative closes with known positive volume. Prices use the market’s native quote.</p>
  {busy&&<p role="status" aria-live="polite">Loading completed daily history for the Top {size} assets…</p>}
  {error&&<p className="screener-error" role="alert">{error} <button type="button" onClick={()=>setRefresh(value=>value+1)}>Retry</button></p>}
  {!busy&&!error&&rows.length===0&&<p role="status">No assets in the Top {size} have a supported market in the current catalog.</p>}
  {!busy&&!error&&rows.length>0&&<div className="percentage-shift-table-wrap" role="region" tabIndex={0} aria-label="Scrollable percentage daily shift table">
   <table className="percentage-shift-table" aria-label="Monthly momentum and signal closing prices">
    <thead><tr><th scope="col" className="percentage-shift-rank">Rank</th><th scope="col" className="percentage-shift-asset">Asset / market</th>{months.map((month,index)=><th scope="col" key={month} title={comparisonDate(times[index])+' UTC signal candle'}>{month}</th>)}</tr></thead>
    <tbody>{rows.map(row=><tr key={comparisonIdentity(row.asset)}>
     <td className="percentage-shift-rank">{row.rank}</td>
     <th scope="row" className="percentage-shift-asset"><strong>{comparisonLabel(row.asset)}</strong><small>{comparisonSource(row.asset)}{row.asset.nativeId?' · '+row.asset.nativeId:''}</small>{row.error&&<small className="percentage-shift-unavailable">{row.error}</small>}</th>
     {times.map((at,index)=>{
      const point=row.points.find(value=>value.time===at),pct=point?.pct??null;
      const tone=pct===null?'missing':pct>0?'positive':pct<0?'negative':'neutral';
      return <td key={at} className={'percentage-shift-'+tone} data-leader={leaders[index]?.id===comparisonIdentity(row.asset)} title={comparisonDate(at)+' UTC signal candle · '+(pct===null?'Incomplete, unavailable or future window':displayPercent(pct))}><strong>{displayPercent(pct)}</strong><small>{comparisonPrice(point?.close,row.asset.quoteAsset)}</small></td>;
     })}
    </tr>)}</tbody>
    <tfoot><tr><th scope="row" colSpan={2} className="percentage-shift-asset">Positive leader*</th>{leaders.map((leader,index)=><td key={times[index]}>{leader?<><strong>{leader.label}</strong><small>{displayPercent(leader.pct)}</small></>:'—'}</td>)}</tr><tr><th scope="row" colSpan={2} className="percentage-shift-asset">Positive / available</th>{times.map(at=>{
     const valid=rows.flatMap(row=>row.points.filter(point=>point.time===at&&point.pct!==null&&Number.isFinite(point.pct)));
     return <td key={at}>{valid.filter(point=>point.pct!>0).length} / {valid.length}</td>;
    })}</tr></tfoot>
   </table>
   <p className="comparison-note">* Highest positive momentum among verified windows only. Missing markets or dates can change the ranking. This table does not change the monthly trading strategy or execute orders.</p>
  </div>}
 </section>;
}
