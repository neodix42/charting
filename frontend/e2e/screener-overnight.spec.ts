import {test,expect,type Page} from '@playwright/test';
import {openTestApp,reloadTestApp} from './helpers/testApp';
import type {ScreenerOvernightInfo} from '../src/types';

test.use({timezoneId:'Asia/Dubai'});
const panel=(page:Page)=>page.getByRole('region',{name:'Overnight downloads',exact:true});
const toggle=(page:Page)=>panel(page).getByRole('checkbox',{name:'Automatically update D1 and W1 overnight',exact:true});
const status=(page:Page)=>panel(page).getByRole('status',{name:'Overnight download status',exact:true});
async function downloader(page:Page){await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Downloader',exact:true}).click();await expect(toggle(page)).toBeVisible();}
async function setOvernight(page:Page,patch:Partial<ScreenerOvernightInfo>){await page.evaluate(patch=>{const fixture=window as any;fixture.__testSetScreener({overnight:{...fixture.__testScreener().overnight,...patch}});},patch);}

test('overnight status explains local scope and shows backend times, cutoff and provider failures',async({page},testInfo)=>{
 await openTestApp(page);await setOvernight(page,{status:'completed',message:'Dukascopy finished; Hyperliquid has one failed daily request. Retry is scheduled.',nextRun:Date.parse('2026-12-02T00:00:00Z'),lastStarted:Date.parse('2026-12-01T20:00:00Z'),lastCompleted:Date.parse('2026-12-01T20:10:00Z'),cutoff:'2026-12-01',total:8,completed:7,failed:1});await downloader(page);
 await expect(toggle(page)).toBeChecked();await expect(panel(page)).toContainText('00:00 and 04:00 local time');await expect(panel(page)).toContainText('final 04:00 catch-up');await expect(panel(page)).toContainText('While CryptoDesk is running');await expect(panel(page)).toContainText('existing Hyperliquid and Dukascopy');await expect(panel(page)).toContainText('independently of the selected symbols or visible tab');await expect(panel(page)).toContainText('new assets are not downloaded automatically');await expect(panel(page)).toContainText('Asia/Dubai');
 await expect(status(page)).toContainText('7 completed · 1 failed · 8 jobs');await expect(status(page)).toContainText('one failed daily request');await expect(panel(page)).toContainText('2026-12-01 00:00 UTC');
 await expect(panel(page).locator('time[datetime="2026-12-02T00:00:00.000Z"]')).toContainText('04:00');await expect(panel(page).locator('time[datetime="2026-12-01T20:00:00.000Z"]')).toContainText('00:00');await expect(panel(page)).toContainText('current weekly bar may still be developing');
 expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toBeNull();
 await panel(page).screenshot({path:testInfo.outputPath('overnight-download-status.png')});
});

test('toggle persists outside workspace and never cancels an unrelated manual download',async({page})=>{
 await openTestApp(page);await downloader(page);await page.getByRole('checkbox',{name:'Select all Cryptocurrencies',exact:true}).check();await page.getByRole('button',{name:'Download 2 symbols',exact:true}).click();const original=await page.evaluate(()=>(window as any).__testScreener().jobs);
 await toggle(page).uncheck();await expect(toggle(page)).not.toBeChecked();await expect(status(page)).toContainText('Disabled');expect(await page.evaluate(()=>(window as any).__testScreener().jobs)).toEqual(original);expect(await page.evaluate(()=>(window as any).__testOvernightWrites())).toBe(1);expect(JSON.stringify(await page.evaluate(()=>(window as any).__testWorkspace()))).not.toContain('overnight');
 await reloadTestApp(page);await downloader(page);await expect(toggle(page)).not.toBeChecked();await toggle(page).check();await expect(toggle(page)).toBeChecked();await expect(status(page)).toContainText('Waiting');
});

test('failed toggle save retains the applied value and can be retried without changing selections',async({page})=>{
 await openTestApp(page);await downloader(page);await page.evaluate(()=>{const api=window.go!.main!.App!,configure=api.ConfigureScreenerOvernightDownloads;api.ConfigureScreenerOvernightDownloads=async enabled=>{api.ConfigureScreenerOvernightDownloads=configure;throw Error(`Could not save overnight enabled=${enabled}: disk full`);};});
 await toggle(page).click();await expect(page.locator('#screener-downloader').getByRole('alert')).toContainText('disk full');await expect(toggle(page)).toBeChecked();expect(await page.evaluate(()=>(window as any).__testOvernightWrites())).toBe(0);
 await toggle(page).uncheck();await expect(toggle(page)).not.toBeChecked();await expect(page.locator('#screener-downloader').getByRole('alert')).toHaveCount(0);expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toBeNull();
});

test('pending toggle is written once and graceful close awaits it even after leaving Screener',async({page})=>{
 await openTestApp(page);await downloader(page);await page.evaluate(()=>{const api=window.go!.main!.App!,configure=api.ConfigureScreenerOvernightDownloads;(window as any).__overnightConfigureCalls=0;api.ConfigureScreenerOvernightDownloads=enabled=>{(window as any).__overnightConfigureCalls++;return new Promise(resolve=>(window as any).__releaseOvernightConfigure=async()=>resolve(await configure(enabled)));};});
 await toggle(page).click();await expect(toggle(page)).toBeDisabled();await expect(toggle(page)).toBeChecked();expect(await page.evaluate(()=>(window as any).__overnightConfigureCalls)).toBe(1);
 await page.locator('[role="tab"][data-tab-id]').first().click();await page.evaluate(()=>(window as any).__testEmit('prepare-close',{token:'overnight-setting'}));expect(await page.evaluate(()=>(window as any).__testCloseConfirmation())).toBeNull();
 await page.evaluate(()=>(window as any).__releaseOvernightConfigure());await expect.poll(()=>page.evaluate(()=>(window as any).__testCloseConfirmation())).toEqual({token:'overnight-setting',discard:false});expect(await page.evaluate(()=>(window as any).__testScreener().overnight.enabled)).toBe(false);
});

test('crossing midnight or returning from another tab never starts Downloader from the frontend',async({page})=>{
 await page.clock.install({time:new Date('2026-12-01T19:59:30Z')});await openTestApp(page);await downloader(page);await page.clock.fastForward('00:02:00');await expect(toggle(page)).toBeChecked();
 await page.locator('[role="tab"][data-tab-id]').first().click();await page.clock.fastForward('04:00:00');await downloader(page);expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toBeNull();expect(await page.evaluate(()=>(window as any).__testOvernightWrites())).toBe(0);
 await setOvernight(page,{status:'running',message:'Updating existing daily files',total:6,completed:2});await page.clock.runFor(800);await expect(status(page)).toContainText('2 completed · 0 failed · 6 jobs');
});

test('a failed manual queue stays intact until the user explicitly cancels it to unblock overnight work',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>{
  const fixture=window as any,info=fixture.__testScreener();
  fixture.__testSetScreener({active:false,jobs:[{id:'completed-manual',symbol:'btcusd',timeframe:'d1',from:'2026-11-01',to:'2026-11-30',status:'completed',progress:100,message:'Published manual download',outputPath:'/explicit-test/screener/btcusd-d1-2026-11-01-2026-11-30.csv'},{id:'failed-manual',symbol:'ethusd',timeframe:'d1',from:'2026-11-01',to:'2026-11-30',status:'failed',progress:40,message:'Provider temporarily unavailable; checkpoint retained'}],overnight:{...info.overnight,status:'blocked',message:'Resume or cancel the failed manual download queue before overnight work can start.'}});
 });
 await downloader(page);await expect(status(page)).toContainText('failed manual download queue');const original=await page.evaluate(()=>(window as any).__testScreener().jobs);
 await page.waitForTimeout(800);expect(await page.evaluate(()=>(window as any).__testScreener().jobs)).toEqual(original);expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toBeNull();
 const cancel=page.getByRole('button',{name:'Cancel downloads',exact:true});await expect(cancel).toBeEnabled();await expect(page.getByRole('button',{name:'Resume downloads',exact:true})).toBeEnabled();await cancel.click();
 const jobs=await page.evaluate(()=>(window as any).__testScreener().jobs);expect(jobs[0]).toEqual(original[0]);expect(jobs[1]).toMatchObject({id:'failed-manual',status:'cancelled'});await expect(cancel).toHaveCount(0);await expect(page.getByRole('button',{name:'Resume downloads',exact:true})).toHaveCount(0);expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toBeNull();
});
