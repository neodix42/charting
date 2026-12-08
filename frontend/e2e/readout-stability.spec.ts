import {test,expect,type Locator,type Page} from '@playwright/test';
import starter from '../../examples/starter-one-tab-one-chart.json' with {type:'json'};
import type {IndicatorConfig,Workspace} from '../src/types';
import type {AnalysisChart,AnalysisFile,AnalysisResult} from '../src/workspace/screenerAnalysis';
import {openTestApp} from './helpers/testApp';

const short=1.25,long=123456789.125;
const outputID=(index:number)=>`20000000-0000-4000-8000-${String(index).padStart(12,'0')}`;
// Keep the short values below the production 120px cap while long values
// overflow it. A denser short fixture can cap both heights on Linux fonts.
const indicators:IndicatorConfig[]=Array.from({length:6},(_,index)=>({id:outputID(index),type:'sma',parameters:{period:1}}));
const bounds=(locator:Locator)=>locator.evaluate(element=>{const r=element.getBoundingClientRect();return{x:r.x,y:r.y,width:r.width,height:r.height};});
const rows=(locator:Locator)=>locator.locator(':scope > span').evaluateAll(items=>new Set(items.map(item=>Math.round(item.getBoundingClientRect().top*10))).size);
const scrollSize=(locator:Locator)=>locator.evaluate(element=>({height:element.clientHeight,contentHeight:element.scrollHeight}));
const number=(value:number)=>value.toLocaleString('en-US',{maximumSignificantDigits:10});
async function staysAt(locator:Locator,text:string){
 const samples=await locator.evaluate(async element=>{const values:string[]=[];for(let index=0;index<6;index++){await new Promise<void>(resolve=>requestAnimationFrame(()=>resolve()));values.push(element.textContent??'');}return values;});
 expect(samples).toEqual(Array(6).fill(text));
}

async function hoverRegular(page:Page,chart:Locator,offset:number){
 let hovered:{x:number;y:number}|null=null;
 await expect.poll(async()=>{
  const point=await chart.getByTestId('chart-canvas').evaluate((element,offset)=>{
   const chartID=element.closest('[data-chart-id]')!.getAttribute('data-chart-id'),r=element.getBoundingClientRect();
   const geometry=(window as any).__testChartGaps().find((entry:{id:string})=>entry.id===chartID);
   if(!geometry)return null;
   const x=geometry.lastX+offset*geometry.barSpacing;
   return x>0&&x<geometry.timeScaleWidth?{x:r.x+x,y:r.y+r.height*.65}:null;
  },offset);
  if(!point)return false;hovered=point;await page.mouse.move(point.x,point.y);return true;
 }).toBe(true);
 return hovered!;
}

test('regular wrapped values change rows and scroll without moving or resizing the chart',async({page},testInfo)=>{
 await page.setViewportSize({width:1100,height:1000});
 const workspace=structuredClone(starter) as Workspace;workspace.fontSize=24;workspace.tabs[0].charts[0].indicators=indicators;
 workspace.tabs[0].grid={rows:1,columns:2,rowFractions:[1],columnFractions:[.5,.5]};
 await page.addInitScript(workspace=>sessionStorage.setItem('cryptodesk-explicit-test-workspace',JSON.stringify(workspace)),workspace);
 await openTestApp(page);
 const chart=page.getByTestId('chart-cell'),readout=chart.getByLabel('OHLCV'),canvas=chart.getByTestId('chart-canvas');
 const first=readout.locator(`[data-indicator-id="${outputID(0)}"] b`);
 await expect(first).toHaveText('61,000');
 const attachments=await page.evaluate(()=>(window as any).__testAttachCount()),canvasHandle=await canvas.locator('canvas').first().elementHandle();
 await page.evaluate(()=>{
  const subscription=(window as any).__testSubscriptions()[0],end=(window as any).__testChartGaps()[0].latestTime;
  (window as any).__testPublish({...subscription,revision:subscription.revision+1,kind:'bars',health:{state:'live',quote:{bid:99,ask:101,time:Date.now()}},bars:Array.from({length:100},(_,index)=>{
   const price=index%2&&index!==99?123456789.125:1.25;
   return{time:end-(99-index)*3600,open:price,high:price+1,low:Math.max(.25,price-1),close:price,volume:index%2?123456789.125:2,closed:index!==99,quality:'provisional',sourceRevision:2};
  })});
 });
 await expect(first).toHaveText(number(short));
 await hoverRegular(page,chart,-7);await expect(first).toHaveText(number(short));
 const before=await bounds(canvas),nativeBefore=await bounds(canvas.locator('canvas').first()),shortRows=await rows(readout),shortReadout=await bounds(readout),plot=await bounds(chart.locator('.chart-plot'));
 const shortScroll=await scrollSize(readout);
 expect(shortRows).toBeGreaterThan(1);
 expect(shortScroll.contentHeight).toBeLessThan(120);
 expect(shortScroll.contentHeight).toBe(shortScroll.height);
 const longPoint=await hoverRegular(page,chart,-6);await expect(first).toHaveText(number(long));
 await expect.poll(()=>rows(readout)).toBeGreaterThan(shortRows);
 await expect.poll(()=>bounds(canvas)).toEqual(before);
 expect(await bounds(canvas.locator('canvas').first())).toEqual(nativeBefore);
 expect(await bounds(chart.locator('.chart-plot'))).toEqual(plot);
 const quote=await bounds(chart.getByLabel('Bid and Ask',{exact:true})),values=await bounds(readout);
 expect(values.height).toBeGreaterThan(shortReadout.height);
 expect((await scrollSize(readout)).contentHeight).toBeGreaterThan(120);
 // The additional rows cover this pointer position only while the hovered
 // long values are retained. Resetting to latest short values would flap.
 await page.mouse.move(longPoint.x,values.y+(shortReadout.height+values.height)/2);
 await staysAt(first,number(long));
 expect(quote.y).toBeGreaterThanOrEqual(values.y+values.height);
 expect(quote.y+quote.height).toBeLessThanOrEqual(before.y+before.height);
 await expect(chart.getByLabel('Bid and Ask',{exact:true})).toContainText('Bid 99');
 // Dense values scroll within their own layer; the chart's wheel handler must
 // not receive that gesture or change zoom/following state.
 const scrollable=await readout.evaluate(element=>element.scrollHeight>element.clientHeight);
 expect(scrollable).toBe(true);
 const gap=await page.evaluate(()=>(window as any).__testChartGaps()[0]);
 const readoutBox=await bounds(readout);await page.mouse.move(readoutBox.x+readoutBox.width*.5,readoutBox.y+readoutBox.height*.5);await page.mouse.wheel(0,120);
 await expect.poll(()=>readout.evaluate(element=>element.scrollTop)).toBeGreaterThan(0);
 await staysAt(first,number(long));
 const after=await page.evaluate(()=>(window as any).__testChartGaps()[0]);
 expect(after.barSpacing).toBe(gap.barSpacing);expect(after.visibleTo).toBe(gap.visibleTo);expect(after.followingLive).toBe(gap.followingLive);
 expect(await bounds(canvas)).toEqual(before);
 expect(await bounds(canvas.locator('canvas').first())).toEqual(nativeBefore);
 // A correction of the retained hovered candle changes its rendered lengths
 // while the pointer is over the readout, without changing the scale range.
 await page.evaluate(()=>{
  const subscription=(window as any).__testSubscriptions()[0],end=(window as any).__testChartGaps()[0].latestTime;
  (window as any).__testPublish({...subscription,revision:subscription.revision+2,kind:'bars',bars:[{time:end-6*3600,open:1.25,high:2.25,low:.25,close:1.25,volume:2,closed:true,quality:'provisional',sourceRevision:3}]});
 });
 await expect(first).toHaveText(number(short));
 expect(await bounds(canvas)).toEqual(before);expect(await bounds(canvas.locator('canvas').first())).toEqual(nativeBefore);
 await hoverRegular(page,chart,-4);await expect(first).toHaveText(number(long));
 await page.mouse.move(0,0);await expect(first).toHaveText(number(short));
 expect(await page.evaluate(()=>(window as any).__testAttachCount())).toBe(attachments);
 expect(await canvasHandle!.evaluate(element=>element.isConnected)).toBe(true);
 await chart.screenshot({path:testInfo.outputPath('regular-fixed-readout.png')});
});

test('inspection wrapped values stay above a fixed plot when hovered values change length',async({page},testInfo)=>{
 await page.setViewportSize({width:750,height:1000});
 const workspace=structuredClone(starter) as Workspace;workspace.fontSize=24;
 await page.addInitScript(workspace=>sessionStorage.setItem('cryptodesk-explicit-test-workspace',JSON.stringify(workspace)),workspace);
 await openTestApp(page);
 const fields=['open','high','low','close',...Array.from({length:6},(_,index)=>`sma_${index+1}`)];
 const file:AnalysisFile={id:'stable-file',name:'btcusd-d1-stable.csv',symbol:'btcusd',timeframe:'d1',fields,bytes:4096};
 const result:AnalysisResult={id:'stable-result',fileId:file.id,name:file.name,symbol:file.symbol,timeframe:file.timeframe,status:'completed',rows:41,matches:1};
 const start=Date.UTC(2025,0,1),bars=Array.from({length:41},(_,index)=>({index,time:start+index*86400000,values:{open:100+index,high:200,low:50,close:110,...Object.fromEntries(fields.slice(4).map(field=>[field,index%2?long:short]))}}));
 const data:AnalysisChart={resultId:result.id,name:file.name,symbol:file.symbol,timeframe:file.timeframe,occurrence:0,totalMatches:1,matchTime:bars[20].time,matchIndex:20,startIndex:0,fields,bars};
 await page.evaluate(({file,result,data})=>{
  (window as any).__testSetEnrichmentFiles([file]);
  (window as any).__testSetAnalysisView({...((window as any).__testAnalysisView()),profitabilityFilter:0});
  (window as any).__testSetAnalysisCharts({[`${result.id}:0`]:data});
  (window as any).__testSetAnalysisInfo({active:false,phase:'completed',total:1,completed:1,failed:0,currentFile:'',progress:100,rows:41,totalMatches:1,matchedFiles:1,results:[result]});
 },{file,result,data});
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await page.getByRole('button',{name:`Inspect ${file.name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true}),plot=dialog.getByTestId('analysis-chart'),readout=dialog.getByLabel('Match bar values',{exact:true});
 await expect(plot).toHaveAttribute('data-initial-bar-spacing',/\d/);
 const canvas=plot.locator('canvas').first(),canvasHandle=await canvas.elementHandle(),value=readout.locator('span[data-field="sma_1"] b');
 const canvasBox=await bounds(canvas),spacing=Number(await plot.getAttribute('data-initial-bar-spacing'));
 const firstX=canvasBox.x+canvasBox.width*.45,y=canvasBox.y+canvasBox.height*.65;
 const before=await bounds(plot),beforeCanvas=await bounds(canvas),rowCounts:number[]=[],heights=new Map<string,number>(),scrollSizes=new Map<string,Awaited<ReturnType<typeof scrollSize>>>(),points=new Map<string,number>();
 let previous='';
 for(const x of [firstX,firstX+spacing]){
  await page.mouse.move(x,y);await expect(readout.locator('strong')).toContainText('Hovered bar:');
  if(previous)await expect(value).not.toHaveText(previous);
  const current=(await value.textContent())!;expect([number(short),number(long)]).toContain(current);previous=current;
  rowCounts.push(await rows(readout));
  heights.set(current,(await bounds(readout)).height);points.set(current,x);
  scrollSizes.set(current,await scrollSize(readout));
  await expect.poll(()=>bounds(plot)).toEqual(before);expect(await bounds(canvas)).toEqual(beforeCanvas);
 }
 expect(Math.max(...rowCounts)).toBeGreaterThan(Math.min(...rowCounts));
 const shortHeight=heights.get(number(short))!,longHeight=heights.get(number(long))!;
 const shortScroll=scrollSizes.get(number(short))!,longScroll=scrollSizes.get(number(long))!;
 expect(Math.min(...rowCounts)).toBeGreaterThan(1);
 expect(shortScroll.contentHeight).toBeLessThan(120);
 expect(shortScroll.contentHeight).toBe(shortScroll.height);
 expect(longScroll.contentHeight).toBeGreaterThan(120);
 expect(longHeight).toBeGreaterThan(shortHeight);
 await page.mouse.move(points.get(number(long))!,y);await expect(value).toHaveText(number(long));
 const readoutBox=await bounds(readout);
 await page.mouse.move(points.get(number(long))!,readoutBox.y+(shortHeight+longHeight)/2);await staysAt(value,number(long));
 await expect(readout.locator('strong')).toContainText('Hovered bar:');
 expect(await readout.evaluate(element=>element.scrollHeight>element.clientHeight)).toBe(true);
 await page.mouse.move(readoutBox.x+readoutBox.width*.5,readoutBox.y+readoutBox.height*.5);await page.mouse.wheel(0,100);
 await expect.poll(()=>readout.evaluate(element=>element.scrollTop)).toBeGreaterThan(0);await staysAt(value,number(long));
 expect(await bounds(plot)).toEqual(before);expect(await bounds(canvas)).toEqual(beforeCanvas);
 await page.mouse.move(0,0);await expect(readout.locator('strong')).toContainText('Signal bar:');await expect(value).toHaveText(number(short));
 expect(await canvasHandle!.evaluate(element=>element.isConnected)).toBe(true);
 await dialog.screenshot({path:testInfo.outputPath('inspection-fixed-readout.png')});
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisChartResources())).toEqual({charts:0,observers:0,listeners:0});
});
