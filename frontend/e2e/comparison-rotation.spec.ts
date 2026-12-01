import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';

const button=(page:Page)=>page.getByRole('button',{name:'90-Day Rotation',exact:true});
const dialog=(page:Page)=>page.getByRole('dialog',{name:'90-Day Rotation',exact:true});
const recommendation=(page:Page)=>dialog(page).getByRole('region',{name:'Rotation recommendation',exact:true});
const requests=(page:Page)=>page.evaluate(()=>(window as any).__testRotationRequests());
async function enter(page:Page){await openTestApp(page);await page.getByRole('tab',{name:'Comparison',exact:true}).click();await expect(button(page)).toBeEnabled();}
async function analyze(page:Page){await button(page).click();await expect(dialog(page)).toBeVisible();await expect(recommendation(page)).toBeVisible();}

test('Rotation freezes every selected exact market and displays a read-only allocation with missing stop state',async({page})=>{
 await enter(page);await expect(page.getByLabel('Comparison periods',{exact:true})).toBeVisible();
 await analyze(page);const calls=await requests(page);expect(calls).toHaveLength(1);expect(calls[0].selections).toHaveLength(7);expect(calls[0].selections.every((id:string)=>id.split('|').length===3)).toBe(true);
 expect(calls[0].config).toEqual({mode:'latest',currentHolding:'CASH',portfolioValue:10000,feePercent:.1,trailingStopPercent:30});
 await expect(recommendation(page).getByRole('heading',{name:'BUY',exact:true})).toBeVisible();await expect(recommendation(page)).toContainText('100%');await expect(recommendation(page)).toContainText('Immediate analytical recommendation');
 await expect(dialog(page).getByRole('table')).toBeVisible();await expect(dialog(page).locator('tbody tr')).toHaveCount(7);await expect(dialog(page).locator('[data-winner=true]')).toContainText('BTC');
 await expect(dialog(page).getByRole('region',{name:'Daily trailing stop',exact:true})).toContainText('cannot be evaluated');await expect(dialog(page)).toContainText('not executable broker orders');await expect(dialog(page)).toContainText('1× long');
 await page.keyboard.press('Escape');await expect(dialog(page)).toHaveCount(0);await expect(button(page)).toBeFocused();
});

test('Editable assumptions recalculate HOLD without fees and switching with distinct estimates',async({page})=>{
 await enter(page);await analyze(page);const selections=(await requests(page))[0].selections;
 await dialog(page).getByLabel('Rotation current holding',{exact:true}).selectOption(selections[0]);await expect(recommendation(page)).toHaveCount(0);
 await dialog(page).getByRole('button',{name:'Recalculate',exact:true}).click();await expect(recommendation(page).getByRole('heading',{name:'HOLD',exact:true})).toBeVisible();await expect(dialog(page)).toContainText('No trading fees are charged for HOLD');
 const estimate=dialog(page).getByRole('region',{name:'Hypothetical portfolio estimate',exact:true});await expect(estimate.locator('div').filter({has:page.getByText('Estimated selling fee',{exact:true})})).toContainText('0.00 USD');
 await dialog(page).getByLabel('Rotation current holding',{exact:true}).selectOption(selections[1]);await dialog(page).getByLabel('Rotation portfolio value',{exact:true}).fill('25000');await dialog(page).getByLabel('Rotation fee per side',{exact:true}).fill('0.25');await dialog(page).getByRole('button',{name:'Recalculate',exact:true}).click();
 await expect(recommendation(page).getByRole('heading',{name:'SELL & BUY',exact:true})).toBeVisible();expect((await requests(page)).at(-1).config).toMatchObject({currentHolding:selections[1],portfolioValue:25000,feePercent:.25});await expect(dialog(page).getByRole('region',{name:'Rotation next steps',exact:true})).toContainText('Sell 100%');
});

test('Modeled monthly signals remain distinct from immediate analysis and show unavailable execution',async({page})=>{
 await enter(page);await analyze(page);await page.evaluate(()=>{(window as any).__testRotationResult({executionReady:false,monthlyActionAllowed:false});});
 await dialog(page).getByLabel('Rotation analysis mode',{exact:true}).selectOption('monthly');await dialog(page).getByRole('button',{name:'Recalculate',exact:true}).click();await expect(recommendation(page)).toContainText('T−24h / T−91d');await expect(recommendation(page)).toContainText('No new monthly rotation is permitted now');await expect(recommendation(page)).toContainText('Execution price pending');expect((await requests(page)).at(-1).config.mode).toBe('monthly');
});

test('Progress and retrieval failures remain retryable inside the dialog without reloading Comparison',async({page})=>{
 await enter(page);await page.evaluate(()=>{const fixture=window as any;fixture.__testRotationHoldNext();fixture.__testRotationProgress({completed:2,total:7,message:'Reading selected D1 candles'});});
 await button(page).click();await expect(dialog(page).getByRole('status')).toContainText('Reading selected D1 candles');await expect(dialog(page).getByRole('status')).toContainText('2 / 7 assets');
 const id=(await requests(page))[0].requestId;await page.evaluate(id=>(window as any).__testRotationReject(id,'Exchange API temporarily unavailable'),id);await expect(dialog(page).getByRole('alert')).toContainText('Exchange API temporarily unavailable');
 const before=await page.evaluate(()=>(window as any).__testComparisonOverviewCalls());await dialog(page).getByRole('button',{name:'Retry analysis',exact:true}).click();await expect(recommendation(page)).toBeVisible();expect((await requests(page))).toHaveLength(2);expect(await page.evaluate(()=>(window as any).__testComparisonOverviewCalls())).toBe(before);
});

test('Cancellation fences late results and another analysis can be opened immediately',async({page})=>{
 await enter(page);await page.evaluate(()=>(window as any).__testRotationHoldNext());await button(page).click();await expect(dialog(page)).toBeVisible();const id=(await requests(page))[0].requestId;
 await page.keyboard.press('Escape');await expect(dialog(page)).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(id);
 await analyze(page);await page.evaluate(id=>(window as any).__testRotationRelease(id,{recommendation:{action:'STALE RESULT',instrument:null,currentHolding:'CASH',allocationPercent:0,reason:'Obsolete response',steps:[]}}),id);await expect(dialog(page)).not.toContainText('STALE RESULT');await expect(recommendation(page).getByRole('heading',{name:'BUY',exact:true})).toBeVisible();
});

test('Pending assets block recommendation, ranking is sortable and currency normalization is explicit',async({page})=>{
 await enter(page);await analyze(page);await page.evaluate(()=>{const fixture=window as any,value=fixture.__testRotationLastResult();value.assets[1]={...value.assets[1],return90d:null,rank:0,eligibility:'pending',completeness:'Incomplete',status:'Stale cached close; provider retrieval failed'};value.recommendation={...value.recommendation,action:'ANALYSIS PENDING',instrument:null,allocationPercent:0,reason:'Missing data may affect the ranking'};value.portfolio={...value.portfolio,available:false,reason:'Ranking is pending'};fixture.__testRotationResult(value);});
 await dialog(page).getByRole('button',{name:'Recalculate',exact:true}).click();await expect(recommendation(page).getByRole('heading',{name:'ANALYSIS PENDING',exact:true})).toBeVisible();await expect(dialog(page).locator('tbody')).toContainText('Stale cached close');await expect(dialog(page)).toContainText('no stablecoin parity');
 await dialog(page).getByRole('button',{name:'Sort by 90-day return (%) · USD normalized',exact:true}).click();await expect(dialog(page).locator('tbody tr').last()).toContainText('pending');await expect(dialog(page).locator('tbody tr').first()).toContainText('BTC');await expect(dialog(page).locator('[data-winner=true]')).toHaveCount(0);
});

test('Daily stop state inputs are dated and a triggered stop is prominently shown',async({page})=>{
 await enter(page);await analyze(page);const latest=Math.floor(Date.now()/86400000)*86400-86400;
 await dialog(page).getByText('Optional invested-period history and daily trailing stop',{exact:true}).click();
 await dialog(page).getByLabel('Rotation high-water mark',{exact:true}).fill('15000');await dialog(page).getByLabel('Rotation equity date',{exact:true}).fill(new Date(latest*1000).toISOString().slice(0,10));await dialog(page).getByLabel('Rotation watermark date',{exact:true}).fill(new Date((latest-86400)*1000).toISOString().slice(0,10));
 await page.evaluate(time=>{const fixture=window as any,value=fixture.__testRotationLastResult();fixture.__testRotationResult({...value,recommendation:{...value.recommendation,action:'SELL TO CASH',instrument:null,allocationPercent:100},stop:{evaluated:true,triggered:true,reason:'Completed daily equity breached the portfolio stop',highWatermark:15000,stopLevel:10500,equityTime:time,exitTime:time+86400,exitReady:false,cashLockedUntil:time+86400*20}});},latest);
 await dialog(page).getByRole('button',{name:'Recalculate',exact:true}).click();const stop=dialog(page).getByRole('region',{name:'Daily trailing stop',exact:true});await expect(stop).toContainText('15,000.00 USD');await expect(stop).toContainText('10,500.00 USD');await expect(stop).toContainText('following completed daily close');await expect(stop).toContainText('takes precedence');expect((await requests(page)).at(-1).config).toMatchObject({highWatermark:15000,equityTime:latest,watermarkTime:latest-86400});
});

test('Empty selections and invalid portfolio assumptions produce explicit errors without data calls',async({page})=>{
 await enter(page);for(const name of ['BTC','ETH','TON','HYPE','ZEN','APT','NEAR'])await page.getByRole('button',{name:`Remove ${name} from comparison`,exact:true}).click();
 await button(page).click();await expect(dialog(page).getByRole('alert')).toContainText('No selected instruments');expect(await requests(page)).toHaveLength(0);await dialog(page).getByLabel('Rotation portfolio value',{exact:true}).fill('0');await dialog(page).getByRole('button',{name:'Recalculate',exact:true}).click();await expect(dialog(page).getByRole('alert')).toContainText('positive finite USD amount');expect(await requests(page)).toHaveLength(0);
});

test('Rotation is keyboard-contained, cancels when Settings opens and keeps a narrow dialog scrollable',async({page},testInfo)=>{
 await enter(page);await analyze(page);
 const close=dialog(page).getByRole('button',{name:'Close',exact:true});await close.focus();await page.keyboard.press('Tab');await expect(dialog(page).getByRole('button',{name:'Close 90-Day Rotation',exact:true})).toBeFocused();await page.keyboard.press('Shift+Tab');await expect(close).toBeFocused();
 await dialog(page).evaluate(element=>{element.scrollTop=0;});await dialog(page).screenshot({path:testInfo.outputPath('rotation-wide.png')});
 await page.setViewportSize({width:420,height:820});const bounds=await dialog(page).boundingBox();expect(bounds!.x).toBeGreaterThanOrEqual(0);expect(bounds!.x+bounds!.width).toBeLessThanOrEqual(420);
 const table=dialog(page).getByRole('region',{name:'Scrollable rotation ranking',exact:true});await table.scrollIntoViewIfNeeded();expect(await table.evaluate(element=>element.scrollWidth>element.clientWidth)).toBe(true);await dialog(page).screenshot({path:testInfo.outputPath('rotation-narrow.png')});
 await page.keyboard.press('Escape');await page.setViewportSize({width:1600,height:1000});await page.evaluate(()=>(window as any).__testRotationHoldNext());await button(page).click();const id=(await requests(page)).at(-1).requestId;
 // Model application-driven suspension; the modal correctly prevents pointer
 // clicks through its backdrop to the ordinary Settings toolbar button.
 await page.getByRole('button',{name:'Open settings',exact:true}).evaluate(element=>(element as HTMLButtonElement).click());await expect(dialog(page)).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(id);
});
