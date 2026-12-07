import {test,expect,type Locator,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';
import type {AnalysisChart,AnalysisFile,AnalysisResult} from '../src/workspace/screenerAnalysis';

const fields=['open','high','low','close','sma_3','ema_5','rsi_14','rsi_21','sma_999'];
const colors={sma_3:[231,173,81],ema_5:[104,184,247],rsi_14:[181,139,234],rsi_21:[241,139,123]};
const file:AnalysisFile={id:'hover-file',name:'btcusd-d1-hover.csv',symbol:'btcusd',timeframe:'d1',fields,bytes:4096};
const result:AnalysisResult={id:'hover-result',fileId:file.id,name:file.name,symbol:file.symbol,timeframe:file.timeframe,status:'completed',rows:41,matches:2};

function chart(occurrence=0):AnalysisChart{
 const start=Date.UTC(2025,0,1),bars=Array.from({length:41},(_,index)=>({index,time:start+index*86400000,values:{open:100,high:120,low:80,close:110,sma_3:90,ema_5:occurrence?90:115,rsi_14:30,rsi_21:70}}));
 return {resultId:result.id,name:file.name,symbol:file.symbol,timeframe:file.timeframe,occurrence,totalMatches:2,matchTime:bars[20].time,matchIndex:20,startIndex:0,fields,bars};
}

async function open(page:Page){
 await openTestApp(page);
 await page.evaluate(({file,result,first,next})=>{
  document.documentElement.dataset.theme='light';
  (window as any).__testSetEnrichmentFiles([file]);
  (window as any).__testSetAnalysisView({...((window as any).__testAnalysisView()),profitabilityFilter:0});
  (window as any).__testSetAnalysisCharts({[`${result.id}:0`]:first,[`${result.id}:1`]:next});
  (window as any).__testSetAnalysisInfo({active:false,phase:'completed',total:1,completed:1,failed:0,currentFile:'',progress:100,rows:41,totalMatches:2,matchedFiles:1,results:[result]});
 },{file,result,first:chart(),next:chart(1)});
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await page.getByRole('button',{name:`Inspect ${file.name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});
 await expect(dialog.getByTestId('analysis-chart')).toHaveAttribute('data-initial-bar-spacing',/\d/);
 return dialog;
}

// Read actual rendered series pixels, rather than synthesizing chart events or
// guessing a price-scale mapping. Flat fixtures make the native line identifiable.
async function linePoint(plot:Locator,color:number[]){
 return plot.locator('canvas').evaluateAll((canvases,color)=>{
  let best:{x:number;y:number;matches:number}|null=null;
  for(const element of canvases){
   const canvas=element as HTMLCanvasElement,rect=canvas.getBoundingClientRect(),context=canvas.getContext('2d');
   if(!context||rect.width<300||rect.height<70)continue;
   const pixels=context.getImageData(0,0,canvas.width,canvas.height).data,chroma=color.map(channel=>255-channel),magnitude=chroma.reduce((sum,channel)=>sum+channel*channel,0);
   const matchesColor=(i:number)=>{const shade=chroma.reduce((sum,channel,index)=>sum+(255-pixels[i+index])*channel,0)/magnitude;return pixels[i+3]>40&&shade>.15&&shade<=1.1&&chroma.every((channel,index)=>Math.abs(pixels[i+index]-(255-shade*channel))<5);};
   for(let y=4;y<canvas.height-4;y++){
    let matches=0;for(let x=Math.floor(canvas.width*.2);x<canvas.width*.8;x++){
     const i=(y*canvas.width+x)*4;if(matchesColor(i))matches++;
    }
    if(matches>canvas.width*.3&&(!best||matches>best.matches))best={x:rect.x+rect.width*.5,y:rect.y+(y+.5)*rect.height/canvas.height,matches};
   }
  }
  return best;
 },color);
}

async function dotPoint(plot:Locator,color:number[]){
 return plot.locator('canvas').evaluateAll((canvases,color)=>{
  for(const element of canvases){
   const canvas=element as HTMLCanvasElement,rect=canvas.getBoundingClientRect(),context=canvas.getContext('2d');
   if(!context||rect.width<300||rect.height<70)continue;
   const pixels=context.getImageData(0,0,canvas.width,canvas.height).data,chroma=color.map(channel=>255-channel),magnitude=chroma.reduce((sum,channel)=>sum+channel*channel,0);
   const matchesColor=(i:number)=>{const shade=chroma.reduce((sum,channel,index)=>sum+(255-pixels[i+index])*channel,0)/magnitude;return pixels[i+3]>40&&shade>.15&&shade<=1.1&&chroma.every((channel,index)=>Math.abs(pixels[i+index]-(255-shade*channel))<5);};
   let count=0,minX=Infinity,maxX=-Infinity,minY=Infinity,maxY=-Infinity;
   for(let y=2;y<canvas.height-2;y++)for(let x=Math.floor(canvas.width*.2);x<canvas.width*.8;x++){
    const i=(y*canvas.width+x)*4;
    if(matchesColor(i)){count++;minX=Math.min(minX,x);maxX=Math.max(maxX,x);minY=Math.min(minY,y);maxY=Math.max(maxY,y);}
   }
   // A base-series stroke spans the pane; a native crosshair dot is a compact blob.
   if(count>8&&maxX-minX<20&&maxY-minY<20)return{x:rect.x+(minX+maxX+1)/2*rect.width/canvas.width,y:rect.y+(minY+maxY+1)/2*rect.height/canvas.height};
  }
  return null;
 },color);
}

async function hoverDot(page:Page,plot:Locator,color:number[]){
 let line:Awaited<ReturnType<typeof linePoint>>=null;
 await expect.poll(async()=>{line=await linePoint(plot,color);return!!line;}).toBe(true);
 await page.mouse.move(line!.x,line!.y);
 let dot:Awaited<ReturnType<typeof dotPoint>>=null;
 await expect.poll(async()=>{dot=await dotPoint(plot,color);return!!dot;}).toBe(true);
 await page.mouse.move(dot!.x,dot!.y);return dot!;
}

test('hovering an inspection dot bolds only its exact bottom indicator and clears on gaps, hidden plots, navigation and close',async({page},testInfo)=>{
 const dialog=await open(page),plot=dialog.getByTestId('analysis-chart'),legend=dialog.locator('.analysis-chart-fields');
 const highlighted=()=>legend.locator('label[data-highlighted="true"]');
 const row=(field:string)=>legend.locator(`label[data-field="${field}"]`);
 for(const field of ['sma_3','ema_5','rsi_14','rsi_21'] as const){
  await hoverDot(page,plot,colors[field]);
  await expect(highlighted()).toHaveCount(1);await expect(row(field)).toHaveAttribute('data-highlighted','true');
  expect(await row(field).locator('span').evaluate(element=>Number(getComputedStyle(element).fontWeight))).toBeGreaterThanOrEqual(700);
  expect(await row(field).locator('b').evaluate(element=>Number(getComputedStyle(element).fontWeight))).toBeGreaterThanOrEqual(700);
 }
 await dialog.screenshot({path:testInfo.outputPath('inspection-dot-highlight.png')});
 await page.mouse.move(0,0);await expect(highlighted()).toHaveCount(0);
 const first=await hoverDot(page,plot,colors.sma_3);await expect(row('sma_3')).toHaveAttribute('data-highlighted','true');
 await page.mouse.move(first.x,first.y+25);await expect(highlighted()).toHaveCount(0);
 await row('sma_3').getByRole('checkbox').uncheck();await expect(highlighted()).toHaveCount(0);
 await page.mouse.move(first.x,first.y);await expect(highlighted()).toHaveCount(0);await expect(row('sma_999').locator('b')).toHaveText('—');
 await row('sma_3').getByRole('checkbox').check();await hoverDot(page,plot,colors.sma_3);await expect(row('sma_3')).toHaveAttribute('data-highlighted','true');
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();await expect(dialog.getByText('Occurrence 2 of 2',{exact:true})).toBeVisible();await expect(highlighted()).toHaveCount(0);
 // Coincident dots select one concrete entry and remain stable on repeated moves.
 // Both occurrences retain the same candle scale and 90-price position; the
 // overlapping base strokes blend, so locate their actual topmost dot instead.
 await page.mouse.move(first.x,first.y);
 let overlap:Awaited<ReturnType<typeof dotPoint>>=null;
 await expect.poll(async()=>{overlap=await dotPoint(plot,colors.ema_5);return!!overlap;}).toBe(true);
 await page.mouse.move(overlap!.x,overlap!.y);await expect(highlighted()).toHaveCount(1);
 const selected=await highlighted().getAttribute('data-field');expect(['sma_3','ema_5']).toContain(selected);
 await page.mouse.move(overlap!.x+.5,overlap!.y);await expect(highlighted()).toHaveCount(1);await expect(highlighted()).toHaveAttribute('data-field',selected!);
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisChartResources())).toEqual({charts:0,observers:0,listeners:0});
});
