import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';

const settings=(page:Page)=>page.getByRole('dialog',{name:'Workspace settings',exact:true});
const ip=(page:Page)=>settings(page).getByRole('region',{name:'Current public IP',exact:true});
const address=(page:Page)=>ip(page).getByLabel('Current public IP address',{exact:true});
async function open(page:Page){await page.getByRole('button',{name:'Open settings',exact:true}).click();await settings(page).getByRole('tab',{name:'Dukascopy',exact:true}).click();}
async function frames(page:Page){await page.evaluate(()=>new Promise<void>(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))));}

test('public IP lookup runs only on the Dukascopy page and refresh never logs in or saves credentials',async({page},testInfo)=>{
 await openTestApp(page);await page.getByRole('button',{name:'Open settings',exact:true}).click();
 expect(await page.evaluate(()=>(window as any).__testPublicIPReads())).toBe(0);
 await settings(page).getByRole('tab',{name:'Dukascopy',exact:true}).click();await expect(address(page)).toHaveText('203.0.113.42');
 expect(await page.evaluate(()=>(window as any).__testPublicIPReads())).toBe(1);
 await expect(ip(page)).toContainText('Checked');
 expect(await address(page).evaluate(element=>getComputedStyle(element).userSelect)).toBe('text');
 await ip(page).getByRole('button',{name:'Refresh IP',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testPublicIPReads())).toBe(2);await expect(address(page)).toHaveText('203.0.113.42');
 expect(await page.evaluate(()=>(window as any).__testDucascopyTests())).toBe(0);expect(await page.evaluate(()=>(window as any).__testDucascopyCredentialWrites())).toBe(0);
 expect(JSON.stringify(await page.evaluate(()=>(window as any).__testWorkspace()))).not.toContain('203.0.113.42');
 expect(await page.evaluate(()=>sessionStorage.getItem('cryptodesk-explicit-test-ducascopy'))).toBeNull();
 await settings(page).screenshot({path:testInfo.outputPath('dukascopy-public-ip.png')});
});

test('public IP failures remain separate from credentials and retry can display IPv6',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>{
  let attempt=0;window.go!.main!.App!.GetPublicIP=async()=>{if(attempt++===0)throw Error('private upstream response that must not appear');return{address:'2001:db8:1234:5678:90ab:cdef:1234:5678',checkedAt:Date.UTC(2026,11,1,12,34,56)};};
 });
 await open(page);await expect(address(page)).toHaveText('Unavailable');await expect(ip(page)).toContainText('Could not determine the public IP');
 await expect(settings(page)).not.toContainText('private upstream response');await expect(settings(page).getByLabel('JForex Username',{exact:true})).toBeEnabled();
 await ip(page).getByRole('button',{name:'Retry IP lookup',exact:true}).click();await expect(address(page)).toHaveText('2001:db8:1234:5678:90ab:cdef:1234:5678');
 await expect(ip(page)).toContainText('2026-12-01 12:34:56 UTC');await expect(ip(page)).not.toContainText('Could not determine');
 expect(await page.evaluate(()=>(window as any).__testDucascopyTests())).toBe(0);expect(await page.evaluate(()=>(window as any).__testDucascopyCredentialWrites())).toBe(0);
});

test('leaving and returning starts a fresh lookup and ignores the earlier page response',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>{
  let calls=0;(window as any).__publicIPCalls=()=>calls;
  window.go!.main!.App!.GetPublicIP=()=>{calls++;if(calls===1)return new Promise(resolve=>(window as any).__releaseOldPublicIP=()=>resolve({address:'203.0.113.1',checkedAt:Date.now()}));return Promise.resolve({address:'203.0.113.99',checkedAt:Date.now()});};
 });
 await open(page);await expect(address(page)).toHaveText('Checking…');await expect.poll(()=>page.evaluate(()=>(window as any).__publicIPCalls())).toBe(1);
 await settings(page).getByRole('tab',{name:'Appearance',exact:true}).click();await frames(page);expect(await page.evaluate(()=>(window as any).__publicIPCalls())).toBe(1);
 await settings(page).getByRole('tab',{name:'Dukascopy',exact:true}).click();await expect(address(page)).toHaveText('203.0.113.99');
 await page.evaluate(()=>(window as any).__releaseOldPublicIP());await frames(page);await expect(address(page)).toHaveText('203.0.113.99');
 expect(await page.evaluate(()=>(window as any).__publicIPCalls())).toBe(2);
});

test('settings can close during an IP lookup and its late result cannot replace a reopened lookup',async({page})=>{
 await openTestApp(page);await page.evaluate(()=>{
  let calls=0;window.go!.main!.App!.GetPublicIP=()=>{calls++;if(calls===1)return new Promise(resolve=>(window as any).__releaseClosedPublicIP=()=>resolve({address:'203.0.113.12',checkedAt:Date.now()}));return Promise.resolve({address:'203.0.113.88',checkedAt:Date.now()});};
 });
 await open(page);await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseClosedPublicIP)).toBe('function');
 await settings(page).getByRole('button',{name:'Close settings',exact:true}).click();await expect(settings(page)).toHaveCount(0);
 await open(page);await expect(address(page)).toHaveText('203.0.113.88');await page.evaluate(()=>(window as any).__releaseClosedPublicIP());await frames(page);await expect(address(page)).toHaveText('203.0.113.88');
 expect(await page.evaluate(()=>(window as any).__testDucascopyTests())).toBe(0);
});
