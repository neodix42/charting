import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';

const rotation=(page:Page)=>page.getByRole('dialog',{name:'90-Day Rotation',exact:true});
const needed=(page:Page)=>rotation(page).getByRole('region',{name:'What is needed for rotation analysis',exact:true});
const data=(page:Page)=>needed(page).getByRole('region',{name:'Signal data to resolve',exact:true});
const execution=(page:Page)=>needed(page).getByRole('region',{name:'Execution requirements',exact:true});
const recommendation=(page:Page)=>rotation(page).getByRole('region',{name:'Rotation recommendation',exact:true});
async function open(page:Page){await openTestApp(page);await page.getByRole('tab',{name:'Comparison',exact:true}).click();await page.getByRole('button',{name:'90-Day Rotation',exact:true}).click();await expect(needed(page)).toBeVisible();}

// The fixture specifies exactly what the backend reports. It does not compute
// strategy, validate candles or call a provider in the browser.
test('the 13-market SLV case names bad daily candles and a separate future monthly close',async({page},testInfo)=>{
 await page.clock.install({time:new Date('2026-12-01T12:00:00Z')});await openTestApp(page);
 await page.evaluate(async()=>{
  const api=window.go!.main!.App!,fixture=window as any,catalog=await api.GetComparisonCatalog();
  const additions=[{id:'SLV',symbol:'SLV',name:'Silver token',exchange:'hyperliquid',market:'spot',nativeId:'@265',quoteAsset:'USDC',feedKey:{exchange:'hyperliquid',market:'spot',instrument:'@265',timeframe:'1d'}},{id:'VVV',symbol:'VVV',name:'Venice',exchange:'bybit',market:'spot',nativeId:'VVVUSDT',quoteAsset:'USDT',feedKey:{exchange:'bybit',market:'spot',instrument:'VVVUSDT',timeframe:'1d'}}];
  fixture.__testComparisonCatalog({...catalog,assets:[...catalog.assets,...additions],markets:[...catalog.markets,...additions.map(asset=>({...asset,id:`${asset.exchange}|${asset.market}|${encodeURIComponent(asset.nativeId)}`}))]});
  await api.SaveComparisonView({weeks:4,assets:[...catalog.assets.map(asset=>asset.id??asset.symbol),...additions.map(asset=>asset.id)]});
 });
 await page.getByRole('tab',{name:'Comparison',exact:true}).click();await page.getByRole('button',{name:'90-Day Rotation',exact:true}).click();await expect(needed(page)).toBeVisible();
 await page.evaluate(()=>{
  const fixture=window as any,value=fixture.__testRotationLastResult(),row=value.assets.find((row:any)=>row.asset.nativeId==='@265'),day=86400,review=Date.UTC(2026,11,1)/1000;
  const signal={stage:'signal',code:'zero_volume',assetId:row.asset.id,dates:[Date.UTC(2026,8,17)/1000,Date.UTC(2026,9,8)/1000],fromTime:value.signalStart,toTime:value.signalEnd,count:2,message:'2 completed daily candles have zero trading volume.',action:'Verify SLV @265 D1 history on Hyperliquid. Retry only when usable provider candles are available; no price was fabricated.',blocking:true};
  const wait={stage:'execution',code:'waiting_close',dates:[review],count:1,availableAt:review+day,message:'The scheduled monthly execution candle is unfinished.',action:'Wait until the 01 Dec execution candle completes, then recalculate. Latest mode can review already completed signal candles now.',blocking:true};
  Object.assign(row,{rank:0,return90d:null,eligibility:'pending',completeness:'89 of 91 required closes usable',expectedCloses:91,validCloses:89,issues:[signal],status:'Zero-volume candles on 2026-09-17 and 2026-10-08'});
  fixture.__testRotationResult({...value,mode:'monthly',reviewTime:review,executionTime:review,executionReady:false,signalReady:false,readyAssets:12,pendingAssets:1,ineligibleAssets:0,issues:[signal,wait],recommendation:{...value.recommendation,action:'ANALYSIS PENDING',instrument:null,allocationPercent:0,reason:'SLV has 2 unusable daily candles; the selected universe cannot be fully ranked.'},portfolio:{...value.portfolio,available:false,reason:'Signal and execution requirements are unresolved.'}});
 });
 await rotation(page).getByLabel('Rotation analysis mode',{exact:true}).selectOption('monthly');await rotation(page).getByRole('button',{name:'Recalculate',exact:true}).click();
 await expect(needed(page)).toContainText('12 of 13 selected markets ready');await expect(needed(page)).toContainText('1 pending');
 await expect(data(page)).toContainText('SLV');await expect(data(page)).toContainText('Hyperliquid');await expect(data(page)).toContainText('@265');await expect(data(page)).toContainText('89 of 91');await expect(data(page)).toContainText('2026-09-17');await expect(data(page)).toContainText('2026-10-08');
 await expect(data(page)).toContainText('Downloading that same candle again cannot make it valid');await expect(needed(page)).toContainText('2026-09-01 through 2026-11-30 UTC');
 await expect(execution(page)).toContainText('02 Dec 2026, 00:00 UTC');await expect(execution(page)).toContainText('Retrying before then cannot provide a completed close');
 await expect(needed(page).getByRole('region',{name:'Optional stop requirements',exact:true})).toContainText('No invested-period high-water mark or historical portfolio state is needed');
 await expect(recommendation(page)).toContainText('Highest-ranked available candle (not a final winner)');await expect(rotation(page).locator('tbody tr').filter({hasText:'@265'})).toContainText('100 USDC');
 await needed(page).scrollIntoViewIfNeeded();await needed(page).screenshot({path:testInfo.outputPath('rotation-required-data.png')});
 await page.evaluate(()=>{
  const fixture=window as any,value=fixture.__testRotationLastResult();fixture.__testRotationResult({...value,mode:'latest',executionReady:true,executionTime:value.signalEnd,issues:value.issues.filter((issue:any)=>issue.stage!=='execution')});
 });
 await execution(page).getByRole('button',{name:'Analyze latest completed candles',exact:true}).click();
 await expect(rotation(page).getByLabel('Rotation analysis mode',{exact:true})).toHaveValue('latest');await expect(execution(page)).toHaveCount(0);await expect(data(page)).toContainText('2026-09-17');await expect(recommendation(page).getByRole('heading',{name:'ANALYSIS PENDING',exact:true})).toBeVisible();
 expect((await page.evaluate(()=>(window as any).__testRotationRequests())).at(-1).config.mode).toBe('latest');
});

test('currency and provider failures show their own dates and remedies while proven exclusions stay separate',async({page})=>{
 await open(page);await page.evaluate(()=>{
  const fixture=window as any,value=fixture.__testRotationLastResult(),[provider,fx,young]=value.assets;
  const failure={stage:'signal',code:'history_retrieval_failed',assetId:provider.asset.id,fromTime:value.signalStart,toTime:value.signalEnd,message:'The selected provider did not return daily history: HTTP 429.',action:'Wait for the provider cooldown, then retry the exact BTC market.',blocking:true};
  const conversion={stage:'signal',code:'currency_conversion_missing',assetId:fx.asset.id,dates:[value.signalStart,value.signalEnd],count:2,message:'Two required dated USDC-to-USD conversion closes are unavailable.',action:'Retrieve verified conversion closes on the listed UTC dates; do not assume stablecoin parity.',blocking:true};
  const excluded={stage:'signal',code:'recent_listing',assetId:young.asset.id,dates:[value.signalStart],count:1,message:'Verified listing date is later than the 90-day starting cutoff.',action:'This market has insufficient lifetime history for this review; a redownload cannot create pre-listing candles.',blocking:false};
  for(const [row,issue,eligibility] of [[provider,failure,'pending'],[fx,conversion,'pending'],[young,excluded,'ineligible']] as any){Object.assign(row,{rank:0,return90d:null,eligibility,issues:[issue],expectedCloses:91,validCloses:eligibility==='ineligible'?30:0,status:issue.message});}
  fixture.__testRotationResult({...value,signalReady:false,readyAssets:4,pendingAssets:2,ineligibleAssets:1,issues:[failure,conversion,excluded],recommendation:{...value.recommendation,action:'ANALYSIS PENDING',instrument:null,allocationPercent:0},portfolio:{...value.portfolio,available:false,reason:'Waiting for signal data.'}});
 });
 await rotation(page).getByRole('button',{name:'Recalculate',exact:true}).click();await expect(needed(page)).toContainText('4 of 7 selected markets ready');await expect(needed(page)).toContainText('2 pending');await expect(needed(page)).toContainText('1 excluded');
 await expect(data(page)).toContainText('HTTP 429');await expect(data(page)).toContainText('provider cooldown');await expect(data(page)).toContainText('USDC-to-USD');await expect(data(page)).toContainText('do not assume stablecoin parity');
 const excluded=needed(page).getByRole('region',{name:'Excluded rotation markets',exact:true});await expect(excluded).toContainText('Verified listing date');await expect(excluded).toContainText('redownload cannot create pre-listing candles');await expect(data(page)).not.toContainText('Verified listing date');await expect(data(page)).not.toContainText('Downloading that same candle');
});

test('missing optional stop state never appears as a momentum blocker when the holding can be held',async({page})=>{
 await open(page);const holding=(await page.evaluate(()=>(window as any).__testRotationRequests()))[0].selections[0];
 await page.evaluate(()=>{
  const fixture=window as any;fixture.__testRotationResult({issues:[{stage:'stop',code:'portfolio_state_missing',message:'Invested-period high-water mark and dated closing equity are not provided.',action:'Provide the real high-water mark and closing-equity dates only if you want to evaluate the optional stop.',blocking:false}]});
 });
 await rotation(page).getByLabel('Rotation current holding',{exact:true}).selectOption(holding);await rotation(page).getByRole('button',{name:'Recalculate',exact:true}).click();
 await expect(recommendation(page).getByRole('heading',{name:'HOLD',exact:true})).toBeVisible();await expect(needed(page)).toContainText('7 of 7 selected markets ready');await expect(data(page)).toHaveCount(0);await expect(execution(page)).toHaveCount(0);
 const optional=needed(page).getByRole('region',{name:'Optional stop requirements',exact:true});await expect(optional).toContainText('needed only to evaluate the optional stop');await expect(optional).toContainText('does not make otherwise complete momentum data unavailable');await expect(optional).toContainText('real high-water mark');
});
