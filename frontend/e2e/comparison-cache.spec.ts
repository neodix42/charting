import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';

const panel=(page:Page)=>page.locator('#comparison-panel');
const comparison=(page:Page)=>page.getByRole('tab',{name:'Comparison',exact:true});
const calls=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonCalls());
const groups=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonOverviewCalls());
const resources=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonChartResources());
async function enter(page:Page){await comparison(page).click();await expect(panel(page)).toBeVisible();}
async function loaded(page:Page,count=4){await expect(page.getByTestId('comparison-chart')).toHaveCount(count);await expect(panel(page).getByText('Loading daily closes…',{exact:true})).toHaveCount(0);await expect.poll(()=>resources(page)).toEqual({charts:count,observers:count*2,listeners:count});}
async function leave(page:Page){await page.getByRole('tab',{name:'Screener',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});}

test('complete overview data and catalog survive repeated tab returns past the old minute cache expiry',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,11,1,12)});await openTestApp(page);await enter(page);await loaded(page);
 const before=await calls(page),initialGroups=await groups(page),through=await panel(page).locator('.comparison-end-date').textContent();
 for(let attempt=0;attempt<3;attempt++){
  await leave(page);await page.clock.fastForward(125000);await enter(page);await loaded(page);
  expect(await groups(page)).toBe(initialGroups);expect(await calls(page)).toMatchObject({catalog:before.catalog,data:before.data});expect(await panel(page).locator('.comparison-end-date').textContent()).toBe(through);
 }
 await page.getByRole('button',{name:'Open settings',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});await page.clock.fastForward(125000);await page.getByRole('button',{name:'Close settings',exact:true}).click();await loaded(page);
 expect(await groups(page)).toBe(initialGroups);expect(await calls(page)).toMatchObject({catalog:before.catalog,data:before.data});
});

test('single-chart daily closes return from memory and explicit refresh or Today requests fresh data',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,11,1,12)});await openTestApp(page);await enter(page);await loaded(page);
 await page.getByRole('button',{name:'Single chart',exact:true}).click();await loaded(page,1);const before=await calls(page);
 await leave(page);await page.clock.fastForward(180000);await enter(page);await loaded(page,1);expect((await calls(page)).data).toBe(before.data);expect((await calls(page)).catalog).toBe(before.catalog);
 await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();await loaded(page,1);expect((await calls(page)).data).toBe(before.data+1);
 await panel(page).getByRole('button',{name:'Today',exact:true}).click();await loaded(page,1);expect((await calls(page)).data).toBe(before.data+2);
 await leave(page);await enter(page);await loaded(page,1);expect((await calls(page)).data).toBe(before.data+2);
});

test('returning after hidden UTC midnight retrieves the newly completed day once',async({page})=>{
 await page.clock.install({time:Date.UTC(2026,11,1,23,59,50)});await openTestApp(page);await enter(page);await loaded(page);
 const before=await page.evaluate(()=>(window as any).__testComparisonLastOverview()),initialGroups=await groups(page),beforeCalls=await calls(page);
 await leave(page);await page.clock.fastForward(20000);expect(await groups(page)).toBe(initialGroups);await enter(page);await loaded(page);
 expect(await groups(page)).toBe(initialGroups+1);expect((await calls(page)).catalog).toBe(beforeCalls.catalog+1);
 const after=await page.evaluate(()=>(window as any).__testComparisonLastOverview());for(let index=0;index<4;index++)expect(after.panels[index].lastClosedTime).toBe(before.panels[index].lastClosedTime+86400);
 await leave(page);await enter(page);await loaded(page);expect(await groups(page)).toBe(initialGroups+1);
});

test('incomplete source results remain retryable instead of entering the daily memo',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>(window as any).__testComparisonSeries({ETH:{error:'Explicit daily history gap'}}));await enter(page);await loaded(page);
 await expect(panel(page)).toContainText('Explicit daily history gap');const before=await groups(page);await leave(page);await page.evaluate(()=>(window as any).__testComparisonSeries({}));await enter(page);await loaded(page);
 expect(await groups(page)).toBe(before+1);await expect(panel(page)).not.toContainText('Explicit daily history gap');
 await leave(page);await enter(page);await loaded(page);expect(await groups(page)).toBe(before+1);
});
