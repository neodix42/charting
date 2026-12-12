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
type ShiftSort={column:number|'rank';direction:'ascending'|'descending'};

function sortShiftRows(rows:ComparisonSeries[],sort:ShiftSort,percent:(row:ComparisonSeries,column:number)=>number|null){
 const value=(row:ComparisonSeries)=>sort.column==='rank'?row.rank??null:percent(row,sort.column);
 return [...rows].sort((left,right)=>{
  const a=value(left),b=value(right);
  if(a===null)return b===null?0:1;
  if(b===null)return -1;
  return sort.direction==='ascending'?a-b:b-a;
 });
}

export function ComparisonPercentageDailyShift({api}:{api:ComparisonBackend}){
 const currentYear=new Date().getUTCFullYear();
 const [year,setYear]=useState(currentYear),[lookback,setLookback]=useState(90),[size,setSize]=useState(30),[refresh,setRefresh]=useState(0);
 const [rows,setRows]=useState<ComparisonSeries[]>([]),[busy,setBusy]=useState(true),[error,setError]=useState('');
 const [sort,setSort]=useState<ShiftSort>({column:'rank',direction:'ascending'});
 const changeSort=(column:ShiftSort['column'])=>setSort(current=>{
  if(current.column===column)return {column,direction:current.direction==='ascending'?'descending':'ascending'};
  return {column,direction:column==='rank'?'ascending':'descending'};
 });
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
 const latestTime=rows.find(row=>row.latest)?.latest?.time;
 const latestDate=latestTime?comparisonDate(latestTime):undefined;
 const columns=[...months.map((name,index)=>({name,title:`${comparisonDate(times[index])} UTC signal candle`})),
  {name:latestDate?`Last close ${latestDate}`:'Last close',title:latestDate?`${latestDate} UTC daily candle`:undefined}];
 const pointAt=(row:ComparisonSeries,column:number)=>column===months.length?row.latest:row.points.find(point=>point.time===times[column]);
 const percentAt=(row:ComparisonSeries,column:number)=>{
  const pct=pointAt(row,column)?.pct;
  return typeof pct==='number'&&Number.isFinite(pct)?pct:null;
 };
 const sortedRows=sortShiftRows(rows,sort,percentAt);
 const leaders=columns.map((_,index)=>{
  let winner:ComparisonSeries|undefined,best=0;
  for(const row of rows){
   const pct=percentAt(row,index);
   if(pct!==null&&pct>best){best=pct;winner=row;}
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
  <p className="comparison-note">Top {size} eligible cryptoassets by market cap (CoinGecko snapshot, 12 Dec 2026). Stablecoins, gold and tokenized investment products are excluded. Gaps in rank indicate unavailable markets. Monthly momentum compares the UTC signal close with the close {lookback} calendar days earlier. The signal candle opens two days before the first of each month. Last close uses the latest completed UTC daily candle and a fixed 90-day lookback. Each momentum window requires consecutive authoritative closes with known positive volume. Prices use the market’s native quote.</p>
  {busy&&<p role="status" aria-live="polite">Loading completed daily history for the Top {size} assets…</p>}
  {error&&<p className="screener-error" role="alert">{error} <button type="button" onClick={()=>setRefresh(value=>value+1)}>Retry</button></p>}
  {!busy&&!error&&rows.length===0&&<p role="status">No assets in the Top {size} have a supported market in the current catalog.</p>}
  {!busy&&!error&&rows.length>0&&<div className="percentage-shift-table-wrap" role="region" tabIndex={0} aria-label="Scrollable percentage daily shift table">
   <table className="percentage-shift-table" aria-label="Monthly momentum and signal closing prices">
    <thead><tr><th scope="col" className="percentage-shift-rank" aria-sort={sort.column==='rank'?sort.direction:undefined}>
     <button type="button" className="percentage-shift-sort" onClick={()=>changeSort('rank')}>Rank <span aria-hidden="true">{sort.column==='rank'?(sort.direction==='ascending'?'↑':'↓'):'↕'}</span></button>
    </th><th scope="col" className="percentage-shift-asset">Asset / market</th>{columns.map(({name,title},index)=>{
     const direction=sort.column===index?sort.direction:undefined,latest=index===months.length;
     return <th scope="col" key={index} aria-sort={direction} className={latest?'percentage-shift-latest':undefined} title={title}>
      <button type="button" className="percentage-shift-sort" onClick={()=>changeSort(index)}>{name} <span aria-hidden="true">{direction==='descending'?'↓':direction==='ascending'?'↑':'↕'}</span></button>
      {latest&&<small>90-day momentum</small>}
     </th>;
    })}</tr></thead>
    <tbody>{sortedRows.map(row=><tr key={comparisonIdentity(row.asset)}>
     <td className="percentage-shift-rank">{row.rank}</td>
     <th scope="row" className="percentage-shift-asset"><strong>{comparisonLabel(row.asset)}</strong><small>{comparisonSource(row.asset)}{row.asset.nativeId?' · '+row.asset.nativeId:''}</small>{row.error&&<small className="percentage-shift-unavailable">{row.error}</small>}</th>
     {columns.map(({title},index)=>{
      const point=pointAt(row,index),pct=percentAt(row,index),latest=index===months.length;
      const tone=pct===null?'missing':pct>0?'positive':pct<0?'negative':'neutral';
      const detail=latest&&row.latestError?row.latestError:pct===null?'Incomplete, unavailable or future window':displayPercent(pct);
      return <td key={index} className={'percentage-shift-'+tone} data-leader={leaders[index]?.id===comparisonIdentity(row.asset)} title={title?`${title} · ${detail}`:detail}><strong>{displayPercent(pct)}</strong><small>{comparisonPrice(point?.close,row.asset.quoteAsset)}</small></td>;
     })}
    </tr>)}</tbody>
    <tfoot><tr><th scope="row" colSpan={2} className="percentage-shift-asset">Positive leader*</th>{leaders.map((leader,index)=><td key={index}>{leader?<><strong>{leader.label}</strong><small>{displayPercent(leader.pct)}</small></>:'—'}</td>)}</tr><tr><th scope="row" colSpan={2} className="percentage-shift-asset">Positive / available</th>{columns.map((_,index)=>{
     const valid=rows.map(row=>percentAt(row,index)).filter(pct=>pct!==null);
     return <td key={index}>{valid.filter(pct=>pct>0).length} / {valid.length}</td>;
    })}</tr></tfoot>
   </table>
   <p className="comparison-note">* Highest positive momentum among verified windows only. Missing markets or dates can change the ranking. This table does not change the monthly trading strategy or execute orders.</p>
  </div>}
 </section>;
}
