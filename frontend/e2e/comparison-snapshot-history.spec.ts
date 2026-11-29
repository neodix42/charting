import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';
import {comparisonDate} from '../src/workspace/comparison';

const day=86400;
const panel=(page:Page)=>page.locator('#comparison-panel');
const dialog=(page:Page)=>page.getByRole('dialog',{name:'Snapshot period',exact:true});
const report=(page:Page)=>dialog(page).getByRole('region',{name:'Snapshot history coverage',exact:true});
const days=(page:Page)=>dialog(page).getByRole('spinbutton',{name:'Number of days',exact:true});
const check=(page:Page)=>dialog(page).getByRole('button',{name:'Check history',exact:true});
const requests=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonSnapshotHistoryRequests());
const exports=(page:Page)=>page.evaluate(()=>(window as any).__testComparisonSnapshotPeriods());
async function enter(page:Page){
 await page.getByRole('tab',{name:'Comparison',exact:true}).click();
 await expect(panel(page).getByRole('button',{name:'Snapshot period',exact:true})).toBeEnabled();
}
async function openDialog(page:Page){await panel(page).getByRole('button',{name:'Snapshot period',exact:true}).click();await expect(dialog(page)).toBeVisible();}

test('500-day history check explains the independent export cap and lists every missing source with download guidance',async({page},testInfo)=>{
 const selected=['BTC','TON','bybit|spot|GRAMUSDT','coinbase|spot|TON-USD','ZEN'];
 await page.addInitScript(assets=>sessionStorage.setItem('cryptodesk-explicit-test-comparison-view',JSON.stringify({weeks:4,assets})),selected);
 await openTestApp(page);await enter(page);
 await page.getByRole('region',{name:'2-week comparison',exact:true}).getByLabel('Comparison legend',{exact:true}).getByRole('button',{name:'BTC',exact:true}).click();
 await page.getByRole('group',{name:'Comparison date navigation',exact:true}).getByRole('button',{name:'Prev',exact:true}).click();
 await expect(panel(page).getByRole('button',{name:'Snapshot period',exact:true})).toBeEnabled();
 const shown=await page.evaluate(()=>(window as any).__testComparisonLastOverview()),last=shown.panels[0].lastClosedTime;
 await page.evaluate(last=>{
  const fixture=window as any,assets=fixture.__testComparisonLastOverview().panels[0].series.map((series:any)=>series.asset),from=last-583*86400;
  fixture.__testComparisonSnapshotHistoryResult({eligibleDays:300,assets:assets.map((asset:any)=>{
   const missingDays=asset.id==='TON'?200:asset.id==='bybit|spot|GRAMUSDT'?100:0;
   return asset.id==='ZEN'?{asset,availableDays:0,missingDays:0,excludedDays:0,error:'Explicit history service unavailable'}:{asset,availableDays:584-missingDays,missingDays,excludedDays:missingDays,firstAvailableTime:from+missingDays*86400,lastAvailableTime:last};
  })});
 },last);
 await openDialog(page);await days(page).fill('500');
 await expect(dialog(page)).toContainText(/366.*(?:limit|batch)|(?:limit|batch).*366/i);
 await expect(dialog(page)).toContainText(/(?:independent|not based|does not depend)/i);
 await expect(dialog(page).getByRole('button',{name:'Export',exact:true})).toBeDisabled();await expect(check(page)).toBeEnabled();await check(page).click();
 await expect(report(page)).toBeVisible();await expect(report(page)).toContainText('500');await expect(report(page)).toContainText(comparisonDate(last-583*day));
 await expect(report(page)).toContainText('200');await expect(report(page)).toContainText('100');
 await expect(report(page)).toContainText('Hyperliquid');await expect(report(page)).toContainText('Bybit');await expect(report(page)).toContainText('ZEN');
 const missing=report(page).getByRole('list',{name:'Assets with missing historical data',exact:true});await expect(missing.getByRole('listitem')).toHaveCount(2);
 await expect(missing.getByRole('listitem').filter({hasText:'Hyperliquid'})).toContainText('200');await expect(missing.getByRole('listitem').filter({hasText:'Bybit'})).toContainText('100');
 await expect(report(page).getByRole('list',{name:'Assets that could not be checked',exact:true}).getByRole('listitem')).toHaveCount(1);
 await expect(report(page)).toContainText('Explicit history service unavailable');await expect(report(page)).toContainText(/unknown|could not|unverified/i);
 await expect(report(page)).toContainText(/Screener.*Downloader/);await expect(report(page)).toContainText(/D1|daily/);
 await expect(report(page)).toContainText(/first.*(?:returned|observed)|(?:returned|observed).*first/i);
 expect(await requests(page)).toEqual([{requestId:expect.stringMatching(/^comparison-snapshot-history-/),view:{weeks:4,assets:selected},periods:[2,4,8,12],endTime:last,days:500}]);
 expect(await exports(page)).toEqual([]);
 await page.screenshot({path:testInfo.outputPath('snapshot-history-desktop.png')});
 await page.setViewportSize({width:420,height:820});await expect(dialog(page)).toBeInViewport();
 const bounds=await dialog(page).boundingBox();expect(bounds!.width).toBeLessThanOrEqual(420);expect(bounds!.height).toBeLessThanOrEqual(820);
 await page.screenshot({path:testInfo.outputPath('snapshot-history-narrow.png')});
 await days(page).fill('28');await expect(report(page)).toHaveCount(0);await expect(dialog(page).getByRole('button',{name:'Export',exact:true})).toBeEnabled();
});

test('history checks report full coverage, accept custom chart lookback and never export files',async({page})=>{
 await page.addInitScript(()=>sessionStorage.setItem('cryptodesk-explicit-test-comparison-view',JSON.stringify({weeks:26,assets:['BTC','ETH']})));
 await openTestApp(page);await enter(page);await page.getByRole('group',{name:'Comparison layout',exact:true}).getByRole('button',{name:'Single chart',exact:true}).click();
 await expect(panel(page).getByRole('button',{name:'Snapshot period',exact:true})).toBeEnabled();await openDialog(page);await days(page).fill('500');await check(page).click();
 await expect(report(page)).toContainText(/(?:complete|full|all selected)/i);await expect(report(page)).toContainText('500');
 expect((await requests(page))[0]).toMatchObject({view:{weeks:26,assets:['BTC','ETH']},periods:[26],days:500});expect(await exports(page)).toEqual([]);
 await days(page).fill('3651');await expect(check(page)).toBeDisabled();await expect(report(page)).toHaveCount(0);
 for(const value of ['','0','1.5']){await days(page).fill(value);await expect(check(page)).toBeDisabled();}
 await days(page).fill('3650');await expect(check(page)).toBeEnabled();
});

test('history errors can be retried and Cancel discards late coverage without exporting',async({page})=>{
 await openTestApp(page);await enter(page);await openDialog(page);
 await page.evaluate(()=>(window as any).__testComparisonErrors({snapshotHistory:'History request refused'}));
 await check(page).click();await expect(dialog(page).getByRole('alert')).toHaveText('History request refused');await expect(check(page)).toBeEnabled();
 await page.evaluate(()=>{(window as any).__testComparisonErrors({});(window as any).__testComparisonHoldNextSnapshotHistory();});
 await check(page).click();await expect(dialog(page).getByRole('status')).toHaveText('Checking history…');await expect(days(page)).toBeDisabled();await expect(check(page)).toBeDisabled();
 const id=(await requests(page)).at(-1).requestId;await dialog(page).getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(dialog(page)).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(id);
 await page.evaluate(id=>(window as any).__testComparisonReleaseSnapshotHistory(id),id);await openDialog(page);await expect(report(page)).toHaveCount(0);expect(await exports(page)).toEqual([]);
 await page.evaluate(()=>(window as any).__testComparisonHoldNextSnapshotHistory());await check(page).click();const next=(await requests(page)).at(-1).requestId;
 await dialog(page).press('Escape');await expect(dialog(page)).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonCancelled())).toContain(next);
 await page.evaluate(id=>(window as any).__testComparisonReleaseSnapshotHistory(id),next);await expect(dialog(page)).toHaveCount(0);
});
