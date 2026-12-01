import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';
import {firstWorkspace} from '../src/workspace/model';
import type {ComparisonAsset} from '../src/workspace/comparison';

const panel=(page:Page)=>page.locator('#comparison-panel');
const plots=(page:Page)=>page.getByTestId('comparison-chart');
async function frames(page:Page){await page.evaluate(()=>new Promise<void>(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))));}
async function open(page:Page,mode:'overview'|'single'='overview'){
 await openTestApp(page);await page.getByRole('tab',{name:'Comparison',exact:true}).click();
 if(mode==='single')await page.getByRole('button',{name:'Single chart',exact:true}).click();
 await expect(plots(page)).toHaveCount(mode==='overview'?4:1);await frames(page);
}
async function replaceReadouts(page:Page,mode:'overview'|'single'='overview'){
 await page.evaluate(mode=>{const fixture=window as any;if(mode==='overview')fixture.__testComparisonHoldNextOverview();else fixture.__testComparisonHoldNextData();},mode);
 await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();
 const time=await page.evaluate(mode=>{
  const fixture=window as any,source=mode==='overview'?fixture.__testComparisonLastOverview().panels:[fixture.__testComparisonLastResult()];
  const at=source[0].baselineTime+2*86400;
  const panels=source.map((result:any)=>({...result,series:result.series.map((series:any,index:number)=>({...series,asset:{...series.asset,displaySymbol:index===0?'VERY_LONG_INSTRUMENT_NAME_WITH_EXACT_SOURCE':series.asset.displaySymbol},points:series.points.map((point:any)=>point.time===at?{...point,close:index%2?0.0000000000000000123456789:123456789012345678.12,pct:index%2?-1234567890123.12345:1234567890123.12345}:point.time===at+86400&&index===0?{...point,close:null,pct:null}:point)}))}));
  if(mode==='overview')fixture.__testComparisonReleaseOverview(fixture.__testComparisonPendingOverview()[0],{panels});else fixture.__testComparisonReleaseData(fixture.__testComparisonPending()[0],panels[0]);
  return at;
 },mode);
 await expect(plots(page)).toHaveCount(mode==='overview'?4:1);await frames(page);return time;
}
async function geometry(page:Page){return page.evaluate(()=>{
 const rect=(element:Element)=>{const r=element.getBoundingClientRect();return{x:r.x,y:r.y,width:r.width,height:r.height};};
 return[...document.querySelectorAll('#comparison-panel .comparison-chart')].map(element=>({plot:rect(element.querySelector('.comparison-plot')!),legend:rect(element.querySelector('.comparison-legend')!),readout:rect(element.querySelector('.comparison-readout')!),items:[...element.querySelectorAll('.comparison-legend>button')].map(button=>({button:rect(button),name:rect(button.querySelector('strong')!),pct:rect(button.querySelector('.comparison-legend-percent')??button.querySelector('span')!),price:rect(button.querySelector('.comparison-legend-price')!)}))}));
 });}
function unchanged(before:any,after:any){
 expect(after.length).toBe(before.length);
 const compare=(left:any,right:any)=>{for(const key of ['x','y','width','height'])expect(Math.abs(left[key]-right[key]),`stable ${key}: ${JSON.stringify({left,right})}`).toBeLessThan(.6);};
 before.forEach((value:any,index:number)=>{const next=after[index];compare(value.plot,next.plot);compare(value.legend,next.legend);compare(value.readout,next.readout);value.items.forEach((item:any,i:number)=>{for(const key of ['button','name','pct','price'])compare(item[key],next.items[i][key]);});});
}
async function moveToDate(page:Page,time:number,mode:'overview'|'single'='overview'){
 const read=await page.evaluate(({time,mode})=>{const fixture=window as any;return mode==='overview'?fixture.__testComparisonCharts(time).find((chart:any)=>chart.chartId==='weeks-2'):fixture.__testComparisonChart(time);},{time,mode});
 const bounds=(await plots(page).first().boundingBox())!;
 await page.mouse.move(bounds.x+read.leftWidth+read.x,bounds.y+read.paneSize.height*.55);await frames(page);
}
async function hover(page:Page,time:number,mode:'overview'|'single'='overview'){
 await moveToDate(page,time,mode);
 await expect(panel(page).locator('.comparison-legend-price').first()).toContainText('123,456,789,012,345,');
}

test('hover readouts cannot move plots, names or fixed legend fields across the four Comparison panes',async({page},testInfo)=>{
 await open(page);const time=await replaceReadouts(page);await plots(page).first().scrollIntoViewIfNeeded();await frames(page);
 const canvas=await plots(page).first().locator('canvas').first().elementHandle(),before=await geometry(page);
 await hover(page,time);unchanged(before,await geometry(page));
 await expect(panel(page).getByLabel('Comparison legend',{exact:true}).first().getByRole('button').first().locator('strong')).toHaveAttribute('title',/VERY_LONG_INSTRUMENT_NAME/);
 await page.mouse.move(0,0);await frames(page);unchanged(before,await geometry(page));
 expect(await canvas!.evaluate(element=>element.isConnected)).toBe(true);
 await panel(page).locator('.comparison-chart').first().screenshot({path:testInfo.outputPath('comparison-legend-fixed-wide.png')});
});

test('single-chart legend preserves fixed name, percent and native-price widths at hover and missing dates',async({page})=>{
 await open(page,'single');const time=await replaceReadouts(page,'single');await plots(page).first().scrollIntoViewIfNeeded();await frames(page);
 const before=await geometry(page);await hover(page,time,'single');unchanged(before,await geometry(page));
 await moveToDate(page,time+86400,'single');await expect(panel(page).locator('.comparison-legend-price').first()).toHaveText('Close —');unchanged(before,await geometry(page));
 await page.mouse.move(0,0);await frames(page);unchanged(before,await geometry(page));
});


for(const {width,fontSize} of [{width:420,fontSize:10},{width:900,fontSize:15},{width:1100,fontSize:24}])for(const mode of ['overview','single'] as const){
 test(`${mode} legend remains stable and scrolls 20 exact-source assets at ${width}px with ${fontSize}px fonts`,async({page},testInfo)=>{
  const workspace=firstWorkspace();workspace.fontSize=fontSize;
  const assets:ComparisonAsset[]=Array.from({length:20},(_,index)=>{
   const symbol=index<2?'BTC':`ASSET${index}`,exchange=index%2?'bybit':'binance',nativeId=`${symbol}-${index}USDT`;
   return{id:`${exchange}|spot|${nativeId}`,symbol,displaySymbol:`${symbol}_VERY_LONG_SELECTED_INSTRUMENT_NAME`,name:`Offline test asset ${index}`,exchange,market:'spot',nativeId,quoteAsset:'USDT'};
  });
  await page.addInitScript(({workspace,ids})=>{sessionStorage.setItem('cryptodesk-explicit-test-workspace',JSON.stringify(workspace));sessionStorage.setItem('cryptodesk-explicit-test-comparison-view',JSON.stringify({weeks:4,assets:ids}));},{workspace,ids:assets.map(asset=>asset.id!)});
  // Enter on the supported desktop shell, then exercise narrow chart reflow too.
  await openTestApp(page);await page.evaluate(assets=>(window as any).__testComparisonCatalog({assets,markets:assets,warnings:[]}),assets);
  await page.getByRole('tab',{name:'Comparison',exact:true}).click();if(mode==='single')await panel(page).getByRole('button',{name:'Single chart',exact:true}).click();
  await expect(plots(page)).toHaveCount(mode==='overview'?4:1);const time=await replaceReadouts(page,mode);
  await page.setViewportSize({width,height:1000});await plots(page).first().scrollIntoViewIfNeeded();await page.evaluate(()=>window.scrollTo(0,window.scrollY));await frames(page);
  const firstLegend=panel(page).getByLabel('Comparison legend',{exact:true}).first();await expect(firstLegend.getByRole('button')).toHaveCount(20);
  const before=await geometry(page),calls=await page.evaluate(()=>(window as any).__testComparisonCalls()),groups=await page.evaluate(()=>(window as any).__testComparisonOverviewCalls());
  await hover(page,time,mode);unchanged(before,await geometry(page));
  // All fields retain their entire value for keyboard/screen-reader users and tooltips.
  await expect(firstLegend.getByRole('button').first()).toHaveAttribute('data-comparison-id',assets[0].id!);
  await expect(firstLegend.getByRole('button').nth(1)).toHaveAttribute('data-comparison-id',assets[1].id!);
  await expect(firstLegend.locator('.comparison-legend-price').first()).toHaveAttribute('title',/123,456,789,012,345,.*USDT/);
  await expect(firstLegend.getByRole('button').first()).toHaveAccessibleDescription(/123,456,789,012,345,.*USDT/);
  await expect(firstLegend.locator('.comparison-legend-price').nth(1)).toHaveText('Close 0.0000000000000000123456789 USDT');
  const fields=await firstLegend.evaluate(legend=>({height:legend.clientHeight,scrollHeight:legend.scrollHeight,clipped:[...legend.querySelectorAll('.comparison-legend-name,.comparison-legend-percent,.comparison-legend-price')].every(element=>getComputedStyle(element).whiteSpace==='nowrap'&&getComputedStyle(element).overflow==='hidden'),contained:[...legend.querySelectorAll('button')].every(button=>{const outer=button.getBoundingClientRect();return[...button.querySelectorAll('strong,span,small')].every(field=>{const inner=field.getBoundingClientRect();return inner.top>=outer.top&&inner.bottom<=outer.bottom;});})}));
  expect(fields.scrollHeight).toBeGreaterThan(fields.height);expect(fields.clipped).toBe(true);expect(fields.contained).toBe(true);
  await page.mouse.move(0,0);await frames(page);unchanged(before,await geometry(page));
  // Element screenshots may scroll the narrow desktop viewport; collect them after all geometry assertions.
  await panel(page).locator('.comparison-chart').first().screenshot({path:testInfo.outputPath(`legend-${mode}-${width}-font-${fontSize}.png`)});
  // The last selected market remains reachable inside the reserved legend viewport.
  await firstLegend.getByRole('button').last().focus();await expect(firstLegend.getByRole('button').last()).toBeFocused();
  expect(await firstLegend.evaluate(element=>element.scrollTop)).toBeGreaterThan(0);
  await firstLegend.getByRole('button').last().press('Enter');await expect(firstLegend.getByRole('button').last()).toHaveAttribute('aria-pressed','false');
  expect(await page.evaluate(()=>(window as any).__testComparisonCalls())).toEqual(calls);expect(await page.evaluate(()=>(window as any).__testComparisonOverviewCalls())).toBe(groups);
  await page.getByRole('tab',{name:'Screener',exact:true}).click();await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonChartResources())).toEqual({charts:0,observers:0,listeners:0});
 });
}
