import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';
import type {AnalysisChart,AnalysisFile,AnalysisResult} from '../src/workspace/screenerAnalysis';

const midpoint='senkou_midpoint_9_26_52';
const fields=['timestamp','open','high','low','close','volume','tenkan_9','kijun_26','senkou_a_9_26','senkou_b_52',midpoint];
const file:AnalysisFile={id:'inspection-file',name:'btcusd-d1-inspection.csv',symbol:'btcusd',timeframe:'d1',fields,bytes:4096};
const result:AnalysisResult={id:'inspection-result',fileId:file.id,name:file.name,symbol:file.symbol,timeframe:file.timeframe,status:'completed',rows:200,matches:2};
const resources=(page:Page)=>page.evaluate(()=>(window as any).__testAnalysisChartResources());

async function openAnalysis(page:Page,availableFields=fields){
 await openTestApp(page);
 await page.evaluate(file=>{
  (window as any).__testSetEnrichmentFiles([file]);
  (window as any).__testSetAnalysisView({...((window as any).__testAnalysisView()),profitabilityFilter:0});
 },{...file,fields:availableFields});
 await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(page.getByRole('button',{name:'Apply conditions',exact:true})).toBeEnabled();
}

async function inspect(page:Page,chart:AnalysisChart,next:AnalysisChart={...chart,occurrence:1}){
 await page.evaluate(({result,chart,next})=>{
  (window as any).__testSetAnalysisCharts({[`${result.id}:0`]:chart,[`${result.id}:1`]:next});
  (window as any).__testSetAnalysisInfo({active:false,phase:'completed',total:1,completed:1,failed:0,currentFile:'',progress:100,rows:200,totalMatches:2,matchedFiles:1,results:[result]});
 },{result,chart,next});
 await page.getByRole('button',{name:`Inspect ${file.name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});
 await expect(dialog.getByTestId('analysis-chart').locator('canvas').first()).toBeVisible();
 await expect(dialog.getByTestId('analysis-chart')).toHaveAttribute('data-initial-bar-spacing',/\d/);
 return dialog;
}

function chart(availableFields=fields):AnalysisChart{
 const start=Date.UTC(2025,0,1),values={open:100,high:110,low:90,close:101,volume:1234.5,tenkan_9:102,kijun_26:99,senkou_a_9_26:105,senkou_b_52:95,[midpoint]:100};
 const bars=Array.from({length:41},(_,index)=>({index,time:start+index*86400000,values:{...values}}));
 return {resultId:result.id,name:file.name,symbol:file.symbol,timeframe:file.timeframe,occurrence:0,totalMatches:2,matchTime:bars[20].time,matchIndex:20,startIndex:0,fields:availableFields,bars};
}

test('Ichimoku cloud midpoint is a named comparison input and persists with the saved condition',async({page})=>{
 await openAnalysis(page);
 const left=page.getByLabel('Condition 1 left field',{exact:true});
 await expect(left.locator(`optgroup[label="Ichimoku"] option[value="${midpoint}"]`)).toHaveText('Ichimoku cloud midpoint (9, 26, 52)');
 await left.selectOption(midpoint);
 await page.getByLabel('Condition 1 right type',{exact:true}).selectOption('number');
 await page.getByLabel('Condition 1 right constant',{exact:true}).fill('100');
 await page.getByRole('button',{name:'Save as new',exact:true}).click();
 const save=page.getByRole('dialog',{name:'Save condition',exact:true});
 await save.getByLabel('Condition name',{exact:true}).fill('Cloud midpoint comparison');
 await save.getByRole('button',{name:'Save condition',exact:true}).click();await expect(save).toHaveCount(0);
 await left.selectOption('close');
 await page.getByRole('button',{name:'Load condition Cloud midpoint comparison',exact:true}).click();
 await expect(left).toHaveValue(midpoint);
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest().conditions[0])).toMatchObject({left:{kind:'field',field:midpoint},right:{kind:'number',value:100}});
});

test('inspection hover shows every indicator and qualified argument after OHLC, wraps, and retains hidden and missing values',async({page})=>{
 const qualified='h4:kijun_26[offset 2][highest 3]';
 const availableFields=['timestamp','macd_signal_12_26_9','close','open','low','high','volume','atr_14','ema_200',qualified,midpoint];
 await openAnalysis(page,availableFields);
 const data=chart(availableFields);
 for(const row of data.bars)Object.assign(row.values,{open:100+row.index,high:110+row.index,low:90+row.index,close:101+row.index,macd_signal_12_26_9:row.index+1.25,atr_14:row.index+0.625,[qualified]:row.index+98.5});
 const dialog=await inspect(page,data),readout=dialog.getByLabel('Match bar values',{exact:true});
 const value=(field:string)=>readout.locator(`span[data-field="${field}"]`);
 await expect(readout.locator('span')).toHaveCount(availableFields.length-1);
 expect(await readout.locator('span').evaluateAll(items=>items.slice(0,4).map(item=>item.getAttribute('data-field')))).toEqual(['open','high','low','close']);
 await expect(value('volume').locator('b')).toHaveText('1,234.5');
 await expect(value('macd_signal_12_26_9')).toContainText('Signal (12, 26, 9)');
 await expect(value(qualified)).toContainText('h4 [offset 2][highest 3]');
 await expect(value('ema_200').locator('b')).toHaveText('—');
 await dialog.locator('.analysis-chart-fields label').filter({hasText:'Signal (12, 26, 9)'}).getByRole('checkbox').uncheck();
 const hover=async(ratio:number)=>{
  await readout.scrollIntoViewIfNeeded();
  const canvas=await dialog.getByTestId('analysis-chart').locator('canvas').first().boundingBox();expect(canvas).not.toBeNull();
  await page.mouse.move(canvas!.x+canvas!.width*ratio,canvas!.y+Math.min(80,canvas!.height*.2));
 };
 let previousOpen=120;
 for(const ratio of [.44,.58]){
  await hover(ratio);await expect(readout.locator('strong')).toContainText('Hovered bar:');
  await expect.poll(async()=>Number(await value('open').locator('b').textContent())).not.toBe(previousOpen);
  const index=Number(await value('open').locator('b').textContent())-100;expect(Number.isInteger(index)).toBe(true);expect(index).not.toBe(data.matchIndex);
  await expect(readout.locator('strong')).toContainText(new Date(data.bars[index].time).toISOString().slice(0,10));
  await expect(value('macd_signal_12_26_9').locator('b')).toHaveText(String(index+1.25));
  await expect(value('atr_14').locator('b')).toHaveText(String(index+0.625));
  await expect(value(qualified).locator('b')).toHaveText(String(index+98.5));
  previousOpen=index+100;
 }
 await expect(value('ema_200').locator('b')).toHaveText('—');
 const close=await value('close').boundingBox(),firstIndicator=await value('macd_signal_12_26_9').boundingBox();
 expect(firstIndicator!.x).toBeGreaterThan(close!.x+close!.width);expect(Math.abs(firstIndicator!.y-close!.y)).toBeLessThan(1);
 await page.setViewportSize({width:800,height:1000});
 await expect.poll(async()=>{const open=await value('open').boundingBox(),last=await value(midpoint).boundingBox();return last!.y-open!.y;}).toBeGreaterThan(5);
 expect(await readout.evaluate(element=>element.scrollWidth<=element.clientWidth)).toBe(true);
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();
 await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});

test('inspection paints the complete cloud between its actual spans and releases it on toggles and navigation',async({page},testInfo)=>{
 await openAnalysis(page);await page.evaluate(()=>{document.documentElement.dataset.theme='light';});
 const data=chart();
 data.ichimoku=[{conversion:'tenkan_9',base:'kijun_26',spanA:'senkou_a_9_26',spanB:'senkou_b_52',midpoint}];
 const next=chart(['timestamp','open','high','low','close']);next.occurrence=1;
 const dialog=await inspect(page,data,next);
 // Count actual blended fill pixels, not descriptor flags or series metadata.
 const cloudPixels=()=>dialog.getByTestId('analysis-chart').locator('canvas').evaluateAll(canvases=>{
  let count=0;
  for(const element of canvases){
   const canvas=element as HTMLCanvasElement,context=canvas.getContext('2d');if(!context)continue;
   const pixels=context.getImageData(0,0,canvas.width,canvas.height).data;
   for(let i=0;i<pixels.length;i+=4)if(pixels[i+3]>250&&Math.abs(pixels[i]-212)<=1&&Math.abs(pixels[i+1]-237)<=1&&Math.abs(pixels[i+2]-235)<=1)count++;
  }
  return count;
 });
 await page.mouse.move(0,0);await expect.poll(cloudPixels).toBeGreaterThan(1000);
 await dialog.screenshot({path:testInfo.outputPath('match-inspection-cloud.png')});
 const spanB=dialog.locator('.analysis-chart-fields label').filter({hasText:'B (52)'}).getByRole('checkbox');
 await spanB.uncheck();await expect.poll(cloudPixels).toBe(0);
 await spanB.check();await page.mouse.move(0,0);await expect.poll(cloudPixels).toBeGreaterThan(1000);
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();
 await expect(dialog.getByText('Occurrence 2 of 2',{exact:true})).toBeVisible();
 await expect.poll(cloudPixels).toBe(0);await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:2});
 await dialog.getByRole('button',{name:'← Previous match',exact:true}).click();
 await expect(dialog.getByText('Occurrence 1 of 2',{exact:true})).toBeVisible();
 await page.mouse.move(0,0);await expect.poll(cloudPixels).toBeGreaterThan(1000);
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();
 await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});
