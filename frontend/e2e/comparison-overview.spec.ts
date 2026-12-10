import {test,expect,type Page} from '@playwright/test';
import {openTestApp,reloadTestApp} from './helpers/testApp';
import {comparisonDate} from '../src/workspace/comparison';

const periods=[2,4,8,12],day=86400;
const panel=(page:Page)=>page.locator('#comparison-panel');
const region=(page:Page,weeks:number)=>page.getByRole('region',{name:`${weeks}-week comparison`,exact:true});
const plot=(page:Page,weeks:number)=>region(page,weeks).getByTestId('comparison-chart');
const layout=(page:Page,name:'Four charts'|'Single chart')=>page.getByRole('group',{name:'Comparison layout',exact:true}).getByRole('button',{name,exact:true});
const resources=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonChartResources());
const overview=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonLastOverview());
const groupCalls=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonOverviewCalls());
const calls=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonCalls());
const charts=(page:Page,time?:number)=>page.evaluate(time=>(window as any).__testComparisonCharts(time),time);
const pending=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonPendingOverview());
const legend=(page:Page,weeks:number,symbol:string)=>region(page,weeks).getByLabel('Comparison legend',{exact:true}).getByRole('button',{name:symbol,exact:true});
const navigate=(page:Page,name:'Prev'|'Today'|'Next')=>page.getByRole('group',{name:'Comparison date navigation',exact:true}).getByRole('button',{name,exact:true});
const groupRequests=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonOverviewRequests());
async function highlighted(page:Page,id:string|null){
 await expect.poll(async()=>(await charts(page)).map((item:any)=>({chartId:item.chartId,ids:item.series.filter((series:any)=>series.lineWidth===4).map((series:any)=>series.id)}))).toEqual(periods.map(weeks=>({chartId:`weeks-${weeks}`,ids:id?[id]:[]})));
 for(const weeks of periods)await expect(region(page,weeks).getByLabel('Comparison legend',{exact:true}).locator('[data-highlighted=true]')).toHaveCount(id?1:0);
}
async function moveToLine(page:Page,weeks:number,id:string,time:number){
 await plot(page,weeks).scrollIntoViewIfNeeded();await frames(page);const rendered=(await charts(page,time)).find((item:any)=>item.chartId===`weeks-${weeks}`),line=rendered.series.find((item:any)=>item.id===id),bounds=(await plot(page,weeks).boundingBox())!;
 expect(line).toBeDefined();expect(Number.isFinite(line.y)).toBe(true);expect(Number.isFinite(rendered.x)).toBe(true);await page.mouse.move(bounds.x+rendered.leftWidth+rendered.x,bounds.y+line.y);
}
async function cursorDate(page:Page,time:number){
 await expect.poll(async()=>(await charts(page)).every((item:any)=>item.cursor.requestedTime===time)).toBe(true);for(const weeks of periods)await expect(region(page,weeks).locator('.comparison-readout')).toContainText(`${comparisonDate(time)} UTC`);
}
async function cursorsClear(page:Page){await expect.poll(async()=>(await charts(page)).every((item:any)=>!item.cursor.visible&&item.cursor.requestedTime===null)).toBe(true);}
async function hitCursors(page:Page,time:number,id:string,visible=periods){
 await cursorDate(page,time);await expect.poll(async()=>(await charts(page,time)).map((item:any)=>[item.chartId,item.cursor.visible])).toEqual(periods.map(weeks=>[`weeks-${weeks}`,visible.includes(weeks)]));const result=await overview(page);
 for(const item of await charts(page,time)){if(!visible.includes(Number(item.chartId.slice(6)))){expect(item.cursor.time).toBeNull();continue;}const value=result.panels.find((pane:any)=>`weeks-${pane.weeks}`===item.chartId).series.find((series:any)=>series.asset.id===id).points.find((point:any)=>point.time===time).pct;expect(item.cursor.time).toBe(time);expect(item.cursor.anchorId).toBe(id);expect(item.cursor.x).toBeCloseTo(item.x,4);expect(item.cursor.price).toBeCloseTo(value,10);expect(item.cursor.y).toBeCloseTo(item.series.find((series:any)=>series.id===id).y,4);}
}
async function through(page:Page,endTime:number,checkLatestDelivery=true){
 // A reused query need not have a new transport delivery. Check the actual
 // rendered charts rather than the explicit fixture's most recent API reply.
 if(checkLatestDelivery)await expect.poll(async()=>(await charts(page)).map((item:any)=>item.lastClosedTime)).toEqual(periods.map(()=>endTime));
 for(const weeks of periods)await expect(plot(page,weeks)).toHaveAttribute('data-baseline-time',String(endTime-weeks*7*day));
 await expect(panel(page).locator('.comparison-end-date')).toContainText(`${comparisonDate(endTime)} UTC`);
}
async function frames(page:Page){await page.evaluate(()=>new Promise<void>(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))));}
async function enter(page:Page){await page.getByRole('tab',{name:'Comparison',exact:true}).click();await expect(panel(page)).toBeVisible();}
async function loaded(page:Page,counts=[7,7,7,7]){
 await expect(page.getByTestId('comparison-chart')).toHaveCount(4);
 for(const [index,weeks] of periods.entries())await expect(plot(page,weeks)).toHaveAttribute('data-series-count',String(counts[index]));
 await expect.poll(()=>resources(page)).toEqual({charts:4,observers:8,listeners:4});
}
async function saved(page:Page,weeks:number,assets:string[]){await page.addInitScript(view=>{const key='cryptodesk-explicit-test-comparison-view';if(sessionStorage.getItem(key)===null)sessionStorage.setItem(key,JSON.stringify(view));},{weeks,assets});}
async function add(page:Page,symbol:string,exchange='Hyperliquid',market='Perpetual',quote='USDC'){
 await page.getByRole('button',{name:'Add comparison asset',exact:true}).click();const picker=page.getByLabel('Comparison assets',{exact:true});
 await picker.getByRole('button',{name:'All',exact:true}).click();await picker.getByRole('button',{name:'All sources',exact:true}).click();await picker.getByRole('textbox',{name:'Search instruments',exact:true}).fill(symbol);
 await picker.getByRole('button',{name:`${symbol} ${exchange} ${market} ${quote}`,exact:true}).click();
}

test('Snapshot exports all loaded series in four periods including hidden assets, gaps and failures without fetching',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>(window as any).__testComparisonSeries({TON:{missingBaselineWeeks:[8,12]},BTC:{gaps:[80]}}));await enter(page);await loaded(page,[7,7,6,6]);
 await legend(page,2,'BTC').click();const before=await groupCalls(page),dataCalls=await calls(page),shown=await overview(page);
 const snapshot=panel(page).getByRole('button',{name:'Snapshot',exact:true});await expect(snapshot).toBeEnabled();await snapshot.click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonSnapshot)).toEqual(shown.panels);await expect(panel(page)).not.toContainText('Saved 4 snapshot files:');
 expect(await page.evaluate(()=>(window as any).__testComparisonSnapshot)).toEqual(shown.panels);expect(await groupCalls(page)).toBe(before);expect(await calls(page)).toEqual(dataCalls);
 expect(await page.evaluate(()=>(window as any).__testComparisonSnapshotPaths)).toEqual(shown.panels.map((item:any)=>`/explicit-test/snapshots/${new Date(item.baselineTime*1000).toISOString().slice(0,10)}_w${item.weeks}.txt`));await expect(panel(page)).not.toContainText('/explicit-test/snapshots/');
 await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());await navigate(page,'Prev').click();await expect(snapshot).toBeDisabled();
 await page.evaluate(()=>(window as any).__testComparisonReleaseOverview((window as any).__testComparisonPendingOverview()[0]));await through(page,shown.panels[0].lastClosedTime-day);await loaded(page);await snapshot.click();
 const shifted=await page.evaluate(()=>(window as any).__testComparisonSnapshot);expect(shifted.map((item:any)=>item.baselineTime)).toEqual(shown.panels.map((item:any)=>item.baselineTime-day));
 await layout(page,'Single chart').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(1);await expect(snapshot).toBeEnabled();await snapshot.click();await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonSnapshot.length)).toBe(1);await expect(panel(page)).not.toContainText('Saved 1 snapshot file:');
 expect((await page.evaluate(()=>(window as any).__testComparisonSnapshot)).map((item:any)=>[item.weeks,item.lastClosedTime])).toEqual([[4,shown.panels[0].lastClosedTime-day]]);
});

test('Snapshot failures remain retryable and empty selections cannot export',async({page})=>{
 await saved(page,4,['BTC']);await openTestApp(page);await enter(page);await loaded(page,[1,1,1,1]);const snapshot=panel(page).getByRole('button',{name:'Snapshot',exact:true});
 await page.evaluate(()=>(window as any).__testComparisonErrors({snapshot:'Folder is read-only'}));await snapshot.click();await expect(panel(page).getByRole('alert')).toHaveText('Snapshot failed: Folder is read-only');await expect(snapshot).toBeEnabled();
 await page.evaluate(()=>(window as any).__testComparisonErrors({}));await snapshot.click();await expect(panel(page).getByRole('alert')).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonSnapshot?.length)).toBe(4);await expect(panel(page)).not.toContainText('Saved 4 snapshot files:');
 await page.getByRole('button',{name:'Remove BTC from comparison',exact:true}).click();await expect(snapshot).toBeDisabled();
});

test('Settings Comparison persists an applied Snapshot folder and exports there, with default reset',async({page})=>{
 await openTestApp(page);await enter(page);await loaded(page);
 await page.getByRole('button',{name:'Open settings',exact:true}).click();const settings=page.getByRole('dialog',{name:'Workspace settings',exact:true});await settings.getByRole('tab',{name:'Comparison',exact:true}).click();
 const input=settings.getByRole('textbox',{name:'Comparison snapshot folder',exact:true}),apply=settings.getByRole('button',{name:'Apply Comparison snapshot folder',exact:true});
 await expect(input).toHaveValue('/explicit-test/snapshots');await input.fill('/chosen/snapshots');await apply.click();await expect(settings.getByLabel('Applied Comparison folder',{exact:true})).toContainText('/chosen/snapshots');await expect(apply).toBeDisabled();
 await settings.getByRole('button',{name:'Close settings',exact:true}).click();await loaded(page);await panel(page).getByRole('button',{name:'Snapshot',exact:true}).click();await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonSnapshotPaths?.every((path:string)=>path.startsWith('/chosen/snapshots/')))).toBe(true);await expect(panel(page)).not.toContainText('/chosen/snapshots/');
 await reloadTestApp(page);await page.getByRole('button',{name:'Open settings',exact:true}).click();await settings.getByRole('tab',{name:'Comparison',exact:true}).click();await expect(input).toHaveValue('/chosen/snapshots');
 await input.fill('');await apply.click();await expect(input).toHaveValue('/explicit-test/snapshots');await settings.getByRole('button',{name:'Choose Comparison snapshot folder',exact:true}).click();await expect(settings.getByRole('alert')).toContainText('Native folder dialog unavailable');await expect(input).toBeEnabled();
});

const periodDialog=(page:Page)=>page.getByRole('dialog',{name:'Snapshot period',exact:true});
const periodButton=(page:Page)=>page.getByRole('button',{name:'Snapshot period',exact:true});
const periodRequests=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonSnapshotPeriods());

test('Snapshot period validates days, traps focus and exports hidden selected assets at the pinned four-chart cutoff',async({page})=>{
 await openTestApp(page);await enter(page);await loaded(page);await legend(page,2,'BTC').click();await navigate(page,'Prev').click();await loaded(page);
 const shown=await overview(page),groups=await groupCalls(page);await page.evaluate(()=>(window as any).__testComparisonSnapshotPeriodResult({exportedDays:3}));await periodButton(page).click();
 const dialog=periodDialog(page),input=dialog.getByRole('spinbutton',{name:'Number of days',exact:true}),exportButton=dialog.getByRole('button',{name:'Export',exact:true});
 await expect(input).toBeFocused();await expect(input).toHaveValue('28');await input.press('Shift+Tab');await expect(exportButton).toBeFocused();await exportButton.press('Tab');await expect(input).toBeFocused();
 for(const value of ['0','1.5','367','']){await input.fill(value);await expect(exportButton).toBeDisabled();await expect(dialog.getByRole('alert')).toContainText('1 to 366');}
 await input.fill('5');await exportButton.click();await expect(dialog).toContainText('3 of 5 days exported');await expect(dialog).toContainText('12 files.');await expect(dialog).toContainText(`${comparisonDate(shown.panels[0].lastClosedTime-86*day)} UTC`);
 expect(await periodRequests(page)).toEqual([{requestId:expect.stringMatching(/^comparison-snapshot-/),view:{weeks:4,assets:['BTC','ETH','TON','HYPE','ZEN','APT','NEAR']},periods:[2,4,8,12],endTime:shown.panels[0].lastClosedTime,days:5}]);
 await expect(dialog).toContainText('Dates without a shared starting candle');await expect(dialog.getByLabel('Snapshot files location')).toHaveText('/explicit-test/snapshots');expect(await groupCalls(page)).toBe(groups);
 await dialog.getByRole('button',{name:'Close',exact:true}).click();await expect(periodButton(page)).toBeFocused();await expect(legend(page,2,'BTC')).toHaveAttribute('aria-pressed','false');
});

test('Snapshot period uses the saved custom Single chart period and reports one file per day',async({page})=>{
 await saved(page,26,['BTC','ETH']);await openTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);await layout(page,'Single chart').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(1);
 await page.evaluate(()=>(window as any).__testComparisonSnapshotPeriodResult({directory:'/custom destination/exported snapshots'}));
 await periodButton(page).click();const dialog=periodDialog(page);await dialog.getByRole('spinbutton',{name:'Number of days',exact:true}).fill('2');await dialog.getByRole('button',{name:'Export',exact:true}).click();
 await expect(dialog.getByLabel('Snapshot files location')).toHaveText('/custom destination/exported snapshots');
 await expect(dialog).toContainText('2 of 2 days exported');await expect(dialog).toContainText('2 files.');expect((await periodRequests(page))[0]).toMatchObject({view:{weeks:26,assets:['BTC','ETH']},periods:[26],days:2});await dialog.press('Escape');await expect(dialog).toHaveCount(0);await expect(periodButton(page)).toBeFocused();
});

test('Snapshot period errors remain retryable and Cancel discards late completions',async({page})=>{
 await openTestApp(page);await enter(page);await loaded(page);await page.evaluate(()=>(window as any).__testComparisonErrors({snapshotPeriod:'History unavailable'}));await periodButton(page).click();const dialog=periodDialog(page);
 await dialog.getByRole('button',{name:'Export',exact:true}).click();await expect(dialog.getByRole('alert')).toHaveText('History unavailable');await expect(dialog.getByRole('button',{name:'Export',exact:true})).toBeEnabled();
 await page.evaluate(()=>{(window as any).__testComparisonErrors({});(window as any).__testComparisonHoldNextSnapshotPeriod();});await dialog.getByRole('button',{name:'Export',exact:true}).click();await expect(dialog.getByRole('status')).toHaveText('Exporting snapshots…');
 const id=(await periodRequests(page)).at(-1).requestId;await expect(panel(page)).toHaveAttribute('inert','');await dialog.getByRole('button',{name:'Cancel',exact:true}).click();await expect(dialog).toHaveCount(0);await expect(periodButton(page)).toBeFocused();await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(id);
 await page.evaluate(id=>(window as any).__testComparisonReleaseSnapshotPeriod(id),id);await frames(page);await expect(dialog).toHaveCount(0);
 await periodButton(page).click();await page.evaluate(()=>(window as any).__testComparisonHoldNextSnapshotPeriod());await dialog.getByRole('button',{name:'Export',exact:true}).click();const next=(await periodRequests(page)).at(-1).requestId;await dialog.press('Escape');await expect(dialog).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(next);await page.evaluate(id=>(window as any).__testComparisonReleaseSnapshotPeriod(id),next);
});

test('Snapshot period cancellation failure after a settled export restores retry rather than leaving busy state',async({page})=>{
 await openTestApp(page);await enter(page);await loaded(page);await page.evaluate(()=>{
  (window as any).__testComparisonHoldNextSnapshotPeriod();
  const app=window.go!.main!.App!,original=app.CancelComparisonRequest;
  app.CancelComparisonRequest=async(id:string)=>{if(!id.startsWith('comparison-snapshot-'))return original(id);(window as any).__testComparisonRejectSnapshotPeriod(id,'Export cancelled');await new Promise<void>(resolve=>setTimeout(resolve,0));throw Error('Cancellation bridge failed');};
 });
 await periodButton(page).click();const dialog=periodDialog(page);await dialog.getByRole('button',{name:'Export',exact:true}).click();await expect(dialog.getByRole('status')).toBeVisible();await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(dialog.getByRole('alert')).toContainText('Could not cancel export: Cancellation bridge failed');await expect(dialog.getByRole('button',{name:'Export',exact:true})).toBeEnabled();await expect(dialog.getByRole('spinbutton',{name:'Number of days',exact:true})).toBeEnabled();
});

test('Snapshot period cancels when settings suspends Comparison and late results cannot reopen it',async({page})=>{
 await openTestApp(page);await enter(page);await loaded(page);await page.evaluate(()=>(window as any).__testComparisonHoldNextSnapshotPeriod());await periodButton(page).click();await periodDialog(page).getByRole('button',{name:'Export',exact:true}).click();const id=(await periodRequests(page))[0].requestId;
 // A host shortcut may open settings while the modal owns physical input.
 await page.getByRole('button',{name:'Open settings',exact:true}).evaluate((element:HTMLButtonElement)=>element.click());const settings=page.getByRole('dialog',{name:'Workspace settings',exact:true});await expect(settings).toBeVisible();await expect(periodDialog(page)).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(id);
 await page.evaluate(id=>(window as any).__testComparisonReleaseSnapshotPeriod(id),id);await settings.getByRole('button',{name:'Close settings',exact:true}).click();await loaded(page);await expect(periodDialog(page)).toHaveCount(0);await expect(periodButton(page)).toBeEnabled();
});

test('default overview uses one shared close history for ordered 2/4/8/12-week charts in a responsive 2x2 grid',async({page},testInfo)=>{
 await page.setViewportSize({width:1566,height:1080});await openTestApp(page);expect(await groupCalls(page)).toBe(0);await enter(page);await loaded(page);
 await expect(layout(page,'Four charts')).toHaveAttribute('aria-pressed','true');await expect(page.getByRole('spinbutton',{name:'Comparison weeks',exact:true})).toHaveCount(0);await expect(page.getByLabel('Common comparison periods',{exact:true})).toHaveCount(0);
 expect(await page.getByTestId('comparison-chart').evaluateAll(elements=>elements.map(element=>element.getAttribute('data-comparison-chart-id')))).toEqual(periods.map(weeks=>`weeks-${weeks}`));
 const result=await overview(page);expect(result.panels.map((item:any)=>item.weeks)).toEqual(periods);expect(await groupCalls(page)).toBe(1);expect((await calls(page)).data).toBe(0);expect((await calls(page)).save).toBe(0);
 expect(new Set(result.panels.map((item:any)=>item.asOf)).size).toBe(1);expect(new Set(result.panels.map((item:any)=>item.lastClosedTime)).size).toBe(1);
 const closes=new Map<string,number>();
 for(const item of result.panels){
  expect(item.baselineTime).toBe(item.lastClosedTime-item.weeks*7*day);expect(item.baselineTime%day).toBe(0);expect(item.lastClosedTime+day).toBeLessThanOrEqual(item.asOf);
  for(const series of item.series){
   expect(series.points).toHaveLength(item.weeks*7+1);const baseline=series.points[0];expect(baseline).toMatchObject({time:item.baselineTime,pct:0});
   for(const point of series.points){const key=`${series.asset.id}:${point.time}`;if(closes.has(key))expect(point.close).toBe(closes.get(key));else closes.set(key,point.close);expect(point.pct).toBeCloseTo((point.close/baseline.close-1)*100,10);}
  }
  await expect(legend(page,item.weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,840 USDC');
 }
 expect(new Set((await charts(page)).map((item:any)=>item.chartId))).toEqual(new Set(periods.map(weeks=>`weeks-${weeks}`)));expect(await page.evaluate(()=>(window as any).__testComparisonChart())).toBeNull();
 const boxes=await Promise.all(periods.map(weeks=>region(page,weeks).boundingBox()));for(const box of boxes)expect(box).not.toBeNull();expect(boxes[0]!.x).toBeCloseTo(boxes[2]!.x,0);expect(boxes[1]!.x).toBeCloseTo(boxes[3]!.x,0);expect(boxes[0]!.y).toBeCloseTo(boxes[1]!.y,0);expect(boxes[2]!.y).toBeGreaterThan(boxes[0]!.y);expect(boxes[1]!.x).toBeGreaterThan(boxes[0]!.x);
 // Font/line-height rounding can extend the bottom host a fraction of a pixel.
 for(const weeks of periods){const bounds=(await plot(page,weeks).boundingBox())!;await expect(plot(page,weeks)).toBeInViewport({ratio:1-1/bounds.height});}await page.screenshot({path:testInfo.outputPath('comparison-overview-default-2x2.png')});
 // CI falls back to wider font metrics than local Ubuntu installations.
 // Preserve full-size plots without relying on that particular system font.
 await page.addStyleTag({content:':root{font-family:"DejaVu Sans",sans-serif}'});await frames(page);expect(await page.evaluate(()=>getComputedStyle(document.documentElement).fontFamily)).toContain('DejaVu Sans');
 for(const weeks of periods){const bounds=(await plot(page,weeks).boundingBox())!;await expect(plot(page,weeks)).toBeInViewport({ratio:1-1/bounds.height});}await page.screenshot({path:testInfo.outputPath('comparison-overview-dejavu.png')});
 for(const weeks of periods){const item=region(page,weeks).getByLabel('Comparison legend',{exact:true});await item.scrollIntoViewIfNeeded();await expect(item).toBeInViewport({ratio:1});}expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(1566);expect(await groupCalls(page)).toBe(1);await page.screenshot({path:testInfo.outputPath('comparison-overview-lower-legends.png')});
 await page.setViewportSize({width:900,height:1200});await reloadTestApp(page);await enter(page);await loaded(page);await frames(page);expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(900);
 const fresh=await overview(page);for(const item of fresh.panels){const first=(await charts(page,item.baselineTime)).find((value:any)=>value.chartId===`weeks-${item.weeks}`),last=(await charts(page,item.lastClosedTime)).find((value:any)=>value.chartId===`weeks-${item.weeks}`),bounds=(await plot(page,item.weeks).boundingBox())!;expect(first.x).toBeGreaterThanOrEqual(0);expect(last.x+last.leftWidth).toBeLessThanOrEqual(bounds.width);}await panel(page).screenshot({path:testInfo.outputPath('comparison-overview-900.png')});
 await page.setViewportSize({width:700,height:1200});await frames(page);const narrow=await Promise.all(periods.map(weeks=>region(page,weeks).boundingBox()));for(let i=1;i<narrow.length;i++){expect(narrow[i]!.x).toBeCloseTo(narrow[0]!.x,0);expect(narrow[i]!.y).toBeGreaterThan(narrow[i-1]!.y);}
 // Below the existing 900px desktop shell minimum, test the overview's
 // one-column fallback without asserting a new minimum width for the app.
 const sizing=await panel(page).locator('.comparison-grid').evaluate(element=>({width:element.clientWidth,scroll:element.scrollWidth,appMin:parseFloat(getComputedStyle(document.querySelector('.app-shell')!).minWidth),document:document.documentElement.scrollWidth}));expect(sizing.scroll).toBeLessThanOrEqual(sizing.width);expect(sizing.document).toBeLessThanOrEqual(Math.max(700,sizing.appMin));for(const box of narrow)expect(box!.width).toBeLessThanOrEqual(sizing.width);expect(await groupCalls(page)).toBe(1);expect(await resources(page)).toEqual({charts:4,observers:8,listeners:4});
});

test('overview hover shares source and UTC date while each chart keeps its native closes and viewport',async({page},testInfo)=>{
 await saved(page,26,['BTC','ETH']);await openTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);await plot(page,2).scrollIntoViewIfNeeded();await frames(page);
 const result=await overview(page),time=result.panels[0].lastClosedTime-7*day,before=await charts(page,time),canvases=await Promise.all(periods.map(weeks=>plot(page,weeks).locator('canvas').first().elementHandle())),beforeCalls=await calls(page),groups=await groupCalls(page);
 const bounds=(await plot(page,2).boundingBox())!;await page.mouse.move(bounds.x+bounds.width/2,bounds.y+130);await page.mouse.wheel(0,-180);
 await expect.poll(async()=>{const item=(await charts(page,time)).find((value:any)=>value.chartId==='weeks-2');return item.logicalRange.to-item.logicalRange.from;}).toBeLessThan(before[0].logicalRange.to-before[0].logicalRange.from);
 await page.mouse.move(0,0);await frames(page);const zoomed=await charts(page,time);for(const item of zoomed.filter((value:any)=>value.chartId!=='weeks-2'))expect(item.logicalRange).toEqual(before.find((value:any)=>value.chartId===item.chartId).logicalRange);
 const rendered=zoomed.find((item:any)=>item.chartId==='weeks-2'),line=rendered.series.find((item:any)=>item.symbol==='BTC'),hoverBounds=(await plot(page,2).boundingBox())!;expect(Number.isFinite(line.y)).toBe(true);
 await page.mouse.move(hoverBounds.x+rendered.leftWidth+rendered.x,hoverBounds.y+line.y);await expect(region(page,2).getByRole('tooltip')).toHaveCount(0);await expect(legend(page,2,'BTC')).toHaveAttribute('data-highlighted','true');await expect(region(page,2).locator('.comparison-readout')).toContainText(`${comparisonDate(time)} UTC`);await expect(legend(page,2,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,770 USDC');
 await highlighted(page,'BTC');await expect.poll(async()=>(await charts(page)).map((item:any)=>[item.chartId,item.pointerId])).toEqual(periods.map(weeks=>[`weeks-${weeks}`,weeks===2?'BTC':null]));
 for(const weeks of [4,8,12]){await expect(region(page,weeks).getByRole('tooltip')).toHaveCount(0);await expect(region(page,weeks).locator('.comparison-readout')).toContainText(`${comparisonDate(time)} UTC`);await expect(legend(page,weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,770 USDC');}
 await region(page,2).screenshot({path:testInfo.outputPath('comparison-overview-independent-hover.png')});
 await legend(page,4,'BTC').click();for(const weeks of periods)await expect(legend(page,weeks,'BTC')).toHaveAttribute('aria-pressed','false');
 await expect.poll(async()=>(await charts(page)).every((item:any)=>item.series.find((series:any)=>series.symbol==='BTC').visible===false&&item.series.find((series:any)=>series.symbol==='BTC').dotsVisible===false)).toBe(true);await expect(panel(page).getByRole('tooltip')).toHaveCount(0);
 const after=await charts(page);for(const item of after)expect(item.logicalRange).toEqual(zoomed.find((value:any)=>value.chartId===item.chartId).logicalRange);for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);
 await legend(page,2,'ETH').click();await expect.poll(async()=>(await charts(page)).every((item:any)=>item.series.every((series:any)=>!series.visible&&!series.dotsVisible))).toBe(true);await expect(panel(page).getByRole('alert')).toHaveCount(0);
 expect(await calls(page)).toEqual(beforeCalls);expect(await groupCalls(page)).toBe(groups);expect(await resources(page)).toEqual({charts:4,observers:8,listeners:4});
 await legend(page,12,'BTC').click();await expect.poll(async()=>(await charts(page)).every((item:any)=>item.series.find((series:any)=>series.symbol==='BTC').visible)).toBe(true);
});

test('missing long baselines leave short windows usable and shared missing closes remain gaps in every panel',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>(window as any).__testComparisonSeries({TON:{missingBaselineWeeks:[8,12]},BTC:{gaps:[80]}}));await enter(page);await loaded(page,[7,7,6,6]);const result=await overview(page);
 for(const weeks of [2,4]){await expect(region(page,weeks).getByLabel('Unavailable comparison assets',{exact:true})).toHaveCount(0);expect(result.panels.find((item:any)=>item.weeks===weeks).series.find((series:any)=>series.asset.id==='TON').points[0].pct).toBe(0);}
 for(const weeks of [8,12]){const item=result.panels.find((item:any)=>item.weeks===weeks);await expect(region(page,weeks).getByLabel('Unavailable comparison assets',{exact:true})).toContainText('TON');await expect(region(page,weeks)).toContainText(comparisonDate(item.baselineTime));expect(item.series.find((series:any)=>series.asset.id==='TON').points).toEqual([]);}
 const time=result.panels[0].lastClosedTime-4*day;for(const item of result.panels)expect(item.series.find((series:any)=>series.asset.id==='BTC').points.find((point:any)=>point.time===time)).toMatchObject({close:null,pct:null});
 const rendered=(await charts(page,time)).find((item:any)=>item.chartId==='weeks-2');await plot(page,2).scrollIntoViewIfNeeded();await frames(page);const bounds=(await plot(page,2).boundingBox())!;await page.mouse.move(bounds.x+rendered.leftWidth+rendered.x,bounds.y+100);await expect(legend(page,2,'BTC').locator('.comparison-legend-price')).toHaveText('Close —');await expect(legend(page,4,'BTC').locator('.comparison-legend-price')).toHaveText('Close —');expect(await groupCalls(page)).toBe(1);
});

test('shared asset edits refresh one overview group and preserve the single-chart period across layout changes and reload',async({page})=>{
 await saved(page,26,['BTC','ETH']);await openTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);expect((await page.evaluate(()=>(window as any).__testComparisonView())).weeks).toBe(26);
 await page.getByRole('button',{name:'Remove ETH from comparison',exact:true}).click();await loaded(page,[1,1,1,1]);expect(await groupCalls(page)).toBe(2);
 await add(page,'DCR','Binance','Spot','USDT');await loaded(page,[2,2,2,2]);expect(await groupCalls(page)).toBe(3);for(const weeks of periods)await expect(legend(page,weeks,'DCR')).toContainText('USDT');
 expect(await page.evaluate(()=>(window as any).__testComparisonView())).toEqual({weeks:26,assets:['BTC','binance|spot|DCRUSDT']});
 const writes=(await calls(page)).save;await layout(page,'Single chart').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(1);await expect(page.getByRole('spinbutton',{name:'Comparison weeks',exact:true})).toHaveValue('26');await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:1});expect(await groupCalls(page)).toBe(3);expect((await calls(page)).save).toBe(writes);
 await panel(page).getByRole('button',{name:'8w',exact:true}).click();await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonView().weeks)).toBe(8);await layout(page,'Four charts').click();await loaded(page,[2,2,2,2]);expect(await groupCalls(page)).toBe(4);
 await reloadTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);await expect(layout(page,'Four charts')).toHaveAttribute('aria-pressed','true');expect(await page.evaluate(()=>(window as any).__testComparisonView())).toEqual({weeks:8,assets:['BTC','binance|spot|DCRUSDT']});expect((await calls(page)).data).toBe(0);
});

test('late overview responses cannot replace a newer layout or shared asset selection',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());await enter(page);await expect.poll(async()=>(await pending(page)).length).toBe(1);const old=(await pending(page))[0];
 await layout(page,'Single chart').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(1);await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:1});await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(old);
 await page.evaluate(id=>(window as any).__testComparisonReleaseOverview(id),old);await frames(page);await expect(page.getByTestId('comparison-chart')).toHaveCount(1);await expect(layout(page,'Single chart')).toHaveAttribute('aria-pressed','true');
 await layout(page,'Four charts').click();await loaded(page);await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();await expect.poll(async()=>(await pending(page)).length).toBe(1);const obsolete=(await pending(page))[0];
 await page.getByRole('button',{name:'Remove ETH from comparison',exact:true}).click();await loaded(page,[6,6,6,6]);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(obsolete);const groups=await groupCalls(page);
 await page.evaluate(id=>(window as any).__testComparisonReleaseOverview(id),obsolete);await frames(page);await loaded(page,[6,6,6,6]);for(const weeks of periods)await expect(region(page,weeks).getByLabel('Comparison legend',{exact:true})).not.toContainText('ETH');expect(await groupCalls(page)).toBe(groups);
});

test('settings and navigation cancel a grouped refresh, release all four charts and restore shared visibility',async({page})=>{
 await openTestApp(page);await enter(page);await loaded(page);await legend(page,2,'BTC').click();await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();await expect.poll(async()=>(await pending(page)).length).toBe(1);const old=(await pending(page))[0];
 await page.getByRole('button',{name:'Open settings',exact:true}).click();const settings=page.getByRole('dialog',{name:'Workspace settings',exact:true});await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(old);const groups=await groupCalls(page);
 await page.evaluate(id=>(window as any).__testComparisonReleaseOverview(id),old);await frames(page);expect(await charts(page)).toEqual([]);expect(await groupCalls(page)).toBe(groups);await settings.getByRole('button',{name:'Close settings',exact:true}).click();await loaded(page);for(const weeks of periods)await expect(legend(page,weeks,'BTC')).toHaveAttribute('aria-pressed','false');
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});expect(await charts(page)).toEqual([]);const hiddenGroups=await groupCalls(page);await page.mouse.move(500,500);await frames(page);expect(await groupCalls(page)).toBe(hiddenGroups);
 await enter(page);await loaded(page);for(const weeks of periods)await expect(legend(page,weeks,'BTC')).toHaveAttribute('aria-pressed','false');await expect.poll(()=>resources(page)).toEqual({charts:4,observers:8,listeners:4});
});

test('an intentionally empty shared selection stays empty without provider work in either layout or after reload',async({page})=>{
 await saved(page,13,[]);await openTestApp(page);await enter(page);await expect(panel(page)).toContainText('Add assets to compare');expect(await groupCalls(page)).toBe(0);expect((await calls(page)).data).toBe(0);expect(await resources(page)).toEqual({charts:0,observers:0,listeners:0});
 for(const name of ['Prev','Today','Next'] as const)await expect(navigate(page,name)).toBeDisabled();
 await layout(page,'Single chart').click();await expect(page.getByRole('spinbutton',{name:'Comparison weeks',exact:true})).toHaveValue('13');await layout(page,'Four charts').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(0);expect(await groupCalls(page)).toBe(0);expect((await calls(page)).data).toBe(0);
 await reloadTestApp(page);await enter(page);await expect(panel(page)).toContainText('Add assets to compare');expect(await groupCalls(page)).toBe(0);await add(page,'BTC');await loaded(page,[1,1,1,1]);expect(await groupCalls(page)).toBe(1);
 const remove=page.getByLabel('Selected comparison assets',{exact:true}).getByRole('button',{name:/^Remove .* from comparison$/});await remove.click();await expect(panel(page)).toContainText('Add assets to compare');await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});expect(await groupCalls(page)).toBe(1);
});

test('grouped data failures remain retryable without rendering partial invented panels',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>(window as any).__testComparisonErrors({data:'Daily overview source unavailable'}));await enter(page);await expect(panel(page).getByRole('alert')).toContainText('Daily overview source unavailable');await expect(page.getByTestId('comparison-chart')).toHaveCount(0);expect(await resources(page)).toEqual({charts:0,observers:0,listeners:0});expect(await groupCalls(page)).toBe(1);expect((await calls(page)).data).toBe(0);
 await page.evaluate(()=>(window as any).__testComparisonErrors({}));await panel(page).getByRole('button',{name:'Retry daily data',exact:true}).click();await loaded(page);expect(await groupCalls(page)).toBe(2);await expect(panel(page).getByRole('alert')).toHaveCount(0);
});

test('one UTC rollover refresh advances all four cutoffs together and stops scheduling while hidden',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,10,28,23,59,50)});await openTestApp(page);await enter(page);await loaded(page);const before=await overview(page);expect(await groupCalls(page)).toBe(1);
 await page.clock.fastForward(16000);await expect.poll(()=>groupCalls(page)).toBe(2);await loaded(page);const after=await overview(page);
 for(const [index,item] of after.panels.entries()){expect(item.lastClosedTime).toBe(before.panels[index].lastClosedTime+day);expect(item.baselineTime).toBe(before.panels[index].baselineTime+day);}expect(new Set(after.panels.map((item:any)=>item.asOf)).size).toBe(1);expect((await calls(page)).data).toBe(0);expect((await calls(page)).save).toBe(0);
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});await page.clock.fastForward(86410000);await frames(page);expect(await groupCalls(page)).toBe(2);expect(await charts(page)).toEqual([]);
});

test('overview fills wide and tall windows while resize preserves chart instances, zoom and provider work',async({page},testInfo)=>{
 await page.setViewportSize({width:1920,height:1440});await openTestApp(page);await enter(page);await loaded(page);await frames(page);
 const grid=panel(page).locator('.comparison-grid'),firstBounds=(await grid.boundingBox())!;expect(firstBounds.width).toBeGreaterThan(1800);expect(firstBounds.y+firstBounds.height).toBeGreaterThan(1320);expect(firstBounds.x+firstBounds.width).toBeLessThanOrEqual(1920);
 const result=await overview(page),time=result.panels[0].lastClosedTime-7*day,initial=await charts(page,time),canvases=await Promise.all(periods.map(weeks=>plot(page,weeks).locator('canvas').first().elementHandle()));
 for(const item of initial){expect(item.fillAvailable).toBe(true);expect(item.height).toBeGreaterThan(260);}for(const weeks of periods)await expect(region(page,weeks).getByLabel('Comparison legend',{exact:true})).toBeInViewport({ratio:1});
 const bounds=(await plot(page,2).boundingBox())!;await page.mouse.move(bounds.x+bounds.width/2,bounds.y+bounds.height/2);await page.mouse.wheel(0,-180);await expect.poll(async()=>{const item=(await charts(page,time)).find((value:any)=>value.chartId==='weeks-2');return item.logicalRange.to-item.logicalRange.from;}).toBeLessThan(initial[0].logicalRange.to-initial[0].logicalRange.from);await page.mouse.move(0,0);await frames(page);
 const zoomed=await charts(page,time),before=await calls(page),groups=await groupCalls(page);await page.screenshot({path:testInfo.outputPath('comparison-overview-fill-1920x1440.png')});
 await page.setViewportSize({width:1920,height:1800});await expect.poll(async()=>(await charts(page,time)).every((item:any)=>item.height>initial.find((old:any)=>old.chartId===item.chartId).height+100)).toBe(true);
 await page.setViewportSize({width:2200,height:1800});await frames(page);expect((await grid.boundingBox())!.width).toBeGreaterThan(firstBounds.width+200);
 const resized=await charts(page,time);for(const item of resized){const old=zoomed.find((value:any)=>value.chartId===item.chartId);expect(item.logicalRange.from).toBeCloseTo(old.logicalRange.from,5);expect(item.logicalRange.to).toBeCloseTo(old.logicalRange.to,5);}for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);expect(await calls(page)).toEqual(before);expect(await groupCalls(page)).toBe(groups);expect(await resources(page)).toEqual({charts:4,observers:8,listeners:4});
 await page.screenshot({path:testInfo.outputPath('comparison-overview-fill-2200x1800.png')});
 await page.setViewportSize({width:900,height:700});await frames(page);for(const weeks of periods){expect((await plot(page,weeks).boundingBox())!.height).toBeGreaterThanOrEqual(179);const item=region(page,weeks).getByLabel('Comparison legend',{exact:true});await item.scrollIntoViewIfNeeded();await expect(item).toBeInViewport({ratio:1});}expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(900);expect(await groupCalls(page)).toBe(groups);for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);await page.screenshot({path:testInfo.outputPath('comparison-overview-minimum-scroll.png')});
});

test('Prev, Today and Next shift every fixed window by one real UTC day without changing saved choices',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,10,28,10)});await openTestApp(page);await enter(page);await loaded(page);const initial=await overview(page),latest=initial.panels[0].lastClosedTime,view=await page.evaluate(()=>(window as any).__testComparisonView());
 await expect(navigate(page,'Next')).toBeDisabled();const prevBounds=(await navigate(page,'Prev').boundingBox())!,layoutBounds=(await layout(page,'Four charts').boundingBox())!,refreshBounds=(await panel(page).getByRole('button',{name:'Refresh',exact:true}).boundingBox())!;expect(prevBounds.x).toBeGreaterThan(layoutBounds.x);expect(prevBounds.x).toBeGreaterThan(refreshBounds.x);
 await navigate(page,'Prev').click();await through(page,latest-day);await expect(navigate(page,'Next')).toBeEnabled();expect((await groupRequests(page)).at(-1).endTime).toBe(latest-day);
 const previous=await overview(page);for(const item of previous.panels){const old=initial.panels.find((value:any)=>value.weeks===item.weeks);expect(item.baselineTime).toBe(old.baselineTime-day);for(const series of item.series){const oldSeries=old.series.find((value:any)=>value.asset.id===series.asset.id);const baseline=series.points[0];expect(baseline.pct).toBe(0);for(const point of series.points){const oldPoint=oldSeries.points.find((value:any)=>value.time===point.time);if(oldPoint)expect(point.close).toBe(oldPoint.close);expect(point.pct).toBeCloseTo((point.close/baseline.close-1)*100,10);}}await expect(legend(page,item.weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,830 USDC');await expect(region(page,item.weeks).locator('.comparison-readout')).toContainText('Final daily close in this window');}
 await layout(page,'Single chart').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(1);await expect(page.getByTestId('comparison-chart')).toHaveAttribute('data-baseline-time',String(latest-day-view.weeks*7*day));await expect(panel(page).locator('.comparison-end-date')).toContainText(`${comparisonDate(latest-day)} UTC`);expect(await page.evaluate(()=>(window as any).__testComparisonRequests().at(-1).endTime)).toBe(latest-day);expect(await page.evaluate(()=>(window as any).__testComparisonLastResult().lastClosedTime)).toBe(latest-day);await expect(panel(page).locator('.comparison-readout')).toContainText('Final daily close in this window');
 await layout(page,'Four charts').click();await loaded(page);await through(page,latest-day);expect(await page.evaluate(()=>(window as any).__testComparisonView())).toEqual(view);
 await navigate(page,'Prev').click();await through(page,latest-2*day);const navigationGroups=await groupCalls(page);await navigate(page,'Next').click();await through(page,latest-day);await navigate(page,'Next').click();await through(page,latest);await expect(navigate(page,'Next')).toBeDisabled();expect(await groupCalls(page)).toBe(navigationGroups);for(const weeks of periods)await expect(region(page,weeks).locator('.comparison-readout')).toContainText('Latest completed daily close');
 await navigate(page,'Prev').click();await through(page,latest-day);const groups=await groupCalls(page);await navigate(page,'Today').click();await through(page,latest);expect(await groupCalls(page)).toBe(groups+1);await expect(navigate(page,'Next')).toBeDisabled();expect((await groupRequests(page)).at(-1).endTime).toBe(0);
 await navigate(page,'Today').click();await expect.poll(()=>groupCalls(page)).toBe(groups+2);expect(await page.evaluate(()=>(window as any).__testComparisonView())).toEqual(view);expect((await calls(page)).save).toBe(0);
});

test('historical end days stay pinned over UTC rollover until Today resumes following new closed days',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,10,28,23,59,50)});await openTestApp(page);await enter(page);await loaded(page);const initial=await overview(page),latest=initial.panels[0].lastClosedTime;
 await navigate(page,'Prev').click();await through(page,latest-day);const groups=await groupCalls(page);await page.clock.fastForward(11000);await frames(page);expect(await groupCalls(page)).toBe(groups);await through(page,latest-day);
 // Click before the 00:00:05 refresh: yesterday is now historical, so Next
 // must select that exact day rather than jumping directly to the new latest.
 await navigate(page,'Next').click();await through(page,latest);expect(await groupCalls(page)).toBe(groups);await expect(navigate(page,'Next')).toBeEnabled();const pinned=await groupCalls(page);await page.clock.fastForward(5000);await frames(page);expect(await groupCalls(page)).toBe(pinned);await through(page,latest);
 await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();await expect.poll(()=>groupCalls(page)).toBe(pinned+1);await through(page,latest);expect((await groupRequests(page)).at(-1).endTime).toBe(latest);await expect(legend(page,2,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,840 USDC');
 await navigate(page,'Today').click();await through(page,latest+day);await expect(navigate(page,'Next')).toBeDisabled();await expect(legend(page,2,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,850 USDC');const following=await groupCalls(page);
 await page.clock.fastForward(86400000);await expect.poll(()=>groupCalls(page)).toBe(following+1);await through(page,latest+2*day);expect((await groupRequests(page)).at(-1).endTime).toBe(0);await expect(legend(page,2,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,860 USDC');expect((await calls(page)).save).toBe(0);
});

test('out-of-order day navigation responses are cancelled and cannot replace the current endpoint',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,10,28,10)});await openTestApp(page);await enter(page);await loaded(page);const initial=await overview(page),latest=initial.panels[0].lastClosedTime;
 await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());await navigate(page,'Prev').click();await expect.poll(async()=>(await pending(page)).length).toBe(1);const first=(await pending(page))[0];expect((await groupRequests(page)).at(-1).endTime).toBe(latest-day);
 await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());await navigate(page,'Prev').click();await expect.poll(async()=>(await pending(page)).length).toBe(2);const second=(await pending(page)).find((id:string)=>id!==first)!;expect((await groupRequests(page)).at(-1).endTime).toBe(latest-2*day);
 await navigate(page,'Next').click();await through(page,latest-day);const groups=await groupCalls(page);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toEqual(expect.arrayContaining([first,second]));
 await page.evaluate(({first,second,panels})=>{const fixture=window as any;fixture.__testComparisonReleaseOverview(second);fixture.__testComparisonReleaseOverview(first,{panels});},{first,second,panels:initial.panels});await frames(page);
 // The transport deliberately records the last stale delivery; only the
 // rendered endpoint/baselines prove that production rejected that response.
 await through(page,latest-day,false);expect(await groupCalls(page)).toBe(groups);await expect(navigate(page,'Next')).toBeEnabled();
 await navigate(page,'Today').click();await through(page,latest);await expect(navigate(page,'Next')).toBeDisabled();expect((await groupRequests(page)).at(-1).endTime).toBe(0);expect((await calls(page)).save).toBe(0);
});

test('main controls and asset rows are truly centered while Prev, Next and Today stay at the toolbar right edge',async({page},testInfo)=>{
 await page.setViewportSize({width:1920,height:1440});await openTestApp(page);await enter(page);await loaded(page);
 const measure=()=>panel(page).locator('.comparison-controls').evaluate(bar=>{
  const rect=(element:Element)=>{const value=element.getBoundingClientRect();return{left:value.left,right:value.right,top:value.top,bottom:value.bottom,width:value.width,height:value.height};},toolbar=rect(bar),main=bar.querySelector('.comparison-main-controls')!,dates=rect(bar.querySelector('.comparison-date-controls')!),style=getComputedStyle(bar),controls=[...main.querySelectorAll('button,input')].map(rect).filter(value=>value.width>0&&value.height>0),mainBounds={left:Math.min(...controls.map(value=>value.left)),right:Math.max(...controls.map(value=>value.right)),top:Math.min(...controls.map(value=>value.top)),bottom:Math.max(...controls.map(value=>value.bottom))},assets=bar.closest('#comparison-panel')!.querySelector('.comparison-assets')!,assetBounds=rect(assets),rows:Array<{top:number;left:number;right:number}>=[];
  for(const chip of [...assets.querySelectorAll('.comparison-asset')].map(rect)){let row=rows.find(value=>Math.abs(value.top-chip.top)<1);if(!row){row={top:chip.top,left:chip.left,right:chip.right};rows.push(row);}else{row.left=Math.min(row.left,chip.left);row.right=Math.max(row.right,chip.right);}}
  return{toolbar,main:mainBounds,mainBox:rect(main),dates,rightEdge:toolbar.right-parseFloat(style.paddingRight)-parseFloat(style.borderRightWidth),assets:assetBounds,rows};
 });
 const check=async()=>{
  await frames(page);const value=await measure();expect(Math.abs((value.main.left+value.main.right)/2-(value.toolbar.left+value.toolbar.right)/2)).toBeLessThanOrEqual(1);expect(Math.abs(value.dates.right-value.rightEdge)).toBeLessThanOrEqual(1);
  if(page.viewportSize()!.width>1100){expect(Math.abs((value.mainBox.top+value.mainBox.bottom)/2-(value.toolbar.top+value.toolbar.bottom)/2)).toBeLessThanOrEqual(1);expect(Math.abs((value.dates.top+value.dates.bottom)/2-(value.toolbar.top+value.toolbar.bottom)/2)).toBeLessThanOrEqual(1);}
  if(Math.min(value.main.bottom,value.dates.bottom)-Math.max(value.main.top,value.dates.top)>1)expect(value.main.right).toBeLessThanOrEqual(value.dates.left-4);
  for(const row of value.rows)expect(Math.abs((row.left+row.right)/2-(value.assets.left+value.assets.right)/2)).toBeLessThanOrEqual(1);await expect(page.getByRole('group',{name:'Comparison date navigation',exact:true}).getByRole('button')).toHaveText(['Prev','Next','Today']);expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width);
 };
 await check();await page.screenshot({path:testInfo.outputPath('comparison-toolbar-centered-wide.png')});const groups=await groupCalls(page),before=await calls(page);for(const width of [1280,1101,1100]){await page.setViewportSize({width,height:1200});await check();}await page.setViewportSize({width:900,height:1200});await check();expect((await measure()).rows.length).toBeGreaterThan(1);expect(await groupCalls(page)).toBe(groups);expect(await calls(page)).toEqual(before);await page.screenshot({path:testInfo.outputPath('comparison-toolbar-centered-900.png')});
 await layout(page,'Single chart').click();await expect(page.getByTestId('comparison-chart')).toHaveCount(1);await check();for(const width of [1100,1101,1280,1920]){await page.setViewportSize({width,height:1440});await check();}await page.screenshot({path:testInfo.outputPath('comparison-toolbar-single-wide.png')});
});

test('shared hover follows the physical owner across charts and clears on leave, resize, suspension and refresh',async({page},testInfo)=>{
 await saved(page,4,['BTC','ETH']);await page.setViewportSize({width:1920,height:1440});await openTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);const result=await overview(page),time=result.panels[0].lastClosedTime-7*day,before=await calls(page),groups=await groupCalls(page),canvases=await Promise.all(periods.map(weeks=>plot(page,weeks).locator('canvas').first().elementHandle())),ranges=(await charts(page)).map((item:any)=>[item.chartId,item.logicalRange]);
 await moveToLine(page,2,'BTC',time);await highlighted(page,'BTC');await expect.poll(async()=>(await charts(page)).map((item:any)=>[item.chartId,item.pointerId])).toEqual(periods.map(weeks=>[`weeks-${weeks}`,weeks===2?'BTC':null]));
 await moveToLine(page,4,'BTC',time+day);await highlighted(page,'BTC');await frames(page);await highlighted(page,'BTC');await expect.poll(async()=>(await charts(page)).map((item:any)=>[item.chartId,item.pointerId])).toEqual(periods.map(weeks=>[`weeks-${weeks}`,weeks===4?'BTC':null]));
 await expect(region(page,4).locator('.comparison-readout')).toContainText(`${comparisonDate(time+day)} UTC`);await expect(legend(page,4,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,780 USDC');for(const weeks of [2,8,12]){await expect(region(page,weeks).locator('.comparison-readout')).toContainText(`${comparisonDate(time+day)} UTC`);await expect(legend(page,weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,780 USDC');}await expect(panel(page).getByRole('tooltip')).toHaveCount(0);await page.screenshot({path:testInfo.outputPath('comparison-hover-shared-readouts.png')});
 expect((await charts(page)).map((item:any)=>[item.chartId,item.logicalRange])).toEqual(ranges);expect(await calls(page)).toEqual(before);expect(await groupCalls(page)).toBe(groups);for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);
 await page.mouse.move(0,0);await highlighted(page,null);await cursorsClear(page);await moveToLine(page,4,'ETH',time);await highlighted(page,'ETH');await page.setViewportSize({width:1921,height:1440});await frames(page);await highlighted(page,null);await cursorsClear(page);expect(await calls(page)).toEqual(before);expect(await groupCalls(page)).toBe(groups);for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);
 await moveToLine(page,2,'BTC',time);await highlighted(page,'BTC');const settingsButton=page.getByRole('button',{name:'Open settings',exact:true});await settingsButton.focus();await settingsButton.press('Enter');const settings=page.getByRole('dialog',{name:'Workspace settings',exact:true});await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});await settings.getByRole('button',{name:'Close settings',exact:true}).press('Enter');await loaded(page,[2,2,2,2]);await highlighted(page,null);await cursorsClear(page);await expect.poll(async()=>(await charts(page)).every((item:any)=>item.pointerId===null)).toBe(true);
 await moveToLine(page,4,'BTC',time);await highlighted(page,'BTC');await page.evaluate(()=>(window as any).__testComparisonHoldNextOverview());const refresh=panel(page).getByRole('button',{name:'Refresh',exact:true});await refresh.focus();await refresh.press('Enter');await expect.poll(async()=>(await pending(page)).length).toBe(1);await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});await page.evaluate(()=>(window as any).__testComparisonReleaseOverview((window as any).__testComparisonPendingOverview()[0]));await loaded(page,[2,2,2,2]);await highlighted(page,null);await cursorsClear(page);await expect.poll(async()=>(await charts(page)).every((item:any)=>item.pointerId===null)).toBe(true);
});

test('shared hover keeps same-symbol venues distinct and never revives hidden or unavailable series',async({page})=>{
 const source='bybit|spot|GRAMUSDT',coinbase='coinbase|spot|TON-USD';await saved(page,4,['TON',coinbase,source,'BTC']);await page.setViewportSize({width:1920,height:1440});await openTestApp(page);await enter(page);await loaded(page,[4,4,4,4]);const result=await overview(page),time=result.panels[0].lastClosedTime-7*day,before=await calls(page),groups=await groupCalls(page);
 await moveToLine(page,2,source,time);await highlighted(page,source);for(const weeks of periods){const list=region(page,weeks).getByLabel('Comparison legend',{exact:true});await expect(list.locator(`[data-comparison-id="${source}"]`)).toHaveAttribute('data-highlighted','true');for(const id of ['TON',coinbase,'BTC'])await expect(list.locator(`[data-comparison-id="${id}"]`)).toHaveAttribute('data-highlighted','false');}expect(await calls(page)).toEqual(before);expect(await groupCalls(page)).toBe(groups);
 const sourceToggle=region(page,4).getByLabel('Comparison legend',{exact:true}).locator(`[data-comparison-id="${source}"]`);await sourceToggle.focus();await sourceToggle.press('Space');await highlighted(page,null);await expect.poll(async()=>(await charts(page)).every((item:any)=>item.pointerId===null)).toBe(true);await moveToLine(page,2,source,time);await expect.poll(async()=>(await charts(page)).every((item:any)=>item.hoveredId!==source&&item.series.find((series:any)=>series.id===source).visible===false&&item.series.find((series:any)=>series.id===source).dotsVisible===false)).toBe(true);expect(await groupCalls(page)).toBe(groups);
 await region(page,4).getByLabel('Comparison legend',{exact:true}).locator(`[data-comparison-id="${source}"]`).click();await highlighted(page,null);await page.evaluate(source=>(window as any).__testComparisonSeries({[source]:{missingBaselineWeeks:[8,12]}}),source);await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();await loaded(page,[4,4,3,3]);await moveToLine(page,2,source,time);
 await expect.poll(async()=>(await charts(page)).map((item:any)=>({chartId:item.chartId,ids:item.series.filter((series:any)=>series.lineWidth===4).map((series:any)=>series.id)}))).toEqual(periods.map(weeks=>({chartId:`weeks-${weeks}`,ids:weeks<=4?[source]:[]})));for(const weeks of [8,12]){await expect(region(page,weeks).getByLabel('Comparison legend',{exact:true}).locator(`[data-comparison-id="${source}"]`)).toHaveCount(0);expect((await charts(page)).find((item:any)=>item.chartId===`weeks-${weeks}`).series.some((series:any)=>series.id===source)).toBe(false);}
 await page.evaluate(source=>(window as any).__testComparisonSeries({[source]:{error:'Explicit offline source unavailable'}}),source);const refresh=panel(page).getByRole('button',{name:'Refresh',exact:true});await refresh.focus();await refresh.press('Enter');await loaded(page,[3,3,3,3]);await highlighted(page,null);for(const weeks of periods){await expect(region(page,weeks).getByLabel('Comparison legend',{exact:true}).locator(`[data-comparison-id="${source}"]`)).toHaveCount(0);expect((await charts(page)).find((item:any)=>item.chartId===`weeks-${weeks}`).series.some((series:any)=>series.id===source)).toBe(false);}expect(await groupCalls(page)).toBe(groups+2);
 await page.evaluate(()=>(window as any).__testComparisonSeries({}));await refresh.focus();await refresh.press('Enter');await loaded(page,[4,4,4,4]);await highlighted(page,null);expect(await groupCalls(page)).toBe(groups+3);expect((await calls(page)).save).toBe(before.save);
});

test('hovering a legend name highlights the exact asset in four charts and in single chart mode',async({page})=>{
 const bybit='bybit|spot|GRAMUSDT',coinbase='coinbase|spot|TON-USD';
 await saved(page,4,[bybit,coinbase]);await openTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);
 const groups=await groupCalls(page),before=await calls(page);
 const ranges=(await charts(page)).map((item:any)=>item.logicalRange);
 const canvases=await Promise.all(periods.map(weeks=>plot(page,weeks).locator('canvas').first().elementHandle()));
 const legendEntry=(id:string)=>panel(page).getByLabel('Comparison legend',{exact:true}).locator(`[data-comparison-id="${id}"]`);
 const name=(weeks:number,id:string)=>region(page,weeks).locator(`[data-comparison-id="${id}"] .comparison-legend-name`);

 await name(2,bybit).hover();
 await highlighted(page,bybit);
 await cursorsClear(page);
 await name(4,coinbase).hover();
 await highlighted(page,coinbase);
 await page.mouse.move(0,0);
 await highlighted(page,null);
 expect((await charts(page)).map((item:any)=>item.logicalRange)).toEqual(ranges);
 for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);

 await name(2,bybit).click();
 await page.mouse.move(0,0);
 await name(4,bybit).hover();
 await highlighted(page,null);
 for(const entry of await legendEntry(bybit).all())await expect(entry).toHaveAttribute('aria-pressed','false');
 expect(await calls(page)).toEqual(before);
 expect(await groupCalls(page)).toBe(groups);

 await layout(page,'Single chart').click();
 await expect(page.getByTestId('comparison-chart')).toHaveCount(1);
 await legendEntry(coinbase).locator('.comparison-legend-name').hover();
 await expect(legendEntry(coinbase)).toHaveAttribute('data-highlighted','true');
 await expect.poll(async()=>(await charts(page))[0].series.map((series:any)=>[series.id,series.lineWidth])).toEqual([[bybit,2],[coinbase,4]]);
 await page.mouse.move(0,0);
 await expect(legendEntry(coinbase)).toHaveAttribute('data-highlighted','false');
 await expect.poll(async()=>(await charts(page))[0].series.every((series:any)=>series.lineWidth===2)).toBe(true);
});

test('global crosshair uses one exact UTC day and each pane own source ordinate including negative and zero values',async({page},testInfo)=>{
 await saved(page,4,['BTC','ETH']);await page.setViewportSize({width:1920,height:1440});await openTestApp(page);await enter(page);await loaded(page,[2,2,2,2]);const result=await overview(page),latest=result.panels[0].lastClosedTime,time=latest-7*day,before=await calls(page),groups=await groupCalls(page),ranges=(await charts(page)).map((item:any)=>[item.chartId,item.logicalRange]),canvases=await Promise.all(periods.map(weeks=>plot(page,weeks).locator('canvas').first().elementHandle()));
 await moveToLine(page,2,'BTC',time);await hitCursors(page,time,'BTC');expect(new Set((await charts(page)).map((item:any)=>Math.round(item.cursor.x))).size).toBe(4);for(const weeks of periods)await expect(legend(page,weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,770 USDC');await page.screenshot({path:testInfo.outputPath('comparison-global-crosshair.png')});
 await moveToLine(page,4,'ETH',time+day);await hitCursors(page,time+day,'ETH');for(const item of await charts(page))expect(item.cursor.price).toBeLessThan(0);await expect.poll(async()=>(await charts(page)).map((item:any)=>[item.chartId,item.pointerId])).toEqual(periods.map(weeks=>[`weeks-${weeks}`,weeks===4?'ETH':null]));
 const baseline=latest-14*day;await moveToLine(page,2,'BTC',baseline);const id=(await charts(page)).find((item:any)=>item.chartId==='weeks-2').pointerId;expect(['BTC','ETH']).toContain(id);await hitCursors(page,baseline,id);expect((await charts(page)).find((item:any)=>item.chartId==='weeks-2').cursor.price).toBe(0);
 const blank=(await charts(page,time)).find((item:any)=>item.chartId==='weeks-2'),bounds=(await plot(page,2).boundingBox())!;await page.mouse.move(bounds.x+blank.leftWidth+blank.x,bounds.y+10);await cursorDate(page,time);await highlighted(page,null);const fraction=(await charts(page)).find((item:any)=>item.chartId==='weeks-2').cursor.normalizedY;expect(Math.abs(fraction*blank.paneSize.height-10)).toBeLessThanOrEqual(1);for(const item of await charts(page)){expect(item.cursor.visible).toBe(true);expect(item.cursor.normalizedY).toBe(fraction);expect(item.cursor.y/item.paneSize.height).toBeCloseTo(fraction,6);}
 await page.mouse.move(0,0);await cursorsClear(page);for(const weeks of periods)await expect(region(page,weeks).locator('.comparison-readout')).toContainText('Latest completed daily close');expect((await charts(page)).map((item:any)=>[item.chartId,item.logicalRange])).toEqual(ranges);expect(await calls(page)).toEqual(before);expect(await groupCalls(page)).toBe(groups);for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);await expect(panel(page).getByRole('tooltip')).toHaveCount(0);
});

test('global crosshair hides instead of snapping outside pane ranges, at missing observations or with hidden sources',async({page})=>{
 await saved(page,4,['BTC','ETH']);await page.setViewportSize({width:1920,height:1440});await openTestApp(page);await page.evaluate(()=>(window as any).__testComparisonSeries({BTC:{gaps:[77]},ETH:{gaps:[77]}}));await enter(page);await loaded(page,[2,2,2,2]);const latest=(await overview(page)).panels[0].lastClosedTime,groups=await groupCalls(page),before=await calls(page);
 await moveToLine(page,12,'BTC',latest-42*day);await hitCursors(page,latest-42*day,'BTC',[8,12]);for(const weeks of [2,4]){await expect(legend(page,weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close —');expect((await charts(page)).find((item:any)=>item.chartId===`weeks-${weeks}`).cursor.reason).toBe('outside-loaded-range');}
 const bounds=(await plot(page,2).boundingBox())!;await page.mouse.move(bounds.x+bounds.width/2,bounds.y+100);for(let step=0;step<8;step++){await page.mouse.wheel(0,-200);await frames(page);}const offscreen=latest-13*day;await expect.poll(async()=>(await charts(page,offscreen)).find((item:any)=>item.chartId==='weeks-2').x).toBeLessThan(0);await moveToLine(page,12,'BTC',offscreen);await hitCursors(page,offscreen,'BTC',[4,8,12]);expect((await charts(page)).find((item:any)=>item.chartId==='weeks-2').cursor.reason).toBe('outside-visible-range');await expect(legend(page,2,'BTC').locator('.comparison-legend-price')).toHaveText('Close 1,710 USDC');await region(page,2).getByRole('button',{name:'Show entire period',exact:true}).click();await expect.poll(async()=>(await charts(page,offscreen)).find((item:any)=>item.chartId==='weeks-2').x).toBeGreaterThanOrEqual(0);
 const missing=latest-7*day,rendered=(await charts(page,missing)).find((item:any)=>item.chartId==='weeks-2'),gapBounds=(await plot(page,2).boundingBox())!;await page.mouse.move(gapBounds.x+rendered.leftWidth+rendered.x,gapBounds.y+10);await cursorDate(page,missing);for(const item of await charts(page)){expect(item.cursor.visible).toBe(false);expect(item.cursor.reason).toBe('missing-observation');expect(item.cursor.time).toBeNull();}for(const weeks of periods)await expect(legend(page,weeks,'BTC').locator('.comparison-legend-price')).toHaveText('Close —');
 await legend(page,4,'BTC').focus();await legend(page,4,'BTC').press('Space');await cursorsClear(page);const available=latest-6*day,empty=(await charts(page,available)).find((item:any)=>item.chartId==='weeks-2'),emptyBounds=(await plot(page,2).boundingBox())!;await page.mouse.move(emptyBounds.x+empty.leftWidth+empty.x,emptyBounds.y+10);await cursorDate(page,available);for(const item of await charts(page)){expect(item.cursor.visible).toBe(true);expect(item.cursor.anchorId).toBe('ETH');}await highlighted(page,null);
 await legend(page,4,'ETH').focus();await legend(page,4,'ETH').press('Space');await cursorsClear(page);await page.mouse.move(emptyBounds.x+empty.leftWidth+empty.x,emptyBounds.y+12);await expect.poll(async()=>(await charts(page)).every((item:any)=>!item.cursor.visible)).toBe(true);expect(await groupCalls(page)).toBe(groups);expect(await calls(page)).toEqual(before);
});

test('third-rise stars use observed shared closes, older valid context and exact source identities without changing chart data',async({page},testInfo)=>{
 const source='bybit|spot|GRAMUSDT';await saved(page,4,['TON',source]);await page.setViewportSize({width:1920,height:1440});await openTestApp(page);
 await page.evaluate(source=>{const closes:Record<number,number|null>=Object.fromEntries(Array.from({length:85},(_,index)=>[index,100]));Object.assign(closes,{66:99,67:100,68:101,69:102,70:103,71:104,72:105,73:106,74:99,75:100,76:101,77:102,78:103,79:103,80:null,81:104,82:105,83:106,84:107});const second=Object.fromEntries(Object.entries(closes).map(([offset,close])=>[offset,close===null?null:Number(offset)>=66?close-50:200]));(window as any).__testComparisonSeries({TON:{closes},[source]:{closes:second,missingBaselineWeeks:[12]}});},source);
 await enter(page);await loaded(page,[2,2,2,1]);const result=await overview(page),anchor=result.panels[3].baselineTime,days=[69,77,84].map(offset=>anchor+offset*day),before=await calls(page),groups=await groupCalls(page),initial=await charts(page),canvases=await Promise.all(periods.map(weeks=>plot(page,weeks).locator('canvas').first().elementHandle()));
 const markers=async()=>Object.fromEntries((await charts(page)).map((item:any)=>[item.chartId,Object.fromEntries(item.series.map((series:any)=>[series.id,series.markers.map((marker:any)=>Number(marker.time))]))]));
 const expected=Object.fromEntries(periods.map(weeks=>[`weeks-${weeks}`,Object.fromEntries((weeks===12?['TON']:['TON',source]).map(id=>[id,days.filter(time=>time>=result.panels.find((item:any)=>item.weeks===weeks).baselineTime)]))]));await expect.poll(markers).toEqual(expected);
 for(const item of await charts(page))for(const series of item.series){for(const marker of series.markers){expect(marker.text).toBe('★');expect(marker.position).toBe('belowBar');expect(marker.size).toBe(0);expect(marker.id).toContain(series.id);}const points=result.panels.find((pane:any)=>`weeks-${pane.weeks}`===item.chartId).series.find((value:any)=>value.asset.id===series.id).points;const samples=points.filter((point:any)=>point.pct!==null).map((point:any)=>({time:point.time,value:point.pct}));expect(series.line.map((point:any)=>({time:point.time,value:point.value}))).toEqual(samples);expect(series.dots.map((point:any)=>({time:point.time,value:point.value}))).toEqual(samples);}expect((await markers())['weeks-2'].TON).not.toContain(anchor+73*day);
 const negative=result.panels[1].series.find((series:any)=>series.asset.id===source).points.find((point:any)=>point.time===days[1]).pct;expect(negative).toBeLessThan(0);await moveToLine(page,2,source,days[1]);await page.screenshot({path:testInfo.outputPath('comparison-third-rise-stars.png')});
 const toggle=region(page,4).getByLabel('Comparison legend',{exact:true}).locator(`[data-comparison-id="${source}"]`);await toggle.focus();await toggle.press('Space');await expect.poll(async()=>(await charts(page)).filter((item:any)=>item.chartId!=='weeks-12').every((item:any)=>item.series.find((series:any)=>series.id===source).markers.length===0)).toBe(true);await toggle.press('Space');await expect.poll(markers).toEqual(expected);for(const item of await charts(page)){const old=initial.find((value:any)=>value.chartId===item.chartId);expect(item.logicalRange).toEqual(old.logicalRange);}for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);expect(await calls(page)).toEqual(before);expect(await groupCalls(page)).toBe(groups);
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});expect(await charts(page)).toEqual([]);for(const canvas of canvases)expect(await canvas!.evaluate(element=>element.isConnected)).toBe(false);
});
