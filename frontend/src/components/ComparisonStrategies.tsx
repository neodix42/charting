import {useEffect,useMemo,useRef,useState} from 'react';
import type {ComparisonBackend,ComparisonSeries} from '../workspace/comparison';
import {comparisonLabel,comparisonPercent,comparisonPrice,comparisonSource} from '../workspace/comparison';
import {errorText} from '../types';
import {assembleHistory,defaultStrategySettings,FEE,dateText,latestClosed,priorCalendarMonth,selectStrategy,simulateStrategy,strategyStartTime,type Strategy,type StrategySettings} from '../workspace/strategies';
import './ComparisonStrategies.css';

const money=(n:number)=>new Intl.NumberFormat('en-US',{style:'currency',currency:'USD',maximumFractionDigits:2}).format(n);
const percent=(n:number|null)=>comparisonPercent(n);
type Data={groups:ComparisonSeries[][];kind:'signal'|'history';start:number;end:number;size:number};
type Flight={id?:string;cancelled:boolean};
const months=['January','February','March','April','May','June','July','August','September','October','November','December'];
export function ComparisonStrategies({api,settings,onSettingsChange}:{api:ComparisonBackend;settings?:StrategySettings;onSettingsChange:(settings:StrategySettings)=>void}){
 const now=new Date(),currentYear=now.getUTCFullYear(),currentMonth=dateText(latestClosed()).slice(0,7),lastYear=Number(currentMonth.slice(0,4));
 const preferences=settings??defaultStrategySettings(),{strategy,universeSize:size,startMonth:start,portfolioMode:mode,dailyDefense:daily}=preferences;
 const [capital,setCapital]=useState(String(preferences.startingCapital));
 useEffect(()=>setCapital(String(preferences.startingCapital)),[preferences.startingCapital]);
 const startYear=Number(start.slice(0,4)),startMonthNumber=start.slice(5,7);
 const edit=(patch:Partial<StrategySettings>)=>onSettingsChange({...preferences,...patch});
 const [data,setData]=useState<Data|null>(null),[busy,setBusy]=useState(false),[progress,setProgress]=useState(''),[error,setError]=useState('');
 const flight=useRef<Flight|null>(null);
 const stop=()=>{const f=flight.current;if(f){f.cancelled=true;if(f.id)void api.CancelComparisonRequest(f.id).catch(()=>{});flight.current=null;}};
 useEffect(()=>()=>stop(),[api]);
 const initial=Number(capital),validCapital=Number.isFinite(initial)&&initial>0&&initial<=1e18;
 const startTime=strategyStartTime(start),validStart=startTime!==null;
 const changeStart=(year:string,month:string)=>{
  // Changing from an earlier year's December to this year keeps a usable month.
  const next=year+'-'+month;
  edit({startMonth:next>currentMonth?currentMonth:next});
  if(data?.kind==='history')setData(null);
  setError('');
 };
 async function load(kind:Data['kind']){
  if(flight.current||!validCapital||kind==='history'&&!validStart)return;
  const f:Flight={cancelled:false};flight.current=f;setBusy(true);setData(null);setError('');
  const end=latestClosed(),endYear=new Date(end*1000).getUTCFullYear(),requestedStart=kind==='history'?startTime!:end,firstYear=new Date(requestedStart*1000).getUTCFullYear();
  const groups:ComparisonSeries[][]=[];
  try{
   for(let y=firstYear;y<=endYear;y++){
    if(f.cancelled)return;
    setProgress('Loading verified daily candles: '+y+' ('+(y-firstYear+1)+'/'+(endYear-firstYear+1)+')');
    const id='comparison-strategies-'+crypto.randomUUID();f.id=id;
    groups.push(await api.GetComparisonPercentageDailyShift(id,y,90,size));
    f.id=undefined;
   }
   if(!f.cancelled)setData({groups,kind,start:requestedStart,end,size});
  }catch(reason){if(!f.cancelled)setError(errorText(reason));}
  finally{if(flight.current===f){flight.current=null;setBusy(false);setProgress('');}}
 }
 const result=useMemo(()=>{
  if(!data||!validCapital)return null;
  try{
   const histories=assembleHistory(data.groups);
   const signal=selectStrategy(histories,strategy,data.end,priorCalendarMonth(data.end));
   if(data.kind==='signal')return {signal,simulation:null,error:''};
   try{return {signal,simulation:simulateStrategy(histories,strategy,data.start,data.end,initial,mode==='reset',daily),error:''};}
   catch(reason){return {signal,simulation:null,error:errorText(reason)};}
  }catch(reason){return {signal:null,simulation:null,error:errorText(reason)};}
 },[data,strategy,initial,validCapital,mode,daily]);
 const signal=result?.signal,simulation=result?.simulation,unitBudget=signal?.selected.length?initial/(1+FEE)/signal.selected.length:0;
 const positiveYears=simulation?.annual.filter(y=>y.returnPercent>0).length??0;
 const largest=Math.max(initial,...(simulation?.annual.map(y=>y.end)??[]));
 const overall=simulation?100*(simulation.final/initial-1):0;
 const nextReview=signal?new Date(Date.UTC(new Date(signal.date*1000).getUTCFullYear(),new Date(signal.date*1000).getUTCMonth()+1,1)).toISOString().slice(0,10):'';
 return <section id="comparison-strategies-panel" role="tabpanel" aria-labelledby="comparison-strategies-tab" className="comparison-strategies">
  <div className="strategy-heading"><h2>Market-Regime Dual Momentum Rotation</h2><p className="comparison-note">Independent hypothetical portfolios. No orders are sent and scheduled ChatGPT portfolios are not modified.</p></div>
  <div className="comparison-controls strategy-controls">
   <label>Strategy<select aria-label="Strategy" value={strategy} onChange={e=>edit({strategy:e.target.value as Strategy})}><option value="A">A — Top 4 / BTC market defense</option><option value="B">B — Top 3 / dual momentum</option></select></label>
   <label>Assets<select aria-label="Strategies asset universe" value={size} disabled={busy} onChange={e=>{edit({universeSize:Number(e.target.value) as StrategySettings['universeSize']});setData(null);setError('');}}>{[30,50,100].map(n=><option key={n} value={n}>Top {n}</option>)}</select></label>
   <label>Starting capital (USD)<input aria-label="Strategies starting capital" type="number" min="1" max="1000000000000000000" step="any" value={capital} onChange={e=>{const value=e.target.value,amount=Number(value);setCapital(value);if(Number.isFinite(amount)&&amount>0&&amount<=1e18)edit({startingCapital:amount});}}/></label>
   <fieldset className="strategy-start-month"><legend>Start month (UTC)</legend><div>
    <select aria-label="Strategies starting month" value={startMonthNumber} disabled={busy} onChange={e=>changeStart(String(startYear),e.target.value)}>{months.map((name,index)=>{const month=String(index+1).padStart(2,'0');return <option key={month} value={month} disabled={String(startYear)+'-'+month>currentMonth}>{name}</option>;})}</select>
    <select aria-label="Strategies starting year" value={startYear} disabled={busy} onChange={e=>changeStart(e.target.value,startMonthNumber)}>{startYear>lastYear&&<option value={startYear} disabled>{startYear}</option>}{Array.from({length:Math.max(0,lastYear-2009+1)},(_,i)=>lastYear-i).map(year=><option key={year} value={year}>{year}</option>)}</select>
   </div></fieldset>
   <label>Portfolio mode<select aria-label="Strategies portfolio mode" value={mode} onChange={e=>edit({portfolioMode:e.target.value as 'compound'|'reset'})}><option value="compound">Compound continuously</option><option value="reset">Reset each year</option></select></label>
   <label className="strategy-check"><input type="checkbox" checked={daily} onChange={e=>edit({dailyDefense:e.target.checked})}/> Daily defensive exits (experimental)</label>
   <button type="button" disabled={busy||!validCapital||!validStart} onClick={()=>void load('history')}>Run backtest</button>
   <button type="button" disabled={busy||!validCapital} onClick={()=>void load('signal')}>Analyze current market</button>
   {busy&&<button type="button" onClick={()=>{stop();setBusy(false);setProgress('');}}>Cancel</button>}
  </div>
  {!validCapital&&<p role="alert">Enter positive starting capital of at most 1e18 USD.</p>}
  {!validStart&&<p role="alert">Choose a start month from January 2009 through {currentMonth}. Its first UTC day must have completed.</p>}
  {busy&&<p role="status" aria-live="polite">{progress}</p>}
  {error&&<p className="screener-error" role="alert">{error}</p>}
  <div className="strategy-rules">
   <article><h3>Strategy A — BTC market defense</h3><p>Market breadth must be at least 30%. BTC return since the prior monthly signal must be at least −5%. Rank assets with positive 90-day momentum no greater than 100%; select up to four and allocate equal weights. Asset monthly confirmation is not required.</p></article>
   <article><h3>Strategy B — dual momentum</h3><p>Market breadth must be at least 30%. Rank assets with positive 90-day momentum no greater than 100% AND a strictly positive return since the prior monthly signal. Select up to three and allocate equal weights. No BTC gate.</p></article>
  </div>
  <p className="comparison-note">Breadth = positive 90-day windows / available verified 90-day windows, including assets above the cap. No qualifying assets or failed market gate = USD cash. At the first UTC day of each month use the signal candle opening two days earlier and execute at that first day's close. Current-date analysis instead compares with the same calendar date one month earlier (clamped to month end). No leverage or shorts; USD = USDT = USDC; fee 0.1% per buy/sell; no funding/slippage/yield.</p>
  <p className="comparison-note">Optional daily defense removes disqualified holdings or exits all positions if the market gate fails; no replacements until the next monthly review. This is a separate experimental variant. Backtests use the fixed CoinGecko snapshot from 12 Dec 2026 (not historical market-cap membership); survivorship bias remains. Missing windows are excluded from breadth; missing held/execution prices halt the simulation. Past results do not predict future returns.</p>
  {result?.error&&<p className="screener-error" role="alert">{result.error}</p>}
  {signal&&data&&<article className="strategy-result">
   <h3>Current-date signal — Strategy {strategy}</h3>
   <p>Signal candle: {dateText(signal.date)} UTC · Top {data.size} · {signal.positive} / {signal.valid} positive, {Math.max(0,data.size-signal.valid)} unavailable</p>
   <div className="strategy-metrics"><div><small>Signal</small><strong>{signal.status==='CASH'?'HOLD CASH':signal.status==='BUY'?'BUY / REBALANCE':'DATA WAIT'}</strong></div><div><small>Market breadth (≥30%)</small><strong>{percent(signal.breadth)}</strong></div><div><small>BTC monthly return {strategy==='A'?'(≥−5%)':'(informational)'}</small><strong>{percent(signal.btc)}</strong></div><div><small>Hypothetical cash allocation</small><strong>{signal.status==='DATA_WAIT'?'—':money(signal.selected.length?0:initial)}</strong></div></div>
   <p>{signal.reason}. {signal.status==='BUY'?'Proposed equal allocation, subject to actual next-close fill price; units below are indicative.':signal.status==='CASH'?'Do not open crypto positions.':'Do not trade until required data is available.'} Next regular review: {nextReview} UTC.</p>
   <div className="strategy-scroll"><table aria-label="Current strategy momentum ranking"><thead><tr><th>Rank / asset</th><th>Market</th><th>Latest close</th><th>90d momentum</th><th>One month</th><th>Action / eligibility</th><th>Net allocation</th><th>Indicative units</th></tr></thead><tbody>{signal.candidates.filter(c=>c.momentum>0).map(c=>{
    const selected=signal.selected.includes(c),h=c.history;
    return <tr key={h.asset.id||h.asset.symbol}><th scope="row">{h.rank}. {comparisonLabel(h.asset)}</th><td>{comparisonSource(h.asset)}</td><td>{comparisonPrice(c.price,h.asset.quoteAsset)}</td><td>{percent(c.momentum)}</td><td>{percent(c.confirmation)}</td><td>{selected?'BUY':c.reason==='Eligible'?'WAIT — '+signal.reason:c.reason}</td><td>{money(selected?unitBudget:0)}</td><td>{selected?new Intl.NumberFormat('en-US',{maximumSignificantDigits:10}).format(unitBudget/c.price):'—'}</td></tr>;
   })}</tbody></table></div>
   {signal.selected.length>0&&<p className="comparison-note">Estimated entry fees: {money(initial-initial/(1+FEE))}. Current signal is not a confirmed execution.</p>}
   {signal.valid<data.size&&<p className="comparison-note">Some markets have incomplete or unavailable data; a different available universe can change the signal.</p>}
  </article>}
  {simulation&&data&&<article className="strategy-result">
   <h3>Historical performance — Strategy {strategy}</h3>
   <p>{dateText(data.start)} to {dateText(data.end)} UTC · Top {data.size} · {mode==='compound'?'Continuous compounding':'Independent annual resets'} · {daily?'Daily defensive exits':'Monthly rotation only'}</p>
   <div className="strategy-metrics"><div><small>{mode==='compound'?'Final balance':'Last year balance'}</small><strong>{money(simulation.final)}</strong></div><div><small>{mode==='compound'?'Total return':'Last year return'}</small><strong>{percent(overall)}</strong></div><div><small>Profitable years</small><strong>{positiveYears}/{simulation.annual.length}</strong></div><div><small>Maximum daily drawdown</small><strong>{percent(-simulation.drawdown)}</strong></div><div><small>Total trading fees</small><strong>{money(simulation.fees)}</strong></div></div>
   <div className="strategy-bars" role="img" aria-label="Year-end portfolio balances">{simulation.annual.map(y=><div key={y.year}><span>{y.year}</span><div className="strategy-bar-track"><div className={y.returnPercent>=0?'gain':'loss'} style={{width:Math.max(0,y.end/largest*100)+'%'}}/></div><strong>{money(y.end)}</strong></div>)}</div>
   <div className="strategy-scroll"><table aria-label="Annual strategy performance"><thead><tr><th>Year</th><th>Starting balance</th><th>Return</th><th>Final balance</th><th>Daily max drawdown</th><th>Fees</th></tr></thead><tbody>{simulation.annual.map(y=><tr key={y.year}><th scope="row">{y.year}{y.year===currentYear?'*':''}</th><td>{money(y.start)}</td><td>{percent(y.returnPercent)}</td><td>{money(y.end)}</td><td>{percent(-y.drawdown)}</td><td>{money(y.fees)}</td></tr>)}</tbody></table></div>
   <p className="comparison-note">* Current year is partial. Final-day liquidation is included; annual reset mode liquidates at each year end. Continuous mode retains positions across year boundaries.</p>
   <details><summary>Rotation and defensive exit history ({simulation.reviews.length})</summary><div className="strategy-scroll"><table aria-label="Strategy rotation log"><thead><tr><th>Execution close (UTC)</th><th>Signal candle</th><th>Breadth</th><th>Holdings after review</th><th>Reason</th><th>Equity</th><th>Fees</th></tr></thead><tbody>{simulation.reviews.map((r,i)=><tr key={i}><td>{dateText(r.date)}</td><td>{dateText(r.signalDate)}</td><td>{percent(r.breadth)}</td><td>{r.holdings.join(', ')||'USD'}</td><td>{r.reason}</td><td>{money(r.value)}</td><td>{money(r.fee)}</td></tr>)}</tbody></table></div></details>
  </article>}
  {!data&&!busy&&!error&&<p className="comparison-note">Choose a universe and start month, then run a new backtest or analyze the latest completed UTC day. Switch A/B, capital, compounding or daily defense to recalculate loaded history without downloading it again.</p>}
 </section>;
}
