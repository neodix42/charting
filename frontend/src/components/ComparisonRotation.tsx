import {useEffect,useRef,useState} from 'react';
import {createPortal} from 'react-dom';
import type {ComparisonAsset,ComparisonBackend} from '../workspace/comparison';
import {comparisonExchange,comparisonIdentity,comparisonLabel,comparisonPercent,comparisonPrice,comparisonSelectionLabel,comparisonSource} from '../workspace/comparison';
import type {RotationConfig,RotationDataIssue,RotationProgress,RotationResult,RotationSortKey} from '../workspace/rotation';
import {defaultRotationConfig,rotationDateInput,rotationDateTime,rotationMoney,rotationTimestamp,rotationUnits,sortRotationAssets} from '../workspace/rotation';
import {errorText} from '../types';
import './ComparisonRotation.css';

export interface RotationSelection {ids:string[];assets:ComparisonAsset[]}
const headings:Array<[RotationSortKey,string]>=[['rank','Rank'],['instrument','Instrument'],['exchange','Exchange'],['market','Market type'],['quote','Quote currency'],['historicalPrice','Historical starting price'],['latestPrice','Latest completed price'],['return90d','90-day return (%) · USD normalized'],['completeness','Data completeness'],['eligibility','Eligibility'],['status','Status or exclusion reason']];
type Inputs={mode:'latest'|'monthly';currentHolding:string;portfolioValue:string;feePercent:string;trailingStopPercent:string;highWatermark:string;equityDate:string;watermarkDate:string;triggerDate:string;exitDate:string};
const initialInputs=():Inputs=>{const config=defaultRotationConfig();return{mode:config.mode,currentHolding:config.currentHolding,portfolioValue:String(config.portfolioValue),feePercent:String(config.feePercent),trailingStopPercent:String(config.trailingStopPercent),highWatermark:'',equityDate:'',watermarkDate:'',triggerDate:'',exitDate:''};};

/** Explain server-validated prerequisites without recreating strategy rules. */
function RotationRequirements({result,onLatest}:{result:RotationResult;onLatest():void}){
 const issues=result.issues??[],signal=issues.filter(issue=>issue.stage==='signal'&&issue.blocking),excludedIssues=issues.filter(issue=>issue.stage==='signal'&&!issue.blocking),execution=issues.filter(issue=>issue.stage==='execution'),portfolio=issues.filter(issue=>issue.stage==='portfolio'),optionalStop=issues.filter(issue=>issue.stage==='stop');
 const ready=result.readyAssets??result.assets.filter(row=>row.eligibility==='eligible').length,pending=result.pendingAssets??result.assets.filter(row=>row.eligibility==='pending').length,excluded=result.ineligibleAssets??result.assets.filter(row=>row.eligibility==='ineligible').length;
 const issueCard=(issue:RotationDataIssue,index:number)=>{
  const row=result.assets.find(row=>row.asset.id===issue.assetId),dates=issue.dates??[],visibleDates=dates.slice(0,6),remaining=dates.slice(6);
  return <li key={`${issue.stage}-${issue.assetId??'portfolio'}-${issue.code}-${index}`} className="rotation-issue" data-issue-code={issue.code}>
   {row&&<p className="rotation-issue-market"><strong>{row.asset.symbol}</strong> · {comparisonExchange(row.asset.exchange)} · {row.asset.market} · {row.asset.nativeId}<small>{row.expectedCloses>0?`${row.validCloses} of ${row.expectedCloses} required trading closes usable`:'Daily coverage is not verified'}</small></p>}
   <p><strong>{issue.message}</strong></p>
   {dates.length>0&&<div className="rotation-issue-dates"><span>Affected UTC candle dates{issue.count?` (${issue.count})`:''}: </span>{visibleDates.map(time=>rotationDateInput(time)).join(', ')}{remaining.length>0&&<details><summary>Show {remaining.length} more affected dates</summary><p>{remaining.map(time=>rotationDateInput(time)).join(', ')}</p></details>}</div>}
   {!!issue.fromTime&&!!issue.toTime&&<p className="rotation-issue-range">Required daily range: {rotationDateInput(issue.fromTime)} through {rotationDateInput(issue.toTime)} UTC.</p>}
   {!!issue.availableAt&&<p className="rotation-issue-ready">Available no earlier than <strong>{rotationTimestamp(issue.availableAt)}</strong>, after the candle completes. Retrying before then cannot provide a completed close.</p>}
   <p className="rotation-issue-action">{issue.action}</p>
  </li>;
 };
 // Legacy/in-flight replies may not yet contain structured details. Preserve
 // their exact source error rather than presenting an empty readiness panel.
 const legacyPending=result.assets.filter(row=>row.eligibility==='pending'&&!signal.some(issue=>issue.assetId===row.asset.id));
 return <section className="rotation-requirements" aria-label="What is needed for rotation analysis">
  <h3>What is needed</h3>
  <p className="rotation-readiness"><strong>Signal data: {ready} of {result.assets.length} selected markets ready.</strong> {pending>0?`${pending} pending; the momentum ranking remains provisional.`:ready===0?'No eligible market has a usable signal.':'No unresolved signal-data blocker.'}{excluded>0&&` ${excluded} excluded from ranking.`}</p>
  <p className="rotation-required-range">90-calendar-day signal: {rotationDateInput(result.signalStart)} through {rotationDateInput(result.signalEnd)} UTC. Continuous markets require all 91 completed daily closes; scheduled markets require every close in their verified trading calendar.</p>
  {(signal.length>0||legacyPending.length>0)&&<div className="rotation-required-group" role="region" aria-label="Signal data to resolve"><h4>Market data to resolve</h4><ul>{signal.map(issueCard)}{legacyPending.map(row=><li key={row.asset.id} className="rotation-issue"><p><strong>{row.asset.symbol} · {comparisonExchange(row.asset.exchange)} · {row.asset.nativeId}</strong></p><p>{row.status}</p><p>Recalculate to retrieve dated diagnostics for this exact market. Do not substitute another exchange or assume missing candles are valid.</p></li>)}</ul>{signal.some(issue=>issue.code==='zero_volume'||issue.code==='unavailable_volume')&&<p className="rotation-issue-note">A candle with zero or unavailable volume is unusable for this strategy, even if its price is present. Downloading that same candle again cannot make it valid. Verify the exact provider's daily history, retry when usable data is available, or deliberately change the selected universe before a new analysis.</p>}</div>}
  {excludedIssues.length>0&&<div className="rotation-required-group" role="region" aria-label="Excluded rotation markets"><h4>Excluded from ranking</h4><ul>{excludedIssues.map(issueCard)}</ul><p>These known exclusions are separate from temporary data failures; the remaining eligible markets can still be ranked.</p></div>}
  {execution.length>0&&<div className="rotation-required-group" role="region" aria-label="Execution requirements"><h4>{execution.some(issue=>issue.code==='waiting_close')?'Scheduled execution is waiting':'Execution data to resolve'}</h4><ul>{execution.map(issueCard)}</ul>{result.mode==='monthly'&&execution.some(issue=>issue.code==='waiting_close')&&<><p>Use the latest completed candles for an immediate analytical review. This does not resolve any signal-data issues listed above or authorize an extra monthly rotation.</p><button type="button" onClick={onLatest}>Analyze latest completed candles</button></>}</div>}
  {portfolio.length>0&&<div className="rotation-required-group" role="region" aria-label="Portfolio estimate requirements"><h4>Hypothetical estimate requirements</h4><ul>{portfolio.map(issueCard)}</ul></div>}
  <div className="rotation-stop-requirement" role="region" aria-label="Optional stop requirements"><h4>Optional daily trailing stop</h4>{result.recommendation.currentHolding==='CASH'?<p>Inactive while holding USD cash. No invested-period high-water mark or historical portfolio state is needed for the momentum ranking.</p>:<><p>High-water mark and dated closing equity are needed only to evaluate the optional stop. Missing stop history does not make otherwise complete momentum data unavailable.</p>{optionalStop.length>0?<ul>{optionalStop.map(issueCard)}</ul>:<p>{result.stop.reason}</p>}</>}</div>
 </section>;
}

export function ComparisonRotation({api,selection,origin,onClose}:{api:ComparisonBackend;selection:RotationSelection;origin:HTMLElement|null;onClose():void}){
 const [inputs,setInputs]=useState<Inputs>(initialInputs),[result,setResult]=useState<RotationResult|null>(null),[busy,setBusy]=useState(false),[cancelling,setCancelling]=useState(false),[error,setError]=useState(''),[progress,setProgress]=useState<RotationProgress|null>(null),[sort,setSort]=useState<{key:RotationSortKey;descending:boolean}>({key:'rank',descending:false});
 const dialog=useRef<HTMLElement>(null),heading=useRef<HTMLHeadingElement>(null),alive=useRef(false),request=useRef<string|null>(null),cancelLock=useRef(false),close=useRef<()=>void>(()=>{});
 const latestDate=rotationDateInput(Math.floor(Date.now()/86400000)*86400-86400);
 const label=(id:string)=>{if(id==='CASH')return'CASH (USD)';const asset=selection.assets.find(item=>comparisonIdentity(item)===id);return asset?`${comparisonLabel(asset)} · ${comparisonSource(asset)}`:comparisonSelectionLabel(id);};
 const config=():RotationConfig=>{
  const portfolioValue=Number(inputs.portfolioValue),feePercent=Number(inputs.feePercent),trailingStopPercent=Number(inputs.trailingStopPercent),highWatermark=inputs.highWatermark.trim()?Number(inputs.highWatermark):undefined;
  if(!inputs.portfolioValue.trim()||!Number.isFinite(portfolioValue)||portfolioValue<=0)throw Error('Portfolio value must be a positive finite USD amount.');
  if(!inputs.feePercent.trim()||!Number.isFinite(feePercent)||feePercent<0||feePercent>=100)throw Error('Trading fee per side must be from 0% to less than 100%.');
  if(!inputs.trailingStopPercent.trim()||!Number.isFinite(trailingStopPercent)||trailingStopPercent<=0||trailingStopPercent>100)throw Error('Trailing stop must be greater than 0% and at most 100%.');
  if(highWatermark!==undefined&&(!Number.isFinite(highWatermark)||highWatermark<=0))throw Error('High-water mark must be a positive finite USD amount, or left blank.');
  const value:RotationConfig={mode:inputs.mode,currentHolding:inputs.currentHolding,portfolioValue,feePercent,trailingStopPercent,...(highWatermark===undefined?{}:{highWatermark})};
  for(const [field,date] of [['equityTime',inputs.equityDate],['watermarkTime',inputs.watermarkDate],['stopTriggeredTime',inputs.triggerDate],['lastStopExitTime',inputs.exitDate]] as const){
   const time=rotationDateTime(date);
   if(time!==undefined){if(!Number.isFinite(time)||time<0||date>latestDate)throw Error('Portfolio state dates must identify completed UTC daily candles.');value[field]=time;}
  }
  return value;
 };
 const analyze=async(mode?:Inputs['mode'])=>{
  if(request.current||cancelLock.current)return;
  let value:RotationConfig;
  try{value=config();if(mode)value.mode=mode;if(!selection.ids.length)throw Error('No selected instruments. Add assets to Comparison, then open 90-Day Rotation again.');}
  catch(reason){setError(errorText(reason));setResult(null);return;}
  const id=`comparison-rotation-${crypto.randomUUID()}`;request.current=id;setBusy(true);setError('');setResult(null);setProgress(null);
  let polling=true,timer:ReturnType<typeof setTimeout>|undefined;
  const poll=async()=>{
   try{const next=await api.GetComparisonRotationProgress(id);if(polling&&alive.current&&request.current===id)setProgress(next);}catch{/* Main request carries retrieval errors; progress is best-effort. */}
   if(polling&&alive.current&&request.current===id)timer=setTimeout(()=>void poll(),400);
  };
  timer=setTimeout(()=>void poll(),100);
  try{const next=await api.AnalyzeComparisonRotation(id,[...selection.ids],value);if(alive.current&&request.current===id&&!cancelLock.current)setResult(next);}
  catch(reason){if(alive.current&&request.current===id&&!cancelLock.current)setError(errorText(reason));}
  finally{polling=false;clearTimeout(timer);if(request.current===id){request.current=null;if(alive.current)setBusy(false);}}
 };
 useEffect(()=>{
  alive.current=true;heading.current?.focus();
  // Defer the initial read so React StrictMode's probe unmount can cancel it
  // before any market request begins.
  const initial=setTimeout(()=>void analyze(),0);
  const key=(event:KeyboardEvent)=>{
   if(event.key==='Escape'){event.preventDefault();event.stopImmediatePropagation();close.current();}
   if(event.key==='Tab'){
    const items=[...(dialog.current?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled),summary,[tabindex="0"]')??[])].filter(item=>item.getClientRects().length),first=items[0],last=items.at(-1);
    if(!items.length){event.preventDefault();dialog.current?.focus();}
    else if(!items.includes(document.activeElement as HTMLElement)){event.preventDefault();(event.shiftKey?last:first)?.focus();}
    else if(event.shiftKey&&document.activeElement===first){event.preventDefault();last?.focus();}
    else if(!event.shiftKey&&document.activeElement===last){event.preventDefault();first?.focus();}
   }
  };
  document.addEventListener('keydown',key,true);
  return()=>{clearTimeout(initial);alive.current=false;document.removeEventListener('keydown',key,true);if(request.current){const id=request.current;request.current=null;void api.CancelComparisonRequest(id).catch(()=>{});}if(origin?.isConnected&&origin.getClientRects().length)origin.focus();};
 },[api,origin]);
 const dismiss=async()=>{
  if(cancelLock.current)return;
  if(request.current){
   const id=request.current;cancelLock.current=true;setCancelling(true);
   try{await api.CancelComparisonRequest(id);if(request.current===id)request.current=null;}
   catch(reason){if(alive.current){setError(`Could not cancel analysis: ${errorText(reason)}`);cancelLock.current=false;setCancelling(false);}return;}
  }
  if(alive.current)onClose();
 };
 close.current=()=>{void dismiss();};
 const edit=(patch:Partial<Inputs>)=>{setInputs(previous=>({...previous,...patch}));setResult(null);setError('');};
 const recommendation=result?.recommendation,winner=result?.assets.find(row=>row.asset.id===recommendation?.instrument?.id),reference=winner??result?.assets.find(row=>row.rank===1),portfolio=result?.portfolio,stop=result?.stop;
 return createPortal(<div className="modal-backdrop rotation-backdrop"><section ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby="rotation-heading" className="modal rotation-dialog">
  <header className="rotation-heading"><div><span className="analysis-eyebrow">ONE HOLDING · D1 MOMENTUM</span><h2 id="rotation-heading" ref={heading} tabIndex={-1}>90-Day Rotation</h2></div><button type="button" aria-label="Close 90-Day Rotation" disabled={cancelling} onClick={()=>void dismiss()}>×</button></header>
  <p className="rotation-intro">Analyze all {selection.ids.length} selected markets using completed daily candles and a 90-calendar-day lookback. Chart periods and the Comparison Through date do not change this analysis.</p>
  <form onSubmit={event=>{event.preventDefault();void analyze();}} noValidate>
   <div className="rotation-inputs">
    <label>Analysis mode<select aria-label="Rotation analysis mode" value={inputs.mode} disabled={busy} onChange={event=>edit({mode:event.target.value as Inputs['mode']})}><option value="latest">Latest completed candles</option><option value="monthly">Scheduled monthly rotation</option></select></label>
    <label>Current holding<select aria-label="Rotation current holding" value={inputs.currentHolding} disabled={busy} onChange={event=>edit({currentHolding:event.target.value})}><option value="CASH">CASH (USD)</option>{selection.ids.map(id=><option value={id} key={id}>{label(id)}</option>)}</select></label>
    <label>Portfolio value (USD)<input type="number" aria-label="Rotation portfolio value" min="0.01" step="any" value={inputs.portfolioValue} disabled={busy} onChange={event=>edit({portfolioValue:event.target.value})}/></label>
    <label>Trading fee per side (%)<input type="number" aria-label="Rotation fee per side" min={0} max="99.99" step="any" value={inputs.feePercent} disabled={busy} onChange={event=>edit({feePercent:event.target.value})}/></label>
    <label>Daily trailing stop (%)<input type="number" aria-label="Rotation trailing stop" min="0.01" max={100} step="any" value={inputs.trailingStopPercent} disabled={busy} onChange={event=>edit({trailingStopPercent:event.target.value})}/></label>
   </div>
   <details className="rotation-state"><summary>Optional invested-period history and daily trailing stop</summary>
    <p>Provide actual closing portfolio state to evaluate the stop. Portfolio value above must be the equity at the specified completed daily close. Candle dates below identify the UTC day whose close is used. A high-water mark alone cannot reconstruct missing portfolio history.</p>
    <div className="rotation-inputs">
     <label>Existing high-water mark (USD)<input type="number" aria-label="Rotation high-water mark" min="0.01" step="any" placeholder="Unknown" value={inputs.highWatermark} disabled={busy} onChange={event=>edit({highWatermark:event.target.value})}/></label>
     <label>Portfolio equity candle date (UTC)<input type="date" aria-label="Rotation equity date" max={latestDate} value={inputs.equityDate} disabled={busy} onChange={event=>edit({equityDate:event.target.value})}/></label>
     <label>High-water mark known through (UTC)<input type="date" aria-label="Rotation watermark date" max={latestDate} value={inputs.watermarkDate} disabled={busy} onChange={event=>edit({watermarkDate:event.target.value})}/></label>
     <label>Existing stop trigger candle date (UTC)<input type="date" aria-label="Rotation stop trigger date" max={latestDate} value={inputs.triggerDate} disabled={busy} onChange={event=>edit({triggerDate:event.target.value})}/></label>
     <label>Previous stop exit candle date (UTC)<input type="date" aria-label="Rotation last stop exit date" max={latestDate} value={inputs.exitDate} disabled={busy} onChange={event=>edit({exitDate:event.target.value})}/></label>
    </div>
    <p className="muted">Use completed daily closing equity only. Carry the high-water mark across direct switches; reset it only when cash starts a new invested period. After a stop exit, stay in cash until the next monthly review.</p>
   </details>
   <div className="rotation-run"><p className="muted">These are editable assumptions, not an account balance or broker position. Default holding: USD cash. USD/USDT conversion requires a verified rate. Nothing is saved or traded.</p><button type="submit" className="primary" disabled={busy||cancelling}>{error?'Retry analysis':'Recalculate'}</button></div>
  </form>
  {busy&&<section className="rotation-progress" role="status" aria-live="polite"><p>{cancelling?'Cancelling analysis…':progress?.message||'Retrieving completed daily history…'} {progress&&progress.total>0&&`${progress.completed} / ${progress.total} assets`}</p><progress aria-label="Rotation analysis progress" max={Math.max(1,progress?.total??1)} value={progress?.total?progress.completed:undefined}/></section>}
  {error&&<p className="screener-error" role="alert">{error}</p>}
  {result&&recommendation&&<div className="rotation-results" aria-live="polite">
   <section className="rotation-summary" aria-label="Rotation recommendation">
    <div><span className="muted">Recommended action</span><h3 className={recommendation.action==='ANALYSIS PENDING'?'rotation-pending':''}>{recommendation.action}</h3><p>{recommendation.reason}</p></div>
    <RotationRequirements result={result} onLatest={()=>{setInputs(previous=>({...previous,mode:'latest'}));void analyze('latest');}}/>
    <dl><div><dt>Recommended instrument / exchange</dt><dd>{recommendation.instrument?<>{recommendation.instrument.symbol} · {comparisonExchange(recommendation.instrument.exchange)} · {recommendation.instrument.nativeId}</>:recommendation.action==='ANALYSIS PENDING'?'Pending; no target allocation':'Cash (USD)'}</dd></div><div><dt>Current holding</dt><dd>{label(recommendation.currentHolding)}</dd></div><div><dt>Recommended allocation</dt><dd>{recommendation.action==='ANALYSIS PENDING'?'Pending':`${recommendation.allocationPercent}%`}</dd></div><div><dt>{recommendation.action==='ANALYSIS PENDING'?'Highest-ranked available candle (not a final winner)':'Latest completed signal candle'}</dt><dd>{reference?comparisonPrice(reference.latestPrice,reference.asset.quoteAsset):'—'}<small>{rotationTimestamp(reference?.endTime)} (candle start)</small></dd></div><div><dt>Signal start / end</dt><dd>{rotationTimestamp(result.signalStart)}<small>through {rotationTimestamp(result.signalEnd)} (candle starts)</small></dd></div><div><dt>Next scheduled monthly review</dt><dd>{rotationTimestamp(result.nextReviewTime)}</dd></div></dl>
    {result.mode==='latest'?<p className="rotation-schedule">Immediate analytical recommendation: this is what a review of the latest completed candles would suggest now. It does not create an extra monthly rotation date.</p>:<p className="rotation-schedule">Monthly review boundary: {rotationTimestamp(result.reviewTime)}. Signal uses candle starts T−24h / T−91d. Modeled execution uses the first verified trading candle at or after T, after it completes. {result.monthlyActionAllowed?'This scheduled action is available at its modeled execution boundary.':'No new monthly rotation is permitted now; this is a model of the scheduled review.'}</p>}
    {result.mode==='monthly'&&<p>Modeled execution candle: {rotationTimestamp(result.executionTime)} · {result.executionReady?'Completed':'Execution price pending; unfinished candles are excluded'}. {winner?.executionPrice!==null&&winner?.executionPrice!==undefined&&<>Modeled price: {comparisonPrice(winner.executionPrice,winner.asset.quoteAsset)}.</>}</p>}
   </section>
   <section aria-label="Rotation asset ranking"><h3>Asset ranking</h3><p className="muted">Prices retain their native quote. Returns use verified dated currency normalization where required; no stablecoin parity or replacement market is assumed. Sorting does not alter strategy ranks or tied configured order.</p><div className="rotation-table-wrap" tabIndex={0} role="region" aria-label="Scrollable rotation ranking"><table className="rotation-table"><thead><tr>{headings.map(([key,title])=><th key={key} scope="col" aria-sort={sort.key===key?(sort.descending?'descending':'ascending'):'none'}><button type="button" aria-label={`Sort by ${title}`} onClick={()=>setSort(previous=>({key,descending:previous.key===key?!previous.descending:key==='return90d'}))}>{title}{sort.key===key?(sort.descending?' ↓':' ↑'):''}</button></th>)}</tr></thead><tbody>{sortRotationAssets(result.assets,sort.key,sort.descending).map(row=><tr key={row.asset.id} data-rotation-id={row.asset.id} data-winner={row.asset.id===recommendation.instrument?.id} className={row.asset.id===recommendation.instrument?.id?'rotation-winner':''}><td>{row.rank||'—'}</td><th scope="row">{row.asset.symbol}<small>{row.asset.nativeId}</small>{row.asset.id===recommendation.instrument?.id&&<span className="rotation-winner-label">Winner</span>}</th><td>{comparisonExchange(row.asset.exchange)}</td><td>{row.asset.market}</td><td>{row.asset.quoteAsset||'Unknown'}</td><td>{comparisonPrice(row.historicalPrice,row.asset.quoteAsset)}<small>{rotationTimestamp(row.startTime)}</small></td><td>{comparisonPrice(row.latestPrice,row.asset.quoteAsset)}<small>{rotationTimestamp(row.endTime)}</small></td><td className={row.return90d===null?'':row.return90d>0?'rotation-positive':row.return90d<0?'rotation-negative':''}>{comparisonPercent(row.return90d)}<small>{row.normalizedQuote&&`Basis: ${row.normalizedQuote}`}</small></td><td>{row.completeness}</td><td className={row.eligibility==='pending'?'rotation-pending':''}>{row.eligibility}</td><td>{row.status}</td></tr>)}</tbody></table></div></section>
   <section aria-label="Rotation next steps"><h3>Concrete next steps</h3>{recommendation.steps.length?<ol>{recommendation.steps.map((step,index)=><li key={index}>{step}</li>)}</ol>:<p>Resolve the data errors, then retry analysis before making an allocation decision.</p>}</section>
   <section aria-label="Hypothetical portfolio estimate"><h3>Hypothetical portfolio estimate</h3>{portfolio?.available?<><dl className="rotation-estimates"><div><dt>Estimated gross sale proceeds</dt><dd>{rotationMoney(portfolio.grossSaleProceeds)}</dd></div><div><dt>Estimated selling fee</dt><dd>{rotationMoney(portfolio.sellingFee)}</dd></div><div><dt>Available purchase budget</dt><dd>{rotationMoney(portfolio.purchaseBudget)}</dd></div><div><dt>Estimated buying fee</dt><dd>{rotationMoney(portfolio.buyingFee)}</dd></div><div><dt>Estimated purchase price</dt><dd>{rotationMoney(portfolio.purchasePrice)}</dd></div><div><dt>Estimated purchased units</dt><dd>{rotationUnits(portfolio.purchasedUnits)}</dd></div><div><dt>Remaining cash</dt><dd>{rotationMoney(portfolio.remainingCash)}</dd></div><div><dt>Portfolio value after fees</dt><dd>{rotationMoney(portfolio.valueAfterFees)}</dd></div></dl>{recommendation.action==='HOLD'&&<p>No trading fees are charged for HOLD; no switch is required.</p>}</>:<p>{portfolio?.reason||'Estimates unavailable until the analysis is complete.'}</p>}<p className="muted">All quantities and prices are hypothetical estimates at completed closes, not executable broker orders. Derivatives represent fully collateralized 1× long exposure, with no leverage or shorts. Funding, slippage and venue-specific charges are not included.</p></section>
   <section aria-label="Daily trailing stop"><h3>Daily trailing stop</h3><p>{stop?.reason||'Trailing stop cannot be evaluated without historical portfolio state.'}</p>{stop?.highWatermark!==null&&<p>Invested-period high-water mark: {rotationMoney(stop?.highWatermark)}. Stop level: {rotationMoney(stop?.stopLevel)}.</p>}{stop?.evaluated&&<p>Evaluated portfolio equity candle: {rotationTimestamp(stop.equityTime)}.</p>}{stop?.triggered&&<p className="rotation-pending">Stop triggered. Exit at the following completed daily close: {rotationTimestamp(stop.exitTime)}. {stop.exitReady?'That close is available.':'Wait for that close to complete; do not use intraday prices.'} The stop takes precedence over momentum allocation.</p>}{!!stop?.cashLockedUntil&&<p>Remain in cash until {rotationTimestamp(stop.cashLockedUntil)}.</p>}</section>
   {!!result.warnings.length&&<ul className="rotation-warnings" aria-label="Rotation data warnings">{result.warnings.map((warning,index)=><li key={index}>{warning}</li>)}</ul>}
  </div>}
  <footer className="modal-actions"><button type="button" disabled={cancelling} onClick={()=>void dismiss()}>{cancelling?'Cancelling…':busy?'Cancel analysis':'Close'}</button></footer>
 </section></div>,document.body);
}
