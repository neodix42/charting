import {setAnalysisRightConstant} from './helpers/analysis';
import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';
import {THEME_OPTIONS} from '../src/workspace/themes';
import type {AnalysisChart,AnalysisFile,AnalysisInfo,AnalysisRequest,AnalysisResult} from '../src/workspace/screenerAnalysis';

const fields=['timestamp','open','high','low','close','volume','ema_200','atr_14','macd_12_26','macd_histogram_12_26_9'];
const file=(index:number,symbol='btcusd',timeframe='d1'):AnalysisFile=>({id:`file-${index}`,name:`${symbol}-${timeframe}-${index}.csv`,symbol,timeframe,fields:[...fields],bytes:4096});
const result=(index:number,symbol='btcusd',matches=2,timeframe='d1'):AnalysisResult=>({id:`result-${index}`,fileId:`file-${index}`,name:file(index,symbol,timeframe).name,symbol,timeframe,status:'completed',rows:200,matches,firstTime:Date.UTC(2024,0,5),lastTime:Date.UTC(2024,0,5+matches-1)});
async function open(page:Page,files:AnalysisFile[]=[file(0),file(1,'ethusd','h4')]){
 await openTestApp(page);await page.evaluate(files=>{(window as any).__testSetEnrichmentFiles(files);const view=(window as any).__testAnalysisView();(window as any).__testSetAnalysisView({...view,profitabilityFilter:0});},files);
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(page.getByRole('heading',{name:'Visual condition rows',exact:true})).toBeVisible();
 await expect(page.getByRole('button',{name:'Apply conditions',exact:true})).toBeEnabled();
}
async function complete(page:Page,results:AnalysisResult[]){
 await page.evaluate(results=>(window as any).__testSetAnalysisInfo({active:false,phase:'completed',total:results.length,completed:results.length,failed:results.filter((r:any)=>r.error).length,currentFile:'',progress:100,rows:results.reduce((n:number,r:any)=>n+r.rows,0),totalMatches:results.reduce((n:number,r:any)=>n+r.matches,0),matchedFiles:results.filter((r:any)=>r.matches).length,results}),results);
 await expect(page.getByRole('heading',{name:'Matching assets',exact:true})).toBeVisible();
}
const control=(page:Page,name:string)=>page.getByLabel(name,{exact:true});
const resources=(page:Page)=>page.evaluate(()=>(window as any).__testAnalysisChartResources());

test('Profitable percentage sorts all pages numerically and preserves category and chart navigation order',async({page})=>{
 const symbols=['btcusd','ethusd','eurusd'],percentages=[50,0,100,10,90,20,80,30,70,40,60,50];
 const files=percentages.map((_,index)=>file(index,symbols[index%3]));
 const counts={takeProfitHits:0,stopLossHits:0,expired:0,insufficientData:0,invalidLevels:0,unavailable:0,profitablePercent:0};
 const results=percentages.map((percent,index)=>({...result(index,symbols[index%3],1),simulation:{...counts,profitablePercent:percent}}));
 results.push(result(12,'ethusd',1),{...result(13,'btcusd',1,'tick'),simulation:{...counts,unavailable:1}});
 await open(page,files);await complete(page,results);
 await page.evaluate(()=>(window as any).__testSetAnalysisInfo({tradeSimulation:{stopLoss:'low',takeProfit:'high',duration:5}}));
 const sort=page.getByRole('button',{name:'Sort by Profitable, %',exact:true}),header=page.getByRole('columnheader',{name:'Profitable, %',exact:true});
 const names=(indices:number[])=>indices.map(index=>results[index].name);
 const shown=page.locator('.analysis-results tr.analysis-file-match td:first-child>strong');
 await expect(header).toHaveAttribute('aria-sort','descending');
 await expect(shown).toHaveText(names([2,4,6,8,10,0,11,9,7,5]));
 await expect(page.getByRole('navigation',{name:'Analysis file pages',exact:true})).toContainText('Files 1–10 of 14');
 await page.getByRole('button',{name:'Next files',exact:true}).click();await expect(shown).toHaveText(names([3,1,12,13]));
 await sort.click();await expect(header).toHaveAttribute('aria-sort','ascending');
 await expect(shown).toHaveText(names([1,3,5,7,9,0,11,10,8,6]));
 await control(page,'Result asset category').selectOption('Cryptocurrencies');
 await expect(shown).toHaveText(names([1,3,7,9,0,10,6,4,12,13]));
 await control(page,'Result asset category').selectOption('');await expect(shown).toHaveText(names([1,3,5,7,9,0,11,10,8,6]));
 await sort.focus();await page.keyboard.press('Enter');await expect(header).toHaveAttribute('aria-sort','descending');
 await expect(shown).toHaveText(names([2,4,6,8,10,0,11,9,7,5]));
 await page.getByRole('button',{name:`Inspect ${results[5].name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});
 await expect(dialog.locator('header h2')).toContainText('EURUSD');
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();await expect(dialog.locator('header h2')).toContainText('BTCUSD');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisChartRequests().at(-1)?.resultID)).toBe('result-3');
 await dialog.getByRole('button',{name:'← Previous match',exact:true}).click();await expect(dialog.locator('header h2')).toContainText('EURUSD');
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
});

async function saveCondition(page:Page,name:string){
 await page.getByRole('button',{name:'Save as new',exact:true}).click();await control(page,'Condition name').fill(name);
 const dialog=page.getByRole('dialog',{name:'Save condition',exact:true});
 await dialog.getByRole('button',{name:'Save condition',exact:true}).click();await expect(dialog).toHaveCount(0);
}
async function openRename(page:Page,name:string){
 await page.getByRole('button',{name:`Load condition ${name}`,exact:true}).click({button:'right'});
 await page.getByRole('menuitem',{name:'Rename',exact:true}).click();
 return page.getByRole('dialog',{name:'Rename condition',exact:true});
}

test('Analysis loads only when visible and exposes grouped enriched fields plus every comparison',async({page})=>{
 await openTestApp(page);expect(await page.evaluate(()=>(window as any).__testAnalysisReads())).toBe(0);
 await page.evaluate(files=>(window as any).__testSetEnrichmentFiles(files),[file(0),file(1,'ethusd','h4')]);
 await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await expect(page.getByRole('heading',{name:'Visual condition rows'})).toBeVisible();
 await expect(control(page,'Condition 1 left field').locator('optgroup[label="MACD"] option')).toContainText(['MACD (12, 26)','Histogram (12, 26, 9)']);
 await expect(control(page,'Condition 1 operator').locator('option')).toHaveCount(13);
 await expect(control(page,'Condition 1 left timeframe').locator('option')).toHaveText(['Same as file','d1','h4']);
 await expect(page.getByText('All rows must match (AND). Every closed bar in the selected downloaded CSV files is checked.',{exact:true})).toBeVisible();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testLeases())).toBe(0);
});

test('Is equal saves, reloads and submits calendar and temporal comparisons',async({page})=>{
 await open(page,[{...file(0),fields:[...fields,'weekday','hour']}]);
 await control(page,'Condition 1 left field').selectOption('weekday');await control(page,'Condition 1 operator').selectOption('equal');
 await setAnalysisRightConstant(page,1,'1');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();
 await control(page,'Condition 2 operator').selectOption('occurredWithin');await control(page,'Condition 2 comparison').selectOption('equal');
 await control(page,'Condition 2 left field').selectOption('hour');await setAnalysisRightConstant(page,2,'0');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();
 await control(page,'Condition 3 operator').selectOption('remainedFor');await control(page,'Condition 3 comparison').selectOption('equal');
 await control(page,'Condition 3 right type').selectOption('field');await control(page,'Condition 3 right field').selectOption('close');
 await control(page,'Condition 3 right bars ago').fill('1');
 await page.getByRole('button',{name:'Save as new',exact:true}).click();
 await control(page,'Condition name').fill('Monday equality');
 await page.getByRole('dialog',{name:'Save condition',exact:true}).getByRole('button',{name:'Save condition',exact:true}).click();
 await expect(page.getByRole('dialog',{name:'Save condition',exact:true})).toHaveCount(0);
 await control(page,'Condition 1 operator').selectOption('above');
 await page.getByRole('button',{name:'Load condition Monday equality',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions[0].operator)).toBe('equal');
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(control(page,'Condition 1 operator')).toHaveValue('equal');
 await expect(control(page,'Condition 2 comparison')).toHaveValue('equal');await expect(control(page,'Condition 3 comparison')).toHaveValue('equal');
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 const request=await page.evaluate(()=>(window as any).__testAnalysisRequest()) as AnalysisRequest;
 expect(request.conditions).toHaveLength(3);
 expect(request.conditions[0]).toMatchObject({operator:'equal',left:{field:'weekday'},right:{kind:'number',value:1}});
 expect(request.conditions[1]).toMatchObject({operator:'occurredWithin',comparison:'equal',left:{field:'hour'},right:{kind:'number',value:0}});
 expect(request.conditions[2]).toMatchObject({operator:'remainedFor',comparison:'equal',right:{kind:'field',field:'close',offset:1}});
});

test('visual AND rows submit MACD, cross-timeframe candle and ATR distance operands',async({page})=>{
 await open(page);
 await control(page,'Condition 1 left field').selectOption('macd_histogram_12_26_9');await setAnalysisRightConstant(page,1,'0');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();
 await control(page,'Condition 2 operator').selectOption('crossesAbove');
 await control(page,'Condition 2 right type').selectOption('field');await control(page,'Condition 2 right field').selectOption('ema_200');
 await control(page,'Condition 2 right timeframe').selectOption('d1');await control(page,'Condition 2 right bars ago').fill('1');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();
 await control(page,'Condition 3 left field').selectOption('low');await control(page,'Condition 3 operator').selectOption('withinDistance');
 await control(page,'Condition 3 right type').selectOption('field');await control(page,'Condition 3 right field').selectOption('ema_200');
 await control(page,'Condition 3 distance field').selectOption('atr_14');await control(page,'Condition 3 distance multiplier').fill('0.2');
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 const request=await page.evaluate(()=>(window as any).__testAnalysisRequest()) as AnalysisRequest;
 expect(request.conditions).toHaveLength(3);
 expect(request.conditions[0]).toMatchObject({operator:'above',left:{field:'macd_histogram_12_26_9'},right:{kind:'number',value:0}});
 expect(request.conditions[1]).toMatchObject({operator:'crossesAbove',right:{field:'ema_200',timeframe:'d1',offset:1}});
 expect(request.conditions[2]).toMatchObject({operator:'withinDistance',left:{field:'low'},right:{field:'ema_200'},distance:{field:'atr_14'},multiplier:0.2});
 await expect(control(page,'Condition 1 left field')).toBeDisabled();await page.getByRole('button',{name:'Cancel analysis',exact:true}).click();
 await expect(control(page,'Condition 1 left field')).toBeEnabled();
});

test('temporal/window operators retain both operand sides, allow between bounds and remove rows',async({page})=>{
 await open(page);await control(page,'Condition 1 operator').selectOption('highest');
 await expect(control(page,'Condition 1 right type')).toBeVisible();await control(page,'Condition 1 right type').selectOption('field');await control(page,'Condition 1 right field').selectOption('high');
 await control(page,'Condition 1 bar window').fill('20');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();await control(page,'Condition 2 operator').selectOption('remainedFor');await control(page,'Condition 2 comparison').selectOption('between');
 await control(page,'Condition 2 upper constant').fill('70');await setAnalysisRightConstant(page,2,'30');await control(page,'Condition 2 bar window').fill('5');
 await expect(page.getByText(/Highest \/ lowest compares the left value/)).toBeVisible();
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 const request=await page.evaluate(()=>(window as any).__testAnalysisRequest()) as AnalysisRequest;
 expect(request.conditions[0]).toMatchObject({operator:'highest',right:{kind:'field',field:'high'},bars:20});
 expect(request.conditions[1]).toMatchObject({operator:'remainedFor',comparison:'between',bars:5,right:{value:30},upper:{value:70}});
 await page.getByRole('button',{name:'Cancel analysis',exact:true}).click();await page.getByRole('button',{name:'Remove condition 2',exact:true}).click();
 await expect(control(page,'Condition 2 operator')).toHaveCount(0);await page.getByRole('button',{name:'Remove condition 1',exact:true}).click();
 await expect(page.getByRole('button',{name:'Apply conditions',exact:true})).toBeDisabled();await expect(page.getByText('Add at least one condition before scanning.',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Add condition',exact:false}).click();await expect(control(page,'Condition 1 operator')).toBeVisible();
});

test('advanced operators initialize unused Go zero-value operands and comparisons',async({page})=>{
 for(const operator of ['between','withinDistance','occurredWithin','remainedFor']){
  await openTestApp(page);
  await page.evaluate(files=>{
   (window as any).__testSetEnrichmentFiles(files);
   (window as any).__testSetAnalysisView({conditions:[{id:'condition-1',operator:'above',comparison:'',left:{kind:'field',field:'close',timeframe:'same',offset:0,aggregate:'value',window:1},right:{kind:'number',value:0},upper:{kind:'',field:'',value:0},distance:{kind:'',field:'',value:0},multiplier:1,bars:3}]});
  },[file(0)]);
  await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
  await expect(control(page,'Condition 1 operator')).toBeEnabled();await control(page,'Condition 1 operator').selectOption(operator);
  if(operator==='between')await expect(control(page,'Condition 1 upper constant')).toHaveValue('100');
  if(operator==='withinDistance')await expect(control(page,'Condition 1 distance field')).toHaveValue('atr_14');
  if(operator==='occurredWithin'||operator==='remainedFor')await expect(control(page,'Condition 1 comparison')).toHaveValue('above');
  await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
  const request=await page.evaluate(()=>(window as any).__testAnalysisRequest()) as AnalysisRequest;
  expect(request.conditions[0]).toMatchObject({operator,comparison:'above',upper:{kind:'number',value:100},distance:{kind:'field',field:'atr_14'}});
 }
});

test('draft edits coalesce durably and restore after reload without being applied',async({page})=>{
 await open(page);await page.evaluate(()=>(window as any).__testHoldAnalysisSaves());
 await setAnalysisRightConstant(page,1,'10');await control(page,'Condition 1 left field').selectOption('ema_200');
 await control(page,'Condition 1 left timeframe').selectOption('h4');await control(page,'Condition 1 left bars ago').fill('2');
 await control(page,'Condition 1 left aggregation').selectOption('highest');await control(page,'Condition 1 left aggregation window').fill('20');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisSaves().length)).toBe(1);
 await page.evaluate(()=>(window as any).__testReleaseAnalysisSaves());
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions[0].left)).toMatchObject({field:'ema_200',timeframe:'h4',offset:2,aggregate:'highest',window:20});
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(control(page,'Condition 1 left field')).toHaveValue('ema_200');await expect(control(page,'Condition 1 left timeframe')).toHaveValue('h4');await expect(control(page,'Condition 1 left aggregation window')).toHaveValue('20');
});

test('saved condition summaries load once per visible visit across rule readiness, save and scan changes',async({page})=>{
 await open(page);
 await expect(page.getByRole('button',{name:'Save as new',exact:true})).toBeEnabled();
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditionsReads())).toBe(1);
 await saveCondition(page,'One summary');await setAnalysisRightConstant(page,1,'12');
 await page.getByRole('complementary',{name:'Saved conditions',exact:true}).getByRole('button',{name:'Save condition',exact:true}).click();
 await expect(page.getByText('Saved “One summary”.',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 await expect(page.getByRole('button',{name:'Cancel analysis',exact:true})).toBeVisible();await complete(page,[result(0)]);
 await expect(page.getByRole('button',{name:'Apply conditions',exact:true})).toBeEnabled();
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditionsReads())).toBe(1);
 const summaries=await page.evaluate(()=>window.go!.main!.App!.GetScreenerSavedConditionSummaries());
 expect(summaries).toHaveLength(1);expect(summaries[0].analysis).toBeUndefined();
 await page.getByRole('tab',{name:'Downloader',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testSavedAnalysisConditionsReads())).toBe(3);
});

test('leaving Analysis flushes a debounced draft and a failed flush keeps the rules visible for retry',async({page})=>{
 await open(page);await page.evaluate(()=>(window as any).__testHoldAnalysisSaves());
 await setAnalysisRightConstant(page,1,'42');await page.getByRole('tab',{name:'Downloader',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisSaves().length)).toBe(1);
 await expect(page.getByRole('tab',{name:'Analysis',exact:true})).toHaveAttribute('aria-selected','true');
 await page.evaluate(()=>(window as any).__testReleaseAnalysisSaves());
 await expect(page.getByRole('tab',{name:'Downloader',exact:true})).toHaveAttribute('aria-selected','true');
 expect((await page.evaluate(()=>(window as any).__testAnalysisView())).conditions[0].right.value).toBe(42);
 await page.getByRole('tab',{name:'Analysis',exact:true}).click();await page.evaluate(()=>(window as any).__testAnalysisErrors({save:'disk full'}));
 await setAnalysisRightConstant(page,1,'43');await page.getByRole('tab',{name:'Enrichment',exact:true}).click();
 await expect(page.getByRole('alert')).toContainText('Could not save before leaving Analysis');
 await expect(page.getByRole('tab',{name:'Analysis',exact:true})).toHaveAttribute('aria-selected','true');await expect(control(page,'Condition 1 right constant')).toHaveValue('43');
 await page.evaluate(()=>(window as any).__testAnalysisErrors({}));await page.getByRole('tab',{name:'Enrichment',exact:true}).click();
 await expect(page.getByRole('tab',{name:'Enrichment',exact:true})).toHaveAttribute('aria-selected','true');
 expect((await page.evaluate(()=>(window as any).__testAnalysisView())).conditions[0].right.value).toBe(43);
});

test('matching assets show exact counts/errors and chart navigation traverses every occurrence with cleanup',async({page})=>{
 await open(page,[file(0),file(1,'btcusd','h4'),file(2,'ethusd')]);
 await complete(page,[result(0),result(1,'btcusd',3,'h4'),{...result(2,'ethusd',0),status:'failed',error:'Missing field ema_200 in this file'}]);
 await expect(page.locator('.analysis-asset').getByText('Bitcoin vs US Dollar',{exact:true})).toBeVisible();await expect(page.getByRole('alert')).toContainText('Missing field ema_200');
 await page.getByRole('button',{name:`Inspect ${file(0).name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});await expect(dialog).toBeVisible();
 await expect(dialog.getByText('Occurrence 1 of 2',{exact:true})).toBeVisible();await expect(dialog.getByTestId('analysis-chart').locator('canvas').first()).toBeVisible();
 await expect(dialog.getByText('MACD · Histogram (12, 26, 9)',{exact:false})).toBeVisible();
 await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:2});
 await dialog.getByRole('button',{name:'Next match',exact:false}).click();await expect(dialog.getByText('Occurrence 2 of 2',{exact:true})).toBeVisible();
 await dialog.getByRole('button',{name:'Next match',exact:false}).click();await expect(dialog.getByText('Occurrence 1 of 3',{exact:true})).toBeVisible();await expect(dialog.locator('header')).toContainText('h4');
 await dialog.getByRole('button',{name:'Previous match',exact:false}).click();await expect(dialog.getByText('Occurrence 2 of 2',{exact:true})).toBeVisible();
 expect(await page.evaluate(()=>(window as any).__testAnalysisChartRequests())).toEqual(expect.arrayContaining([{resultID:'result-0',occurrence:0,before:120,after:80},{resultID:'result-0',occurrence:1,before:120,after:80},{resultID:'result-1',occurrence:0,before:120,after:80}]));
 await page.keyboard.press('Escape');await expect(dialog).toHaveCount(0);await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
 await expect.poll(()=>page.evaluate(()=>(window as any).__testLeases())).toBe(0);
});

test('match navigation crosses paginated zero-match files rather than truncating the occurrence list',async({page})=>{
 await open(page);const results=Array.from({length:51},(_,i)=>result(i,i===50?'ethusd':'btcusd',i===0||i===50?1:0));await complete(page,results);
 await page.getByRole('button',{name:`Inspect ${file(0).name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});await expect(dialog.getByTestId('analysis-chart')).toBeVisible();
 await dialog.getByRole('button',{name:'Next match',exact:false}).click();await expect(dialog.locator('header h2')).toContainText('ETHUSD');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisChartRequests().at(-1))).toMatchObject({resultID:'result-50',occurrence:0});
 await dialog.getByRole('button',{name:'Previous match',exact:false}).click();await expect(dialog.locator('header h2')).toContainText('BTCUSD');
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});

test('save errors block Apply, retries preserve the draft and hidden Analysis stops polling and chart listeners',async({page})=>{
 await open(page);await page.evaluate(()=>(window as any).__testAnalysisErrors({save:'Cannot save analysis: disk full'}));
 await setAnalysisRightConstant(page,1,'42');await expect(page.getByRole('alert')).toContainText('disk full');
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.evaluate(()=>(window as any).__testAnalysisErrors({}));await page.getByRole('button',{name:'Retry saving rules',exact:true}).click();
 await expect(page.getByRole('alert')).toHaveCount(0);await complete(page,[result(0)]);
 await page.getByRole('button',{name:`Inspect ${file(0).name} matches`,exact:true}).click();await expect.poll(()=>resources(page)).toMatchObject({charts:1});
 await page.keyboard.press('Escape');await page.getByRole('tab',{name:'Downloader',exact:true}).click();
 await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
 const reads=await page.evaluate(()=>(window as any).__testAnalysisReads());await page.waitForTimeout(1000);expect(await page.evaluate(()=>(window as any).__testAnalysisReads())).toBe(reads);
});

test('closing an in-flight chart ignores its stale response and tick timestamps are displayed honestly',async({page})=>{
 await open(page);await complete(page,[result(0),result(1,'ethusd',1,'tick')]);
 const time=Date.UTC(2024,0,5),tick:AnalysisChart={resultId:'result-1',name:file(1,'ethusd','tick').name,symbol:'ethusd',timeframe:'tick',occurrence:0,totalMatches:1,matchTime:time,matchIndex:1,startIndex:0,fields:['bidPrice','askPrice','macd_histogram_12_26_9','d1:ema_200[offset 1]'],bars:[{index:0,time,values:{bidPrice:10,askPrice:11,macd_histogram_12_26_9:0.1,'d1:ema_200[offset 1]':9}},{index:1,time,values:{bidPrice:11,askPrice:12,macd_histogram_12_26_9:0.2,'d1:ema_200[offset 1]':9}},{index:2,time:time+1000,values:{bidPrice:12,askPrice:13,macd_histogram_12_26_9:0.3,'d1:ema_200[offset 1]':9}}]};
 await page.evaluate(value=>{(window as any).__testSetAnalysisCharts({'result-1:0':value});(window as any).__testAnalysisChartDelay(1200);},tick);
 await page.getByRole('button',{name:`Inspect ${file(0).name} matches`,exact:true}).click();await page.getByRole('button',{name:'Close analysis chart',exact:true}).click();
 await page.evaluate(()=>(window as any).__testAnalysisChartDelay(0));await page.getByRole('button',{name:`Inspect ${file(1,'ethusd','tick').name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});await expect(dialog.locator('header h2')).toContainText('ETHUSD');
 await expect(dialog.getByText(/Ticks sharing an identical timestamp/)).toBeVisible();await expect(dialog.locator('.analysis-chart-fields').getByText('EMA (200) · d1 [offset 1]',{exact:false})).toBeVisible();
 await page.waitForTimeout(1300);await expect(dialog.locator('header h2')).toContainText('ETHUSD');await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:2});
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});

test('Save as new stores every row, loads from the right sidebar without applying, and survives reload',async({page})=>{
 await open(page);
 await control(page,'Condition 1 left field').selectOption('ema_200');
 await control(page,'Condition 1 left timeframe').selectOption('h4');await control(page,'Condition 1 left bars ago').fill('2');
 await control(page,'Condition 1 left aggregation').selectOption('highest');await control(page,'Condition 1 left aggregation window').fill('20');
 await control(page,'Condition 1 operator').selectOption('remainedFor');await control(page,'Condition 1 comparison').selectOption('between');
 await setAnalysisRightConstant(page,1,'30');await control(page,'Condition 1 upper constant').fill('70');await control(page,'Condition 1 bar window').fill('5');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();await control(page,'Condition 2 left field').selectOption('macd_histogram_12_26_9');await control(page,'Condition 2 operator').selectOption('crossesAbove');
 await page.getByRole('button',{name:'Save as new',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Save condition',exact:true});await expect(dialog).toBeVisible();
 await expect(control(page,'Condition name')).toBeFocused();await control(page,'Condition name').fill('  Momentum setup  ');
 await dialog.getByRole('button',{name:'Save condition',exact:true}).click();await expect(dialog).toHaveCount(0);
 const sidebar=page.getByRole('complementary',{name:'Saved conditions',exact:true});
 const saved=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions());
 expect(saved).toHaveLength(1);expect(saved[0].name).toBe('Momentum setup');
 expect(saved[0].request.conditions).toEqual([
  expect.objectContaining({operator:'remainedFor',comparison:'between',bars:5,left:expect.objectContaining({field:'ema_200',timeframe:'h4',offset:2,aggregate:'highest',window:20}),right:expect.objectContaining({value:30}),upper:expect.objectContaining({value:70})}),
  expect.objectContaining({operator:'crossesAbove',left:expect.objectContaining({field:'macd_histogram_12_26_9'})}),
 ]);
 await expect(sidebar.getByRole('button',{name:'Load condition Momentum setup',exact:true})).toContainText('2 rows');
 const layout=await sidebar.evaluate(element=>{const main=document.querySelector('.analysis-builder')!.getBoundingClientRect(),aside=element.getBoundingClientRect();return {mainRight:main.right,asideLeft:aside.left,asideRight:aside.right,viewport:innerWidth};});
 expect(layout.asideLeft).toBeGreaterThan(layout.mainRight);expect(layout.asideRight).toBeLessThanOrEqual(layout.viewport);
 await page.getByRole('button',{name:'Remove condition 2',exact:true}).click();await control(page,'Condition 1 operator').selectOption('below');
 await sidebar.getByRole('button',{name:'Load condition Momentum setup',exact:true}).click();
 await expect(control(page,'Condition 2 operator')).toHaveValue('crossesAbove');await expect(control(page,'Condition 1 comparison')).toHaveValue('between');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(saved[0].request);
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.getByRole('button',{name:'Remove condition 2',exact:true}).click();await control(page,'Condition 1 operator').selectOption('above');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions.length)).toBe(1);
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await page.getByRole('button',{name:'Load condition Momentum setup',exact:true}).click();
 await expect(control(page,'Condition 1 left bars ago')).toHaveValue('2');await expect(control(page,'Condition 2 operator')).toHaveValue('crossesAbove');
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toEqual(saved[0].request);
});

test('saved-condition names and failures preserve previous entries and the current draft',async({page})=>{
 await open(page);const sidebar=page.getByRole('complementary',{name:'Saved conditions',exact:true});
 await page.getByRole('button',{name:'Save as new',exact:true}).click();const dialog=page.getByRole('dialog',{name:'Save condition',exact:true});
 await control(page,'Condition name').fill('   ');await expect(dialog.getByRole('button',{name:'Save condition',exact:true})).toBeDisabled();
 await control(page,'Condition name').fill('First');await dialog.getByRole('button',{name:'Save condition',exact:true}).click();
 await page.getByRole('button',{name:'Save as new',exact:true}).click();await control(page,'Condition name').fill('first');await dialog.getByRole('button',{name:'Save condition',exact:true}).click();
 await expect(dialog.getByRole('alert')).toContainText('already exists');expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions().length)).toBe(1);
 await page.evaluate(()=>(window as any).__testAnalysisErrors({savedWrite:'Cannot save named condition: disk full'}));
 await control(page,'Condition name').fill('Second');await dialog.getByRole('button',{name:'Save condition',exact:true}).click();await expect(dialog.getByRole('alert')).toContainText('disk full');
 await page.evaluate(()=>(window as any).__testAnalysisErrors({}));await dialog.getByRole('button',{name:'Save condition',exact:true}).click();await expect(dialog).toHaveCount(0);
 await expect(sidebar.getByRole('button',{name:'Load condition First',exact:true})).toBeVisible();await expect(sidebar.getByRole('button',{name:'Load condition Second',exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Save as new',exact:true}).click();await control(page,'Condition name').fill('Cancelled');await page.keyboard.press('Escape');await expect(dialog).toHaveCount(0);
 await expect(page.getByRole('button',{name:'Save as new',exact:true})).toBeFocused();expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions().length)).toBe(2);
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
});

test('saved-condition list errors can retry while ordinary Analysis remains available at 1100px',async({page})=>{
 await page.setViewportSize({width:1100,height:900});await openTestApp(page);
 await page.evaluate(files=>{(window as any).__testSetEnrichmentFiles(files);(window as any).__testAnalysisErrors({savedList:'Saved conditions use an unsupported version; original state preserved'});},[file(0)]);
 await page.getByRole('tab',{name:'Screener',exact:true}).click();
 const sidebar=page.getByRole('complementary',{name:'Saved conditions',exact:true});
 await expect(sidebar.getByRole('alert')).toContainText('original state preserved');await expect(page.getByRole('button',{name:'Save as new',exact:true})).toBeDisabled();
 await expect(page.getByRole('button',{name:'Apply conditions',exact:true})).toBeEnabled();
 await page.evaluate(()=>(window as any).__testAnalysisErrors({}));await sidebar.getByRole('button',{name:'Retry saved conditions',exact:true}).click();
 await expect(page.getByRole('button',{name:'Save as new',exact:true})).toBeEnabled();
 const geometry=await sidebar.evaluate(element=>({left:element.getBoundingClientRect().left,right:element.getBoundingClientRect().right,mainRight:document.querySelector('.analysis-builder')!.getBoundingClientRect().right,width:innerWidth}));
 expect(geometry.left).toBeGreaterThan(geometry.mainRight);expect(geometry.right).toBeLessThanOrEqual(geometry.width);
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();await expect(sidebar.getByRole('button',{name:'Save as new',exact:true})).toBeDisabled();
});

test('normal close waits for an in-flight named condition save',async({page})=>{
 await open(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,original=api.SaveScreenerAnalysisCondition;
  api.SaveScreenerAnalysisCondition=(name,request)=>new Promise(resolve=>{(window as any).__releaseNamedSave=async()=>resolve(await original(name,request));});
 });
 await page.getByRole('button',{name:'Save as new',exact:true}).click();await control(page,'Condition name').fill('Pending close');
 await page.getByRole('dialog',{name:'Save condition',exact:true}).getByRole('button',{name:'Save condition',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseNamedSave)).toBe('function');
 await page.evaluate(()=>(window as any).__testEmit('prepare-close',{token:'named-condition-save'}));
 expect(await page.evaluate(()=>(window as any).__testCloseConfirmation())).toBeNull();
 await expect(page.getByRole('button',{name:'Saving…',exact:true})).toBeDisabled();
 await page.evaluate(()=>(window as any).__releaseNamedSave());
 await expect.poll(()=>page.evaluate(()=>(window as any).__testCloseConfirmation())).toEqual({token:'named-condition-save',discard:false});
 expect((await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).map((item:any)=>item.name)).toEqual(['Pending close']);
});

test('a delayed saved list cannot erase a newly saved condition',async({page})=>{
 await open(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,original=api.GetScreenerSavedConditionSummaries;
  api.GetScreenerSavedConditionSummaries=async()=>{const before=await original();return new Promise(resolve=>(window as any).__releaseSavedList=()=>resolve(before));};
 });
 await page.getByRole('tab',{name:'Downloader',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseSavedList)).toBe('function');
 await page.getByRole('button',{name:'Save as new',exact:true}).click();await control(page,'Condition name').fill('Keep this');
 await page.getByRole('dialog',{name:'Save condition',exact:true}).getByRole('button',{name:'Save condition',exact:true}).click();
 await expect(page.getByRole('button',{name:'Load condition Keep this',exact:true})).toBeVisible();
 await page.evaluate(()=>(window as any).__releaseSavedList());await page.waitForTimeout(100);
 await expect(page.getByRole('button',{name:'Load condition Keep this',exact:true})).toBeVisible();
});

test('right-click Rename persists only the name, retaining identity, order, every saved row and category, and the current draft',async({page})=>{
 await open(page,[file(0),file(1,'eurusd')]);
 const scope=page.getByRole('group',{name:'Asset categories to scan',exact:true});
 await scope.getByRole('button',{name:'Deselect all scan categories',exact:true}).click();
 await scope.getByRole('checkbox',{name:'Scan Forex',exact:true}).check();
 await control(page,'Condition 1 left field').selectOption('macd_histogram_12_26_9');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();
 await control(page,'Condition 2 operator').selectOption('crossesAbove');
 await control(page,'Condition 2 right type').selectOption('field');await control(page,'Condition 2 right field').selectOption('ema_200');
 await control(page,'Condition 2 right timeframe').selectOption('d1');await control(page,'Condition 2 right bars ago').fill('1');
 await saveCondition(page,'Original');await saveCondition(page,'Keep second');
 const before=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions());
 await setAnalysisRightConstant(page,1,'99');await scope.getByRole('button',{name:'Select all scan categories',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions[0].right.value)).toBe(99);
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().categories)).toBeNull();
 const draft=await page.evaluate(()=>(window as any).__testAnalysisView());
 const dialog=await openRename(page,'Original');
 await expect(control(page,'Condition name')).toHaveValue('Original');await expect(control(page,'Condition name')).toBeFocused();
 expect(await control(page,'Condition name').evaluate((input:HTMLInputElement)=>[input.selectionStart,input.selectionEnd])).toEqual([0,'Original'.length]);
 await control(page,'Condition name').fill('  Renamed setup  ');await dialog.getByRole('button',{name:'Rename',exact:true}).click();
 await expect(dialog).toHaveCount(0);
 const renamed=page.getByRole('button',{name:'Load condition Renamed setup',exact:true});await expect(renamed).toBeFocused();
 await expect(page.locator('.analysis-saved-list strong')).toHaveText(['Renamed setup','Keep second']);
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual([{...before[0],name:'Renamed setup'},before[1]]);
 expect(await page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(draft);
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await expect(page.locator('.analysis-saved-list strong')).toHaveText(['Renamed setup','Keep second']);
 await expect(control(page,'Condition 1 right constant')).toHaveValue('99');
 await renamed.click();await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(before[0].request);
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toEqual(before[0].request);
});

test('saved-condition Rename supports menu navigation, selected text, a trapped dialog and cancellation without mutations',async({page})=>{
 await open(page);await saveCondition(page,'Original');
 const before=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions());
 const saved=page.getByRole('button',{name:'Load condition Original',exact:true}),menu=page.getByRole('menu',{name:'Saved condition Original',exact:true});
 await saved.focus();await page.keyboard.press('Shift+F10');
 const rename=menu.getByRole('menuitem',{name:'Rename',exact:true}),remove=menu.getByRole('menuitem',{name:'Delete',exact:true});
 await expect(rename).toBeFocused();await page.keyboard.press('ArrowDown');await expect(remove).toBeFocused();
 await page.keyboard.press('ArrowDown');await expect(rename).toBeFocused();await page.keyboard.press('ArrowUp');await expect(remove).toBeFocused();
 await page.keyboard.press('Home');await expect(rename).toBeFocused();await page.keyboard.press('End');await expect(remove).toBeFocused();
 await page.keyboard.press('ArrowUp');await page.keyboard.press('Enter');
 const dialog=page.getByRole('dialog',{name:'Rename condition',exact:true});await expect(dialog).toBeVisible();await expect(menu).toHaveCount(0);
 await expect(control(page,'Condition name')).toBeFocused();await page.keyboard.type('Cancelled');await expect(control(page,'Condition name')).toHaveValue('Cancelled');
 await page.keyboard.press('Tab');await expect(dialog.getByRole('button',{name:'Cancel',exact:true})).toBeFocused();
 await page.keyboard.press('Tab');await expect(dialog.getByRole('button',{name:'Rename',exact:true})).toBeFocused();
 await page.keyboard.press('Tab');await expect(dialog.getByRole('button',{name:'Close rename condition',exact:true})).toBeFocused();
 await page.keyboard.press('Shift+Tab');await expect(dialog.getByRole('button',{name:'Rename',exact:true})).toBeFocused();
 await page.keyboard.press('Escape');await expect(dialog).toHaveCount(0);await expect(saved).toBeFocused();
 await openRename(page,'Original');await control(page,'Condition name').fill('Also cancelled');await dialog.getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(saved).toBeFocused();expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual(before);
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
});

test('Rename duplicate, invalid-name and storage errors stay inline, preserve entries and draft, and allow retry',async({page})=>{
 await open(page);await saveCondition(page,'Original');await saveCondition(page,'Other');await setAnalysisRightConstant(page,1,'42');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions[0].right.value)).toBe(42);
 const before=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions()),draft=await page.evaluate(()=>(window as any).__testAnalysisView());
 const dialog=await openRename(page,'Original'),submit=dialog.getByRole('button',{name:'Rename',exact:true});
 await control(page,'Condition name').fill('   ');await expect(submit).toBeDisabled();
 await control(page,'Condition name').fill('  other  ');await submit.click();await expect(dialog.getByRole('alert')).toContainText('already exists');
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual(before);
 await control(page,'Condition name').fill('Invalid\u007f');await submit.click();await expect(dialog.getByRole('alert')).toContainText('control characters');
 await expect(control(page,'Condition name')).toHaveAttribute('aria-invalid','true');
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual(before);
 await page.evaluate(()=>(window as any).__testAnalysisErrors({savedRename:'Cannot rename named condition: disk full'}));
 await control(page,'Condition name').fill('Retry');await submit.click();await expect(dialog.getByRole('alert')).toContainText('disk full');
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual(before);
 expect(await page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(draft);
 await page.evaluate(()=>(window as any).__testAnalysisErrors({}));await control(page,'Condition name').fill('ORIGINAL');await submit.click();
 await expect(dialog).toHaveCount(0);await expect(page.getByRole('button',{name:'Load condition ORIGINAL',exact:true})).toBeVisible();
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual([{...before[0],name:'ORIGINAL'},before[1]]);
 expect(await page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(draft);
});

test('a delayed saved list cannot undo a renamed condition or reorder the list',async({page})=>{
 await open(page);await saveCondition(page,'Original');await saveCondition(page,'Keep second');
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,original=api.GetScreenerSavedConditionSummaries;
  api.GetScreenerSavedConditionSummaries=async()=>{const before=await original();return new Promise(resolve=>(window as any).__releaseSavedList=()=>resolve(before));};
 });
 await page.getByRole('tab',{name:'Downloader',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseSavedList)).toBe('function');
 const dialog=await openRename(page,'Original');await control(page,'Condition name').fill('Renamed');await dialog.getByRole('button',{name:'Rename',exact:true}).click();
 await expect(page.locator('.analysis-saved-list strong')).toHaveText(['Renamed','Keep second']);
 await page.evaluate(()=>(window as any).__releaseSavedList());await page.waitForTimeout(100);
 await expect(page.locator('.analysis-saved-list strong')).toHaveText(['Renamed','Keep second']);
});

test('normal close waits for an in-flight saved-condition rename and retains its identity',async({page})=>{
 await open(page);await saveCondition(page,'Original');
 const before=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions());
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,original=api.RenameScreenerAnalysisCondition;
  api.RenameScreenerAnalysisCondition=(id,name)=>new Promise(resolve=>{(window as any).__releaseNamedRename=async()=>resolve(await original(id,name));});
 });
 const dialog=await openRename(page,'Original');await control(page,'Condition name').fill('Pending rename');await dialog.getByRole('button',{name:'Rename',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseNamedRename)).toBe('function');
 await expect(dialog.getByRole('button',{name:'Renaming…',exact:true})).toBeDisabled();await expect(dialog.getByRole('button',{name:'Cancel',exact:true})).toBeDisabled();
 await page.keyboard.press('Tab');await expect(dialog).toBeFocused();await page.keyboard.press('Shift+Tab');await expect(dialog).toBeFocused();
 await page.keyboard.press('Escape');await expect(dialog).toBeVisible();
 await page.evaluate(()=>(window as any).__testEmit('prepare-close',{token:'named-condition-rename'}));
 expect(await page.evaluate(()=>(window as any).__testCloseConfirmation())).toBeNull();
 await page.evaluate(()=>(window as any).__releaseNamedRename());
 await expect.poll(()=>page.evaluate(()=>(window as any).__testCloseConfirmation())).toEqual({token:'named-condition-rename',discard:false});
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual([{...before[0],name:'Pending rename'}]);
});

test('a failed pending rename pauses normal close and leaves the original condition intact',async({page})=>{
 await open(page);await saveCondition(page,'Original');
 const before=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions());
 await page.evaluate(()=>{
  window.go!.main!.App!.RenameScreenerAnalysisCondition=()=>new Promise((_resolve,reject)=>{(window as any).__rejectNamedRename=()=>reject(Error('Cannot rename named condition: disk full'));});
 });
 const dialog=await openRename(page,'Original');await control(page,'Condition name').fill('Unsaved rename');await dialog.getByRole('button',{name:'Rename',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__rejectNamedRename)).toBe('function');
 await page.evaluate(()=>(window as any).__testEmit('prepare-close',{token:'failed-condition-rename'}));
 await expect(page.getByRole('button',{name:'Close without saving',exact:true})).toHaveCount(0);
 await page.evaluate(()=>(window as any).__rejectNamedRename());
 await expect(dialog.getByRole('alert')).toContainText('disk full');
 await expect(page.getByText('Close paused: Cannot rename named condition: disk full',{exact:true})).toBeVisible();
 expect(await page.evaluate(()=>(window as any).__testCloseConfirmation())).toBeNull();
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual(before);
 await expect(dialog.getByRole('button',{name:'Rename',exact:true})).toBeEnabled();
});

test('right-click Delete removes only the selected saved condition durably and preserves the draft',async({page})=>{
 await open(page);await saveCondition(page,'First');
 await setAnalysisRightConstant(page,1,'42');await saveCondition(page,'Second');
 await setAnalysisRightConstant(page,1,'99');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions[0].right.value)).toBe(99);
 const draft=await page.evaluate(()=>(window as any).__testAnalysisView());
 const first=page.getByRole('button',{name:'Load condition First',exact:true}),second=page.getByRole('button',{name:'Load condition Second',exact:true});
 await first.click({button:'right'});
 const menu=page.getByRole('menu',{name:'Saved condition First',exact:true});await expect(menu).toBeVisible();
 await expect(control(page,'Condition 1 right constant')).toHaveValue('99');
 expect(await page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(draft);
 await menu.getByRole('menuitem',{name:'Delete',exact:true}).click();
 await expect(first).toHaveCount(0);await expect(second).toBeVisible();
 expect((await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).map((item:any)=>item.name)).toEqual(['Second']);
 expect(await page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(draft);
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(first).toHaveCount(0);await expect(second).toBeVisible();await expect(control(page,'Condition 1 right constant')).toHaveValue('99');
 await second.click({button:'right'});await page.getByRole('menuitem',{name:'Delete',exact:true}).click();
 await expect(second).toHaveCount(0);await expect(page.getByText('No saved conditions yet.',{exact:true})).toBeVisible();
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(page.getByText('No saved conditions yet.',{exact:true})).toBeVisible();await expect(control(page,'Condition 1 right constant')).toHaveValue('99');
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual([]);
});

test('saved-condition Delete menu supports keyboard and dismissal, and a failed delete preserves the condition',async({page})=>{
 await open(page);await saveCondition(page,'Protected');await setAnalysisRightConstant(page,1,'42');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().conditions[0].right.value)).toBe(42);
 const draft=await page.evaluate(()=>(window as any).__testAnalysisView());
 const saved=page.getByRole('button',{name:'Load condition Protected',exact:true}),menu=page.getByRole('menu',{name:'Saved condition Protected',exact:true});
 await saved.focus();await page.keyboard.press('Shift+F10');await expect(menu).toBeVisible();
 await expect(menu.getByRole('menuitem',{name:'Rename',exact:true})).toBeFocused();
 await page.keyboard.press('ArrowDown');await expect(menu.getByRole('menuitem',{name:'Delete',exact:true})).toBeFocused();
 await page.keyboard.press('Escape');await expect(menu).toHaveCount(0);await expect(saved).toBeFocused();
 await saved.click({button:'right'});await page.getByRole('heading',{name:'Visual condition rows',exact:true}).click();await expect(menu).toHaveCount(0);
 await saved.click({button:'right'});await page.getByRole('tab',{name:'Downloader',exact:true}).click();await expect(menu).toHaveCount(0);
 await page.getByRole('tab',{name:'Analysis',exact:true}).click();await expect(menu).toHaveCount(0);
 await page.evaluate(()=>(window as any).__testAnalysisErrors({savedDelete:'Cannot delete named condition: disk full'}));
 await saved.click({button:'right'});await menu.getByRole('menuitem',{name:'Delete',exact:true}).click();
 await expect(page.getByRole('complementary',{name:'Saved conditions',exact:true}).getByRole('alert')).toContainText('disk full');
 await expect(saved).toBeVisible();await expect(saved).toBeEnabled();await expect(control(page,'Condition 1 right constant')).toHaveValue('42');
 expect((await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).map((item:any)=>item.name)).toEqual(['Protected']);
 expect(await page.evaluate(()=>(window as any).__testAnalysisView())).toEqual(draft);
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
});

test('a delayed saved list cannot resurrect a deleted condition',async({page})=>{
 await open(page);await saveCondition(page,'Delete me');await saveCondition(page,'Keep me');
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,original=api.GetScreenerSavedConditionSummaries;
  api.GetScreenerSavedConditionSummaries=async()=>{const before=await original();return new Promise(resolve=>(window as any).__releaseSavedList=()=>resolve(before));};
 });
 await page.getByRole('tab',{name:'Downloader',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseSavedList)).toBe('function');
 const removed=page.getByRole('button',{name:'Load condition Delete me',exact:true}),kept=page.getByRole('button',{name:'Load condition Keep me',exact:true});
 await removed.click({button:'right'});await page.getByRole('menuitem',{name:'Delete',exact:true}).click();
 await expect(removed).toHaveCount(0);await expect(kept).toBeVisible();
 await page.evaluate(()=>(window as any).__releaseSavedList());await page.waitForTimeout(100);
 await expect(removed).toHaveCount(0);await expect(kept).toBeVisible();
 expect((await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).map((item:any)=>item.name)).toEqual(['Keep me']);
});

test('normal close waits for an in-flight saved-condition delete',async({page})=>{
 await open(page);await saveCondition(page,'Pending deletion');
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,original=api.DeleteScreenerAnalysisCondition;
  api.DeleteScreenerAnalysisCondition=id=>new Promise(resolve=>{(window as any).__releaseNamedDelete=async()=>resolve(await original(id));});
 });
 const saved=page.getByRole('button',{name:'Load condition Pending deletion',exact:true});
 await saved.click({button:'right'});await page.getByRole('menuitem',{name:'Delete',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof(window as any).__releaseNamedDelete)).toBe('function');await expect(saved).toBeDisabled();
 await page.evaluate(()=>(window as any).__testEmit('prepare-close',{token:'named-condition-delete'}));
 expect(await page.evaluate(()=>(window as any).__testCloseConfirmation())).toBeNull();
 await page.evaluate(()=>(window as any).__releaseNamedDelete());
 await expect.poll(()=>page.evaluate(()=>(window as any).__testCloseConfirmation())).toEqual({token:'named-condition-delete',discard:false});
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions())).toEqual([]);
});

test('scan categories default to all, survive row edits and reload, and are included in saved conditions',async({page})=>{
 await open(page,[file(0),file(1,'eurusd'),file(2,'xauusd')]);
 const scope=page.getByRole('group',{name:'Asset categories to scan',exact:true});
 await expect(scope.getByRole('checkbox')).toHaveCount(3);
 for(const category of ['Forex','Cryptocurrencies','Commodities'])await expect(scope.getByRole('checkbox',{name:`Scan ${category}`,exact:true})).toBeChecked();
 await scope.getByRole('button',{name:'Deselect all scan categories',exact:true}).click();
 await expect(page.getByRole('button',{name:'Apply conditions',exact:true})).toBeDisabled();
 await expect(page.getByText('Select at least one asset category before scanning.',{exact:true})).toBeVisible();
 await scope.getByRole('checkbox',{name:'Scan Forex',exact:true}).check();
 await setAnalysisRightConstant(page,1,'12');
 await page.getByRole('button',{name:'Add condition',exact:false}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().categories)).toEqual(['Forex']);
 await page.getByRole('button',{name:'Save as new',exact:true}).click();
 await control(page,'Condition name').fill('Forex only');
 await page.getByRole('dialog',{name:'Save condition',exact:true}).getByRole('button',{name:'Save condition',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testSavedAnalysisConditions()[0]?.request.categories)).toEqual(['Forex']);
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await expect(scope.getByRole('checkbox',{name:'Scan Forex',exact:true})).toBeChecked();
 await expect(scope.getByRole('checkbox',{name:'Scan Cryptocurrencies',exact:true})).not.toBeChecked();
 await scope.getByRole('button',{name:'Select all scan categories',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().categories)).toBeNull();
 await page.getByRole('button',{name:'Load condition Forex only',exact:true}).click();
 await expect(scope.getByRole('checkbox',{name:'Scan Cryptocurrencies',exact:true})).not.toBeChecked();
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisRequest().categories)).toEqual(['Forex']);
 await expect(page.locator('.analysis-scan-status')).toContainText('0 / 1 files');
});

test('Analysis data period persists with categories and saved conditions, and limits the submitted scan',async({page})=>{
 await open(page,[file(0),file(1,'btcusd','h1'),file(2,'ethusd','h4'),file(3,'eurusd')]);
 const period=control(page,'Analysis period of data'),apply=page.getByRole('button',{name:'Apply conditions',exact:true});
 await expect(period).toHaveValue('all');await expect(period.locator('option')).toHaveText(['All periods','w1 · Weekly','d1 · Daily','h1 · Hourly']);
 await expect(page.locator('.analysis-apply-row')).toContainText('4 of 4 files');
 await period.selectOption('h1');await expect(page.locator('.analysis-apply-row')).toContainText('1 of 4 files');
 await period.selectOption('d1');await control(page,'Scan Forex').uncheck();
 await expect(page.locator('.analysis-apply-row')).toContainText('1 of 4 files');
 await setAnalysisRightConstant(page,1,'12');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().period)).toBe('d1');
 await saveCondition(page,'Daily crypto');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testSavedAnalysisConditions()[0]?.request.period)).toBe('d1');
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await expect(period).toHaveValue('d1');await expect(control(page,'Scan Forex')).not.toBeChecked();
 await period.selectOption('all');await expect(page.locator('.analysis-apply-row')).toContainText('3 of 4 files');
 await page.getByRole('button',{name:'Load condition Daily crypto',exact:true}).click();
 await expect(period).toHaveValue('d1');await expect(control(page,'Condition 1 right constant')).toHaveValue('12');
 await apply.click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisRequest().period)).toBe('d1');
 await expect(page.locator('.analysis-scan-status')).toContainText('0 / 1 files');await expect(period).toBeDisabled();
});

test('Analysis disables a period with no downloaded data and can return to all periods',async({page})=>{
 await open(page,[file(0)]);
 const period=control(page,'Analysis period of data'),apply=page.getByRole('button',{name:'Apply conditions',exact:true});
 await period.selectOption('h1');await expect(apply).toBeDisabled();await expect(page.locator('.analysis-apply-row')).toContainText('0 of 1 files');
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await period.selectOption('all');await expect(apply).toBeEnabled();await apply.click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisRequest().period)).toBe('all');await expect(page.locator('.analysis-scan-status')).toContainText('0 / 1 files');
});

test('Matching assets filters before ten-record pagination and match navigation keeps the category scope',async({page})=>{
 await open(page);const results=Array.from({length:25},(_,index)=>result(index,index%2?'xauusd':'btcusd',index?1:0));
 await complete(page,results);
 const section=page.getByRole('region',{name:'Analysis results',exact:true}),nav=page.getByRole('navigation',{name:'Analysis file pages',exact:true});
 await expect(section.locator('.analysis-file-match')).toHaveCount(10);await expect(nav).toContainText('Files 1–10 of 24');
 await nav.getByRole('button',{name:'Next files',exact:true}).click();await expect(nav).toContainText('Files 11–20 of 24');
 await control(page,'Result asset category').selectOption('Commodities');
 await expect(nav).toContainText('Files 1–10 of 12');await expect(section.locator('.analysis-file-match')).toHaveCount(10);
 await expect(section.locator('.analysis-asset')).toHaveCount(1);await expect(section.locator('.analysis-asset')).toContainText('Gold vs US Dollar');
 await nav.getByRole('button',{name:'Next files',exact:true}).click();await expect(nav).toContainText('Files 11–12 of 12');
 await expect(section.locator('.analysis-file-match')).toHaveCount(2);
 await page.getByRole('button',{name:`Inspect ${file(21,'xauusd').name} matches`,exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});
 await expect(dialog.getByTestId('analysis-chart')).toBeVisible();await dialog.getByRole('button',{name:'Previous match',exact:false}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisChartRequests().at(-1))).toMatchObject({resultID:'result-19',occurrence:0});
 await page.keyboard.press('Escape');
 await control(page,'Result asset category').selectOption('Cryptocurrencies');await expect(nav).toContainText('Files 1–10 of 12');
 await expect(page.getByRole('checkbox',{name:'Show files without matches',exact:true})).toHaveCount(0);
 await expect(section.getByRole('button',{name:`Inspect ${file(0).name} matches`,exact:true})).toHaveCount(0);
 await expect(nav).toContainText('Files 1–10 of 12');
 await control(page,'Result asset category').selectOption('Forex');await expect(nav).toHaveCount(0);
 await expect(section.getByText('No matching files in this asset category.',{exact:true})).toBeVisible();
});

test('asset headings use full catalog descriptions instead of aggregate-match boilerplate',async({page})=>{
 const description='ARK Artificial Intelligence & Robotics UCITS ETF';
 await open(page,[{...file(0,'arkiususd'),description,category:'ETFs'}]);
 await complete(page,[{...result(0,'arkiususd',224),description,category:'ETFs'}]);
 const heading=page.locator('.analysis-asset');await expect(heading).toContainText('ARKIUSUSD');await expect(heading).toContainText(description);
 await expect(heading).not.toContainText('total matches');await expect(page.getByRole('button',{name:/Inspect arkiususd/})).toContainText('224');
 await expect(control(page,'Result asset category').locator('option[value="ETFs"]')).toHaveCount(1);
});

test('Simulate trade validates fields and duration, saves only valid duration edits, and can be removed',async({page})=>{
 await open(page);
 const add=page.getByRole('button',{name:'Simulate trade',exact:true}),apply=page.getByRole('button',{name:'Apply conditions',exact:true}),save=page.getByRole('button',{name:'Save as new',exact:true});
 const positions=await page.locator('.analysis-add-actions button').evaluateAll(buttons=>buttons.map(button=>button.getBoundingClientRect().top));expect(Math.abs(positions[0]-positions[1])).toBeLessThan(2);
 await add.click();await expect(add).toBeDisabled();await expect(add).toHaveAttribute('aria-expanded','true');
 await expect(control(page,'Stop Loss field')).toHaveValue('');await expect(control(page,'Take profit field')).toHaveValue('');await expect(control(page,'Trade duration in bars')).toHaveValue('20');
 await expect(apply).toBeDisabled();await expect(save).toBeDisabled();await expect(page.getByText('Choose a Stop Loss field and a Take profit field or SL multiple to simulate trades.',{exact:true})).toBeVisible();
 await control(page,'Stop Loss field').selectOption('low');await expect(apply).toBeDisabled();
 await control(page,'Take profit field').selectOption('field:ema_200');await expect(apply).toBeEnabled();await expect(save).toBeEnabled();
 await expect(control(page,'Take profit field').locator('optgroup[label="EMA"] option')).toHaveText(['EMA (200)']);
 for(const invalid of ['', '0','-1','1.5','10001']){
  await control(page,'Trade duration in bars').fill(invalid);await expect(apply).toBeDisabled();await expect(save).toBeDisabled();
  await expect(page.getByText('Trade duration must be a whole number from 1 to 10,000 bars.',{exact:true})).toBeVisible();
  await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation?.duration)).toBe(20);
 }
 await control(page,'Trade duration in bars').fill('5');await expect(apply).toBeEnabled();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation)).toEqual({stopLoss:'low',takeProfit:'ema_200',duration:5});
 await page.getByRole('button',{name:'Remove simulation',exact:true}).click();await expect(control(page,'Stop Loss field')).toHaveCount(0);await expect(add).toBeEnabled();await expect(apply).toBeEnabled();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation)).toBeNull();
 await apply.click();expect((await page.evaluate(()=>(window as any).__testAnalysisRequest())).tradeSimulation).toBeNull();
});

test('simulation persists through restart, named save, rename and load without applying it',async({page})=>{
 await open(page);await page.getByRole('button',{name:'Simulate trade',exact:true}).click();
 await control(page,'Stop Loss field').selectOption('low');await control(page,'Take profit field').selectOption('field:ema_200');await control(page,'Trade duration in bars').fill('12');
 await saveCondition(page,'Long setup');
 const saved=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions()[0]);expect(saved.request.tradeSimulation).toEqual({stopLoss:'low',takeProfit:'ema_200',duration:12});
 const dialog=await openRename(page,'Long setup');await control(page,'Condition name').fill('Saved trade');await dialog.getByRole('button',{name:'Rename',exact:true}).click();await expect(dialog).toHaveCount(0);
 expect(await page.evaluate(()=>(window as any).__testSavedAnalysisConditions()[0])).toEqual({...saved,name:'Saved trade'});
 await page.evaluate(files=>(window as any).__testSetEnrichmentFiles(files),[{...file(0),fields:['timestamp','open','high','low','close']}]);
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await expect(control(page,'Stop Loss field')).toHaveValue('low');await expect(control(page,'Take profit field')).toHaveValue('field:ema_200');await expect(control(page,'Trade duration in bars')).toHaveValue('12');
 await expect(control(page,'Take profit field').locator('option:checked')).toContainText('not in current files');
 await page.getByRole('button',{name:'Remove simulation',exact:true}).click();await expect(control(page,'Stop Loss field')).toHaveCount(0);
 await page.getByRole('button',{name:'Load condition Saved trade',exact:true}).click();await expect(control(page,'Trade duration in bars')).toHaveValue('12');
 expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await page.evaluate(files=>(window as any).__testSetEnrichmentFiles(files),[file(0)]);await page.getByRole('button',{name:'Refresh fields',exact:true}).click();
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect((await page.evaluate(()=>(window as any).__testAnalysisRequest())).tradeSimulation).toEqual(saved.request.tradeSimulation);
 await expect(control(page,'Trade duration in bars')).toBeDisabled();await expect(page.getByRole('button',{name:'Remove simulation',exact:true})).toBeDisabled();
});

test('simulation outcomes use all matches and the applied snapshot, with zero and unavailable cases explicit',async({page})=>{
 await open(page);
 await complete(page,[result(0)]);await expect(page.getByRole('columnheader',{name:'Profitable, %',exact:true})).toHaveCount(0);
 await page.getByRole('button',{name:'Simulate trade',exact:true}).click();await control(page,'Stop Loss field').selectOption('low');await control(page,'Take profit field').selectOption('field:high');await control(page,'Trade duration in bars').fill('5');
 await expect(page.getByRole('columnheader',{name:'Profitable, %',exact:true})).toHaveCount(0);
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 await page.evaluate(value=>(window as any).__testSetAnalysisInfo({phase:'scanning',results:[value]}),{...result(0,'btcusd',7),status:'running'});
 await expect(page.getByRole('row',{name:'BTCUSD d1 · 7 matches',exact:true}).locator('.analysis-profit>strong')).toHaveText('Pending');
 const counts={takeProfitHits:2,stopLossHits:1,expired:1,insufficientData:1,invalidLevels:1,unavailable:1,profitablePercent:200/7};
 await page.evaluate(value=>(window as any).__testSetAnalysisInfo({results:[value]}),{...result(0,'btcusd',7),status:'running',simulation:counts});
 await expect(page.getByRole('row',{name:'BTCUSD d1 · 7 matches',exact:true}).locator('.analysis-profit')).toContainText('In progress');
 await complete(page,[{...result(0,'btcusd',7),simulation:counts},{...result(1,'ethusd',2),simulation:{...counts,takeProfitHits:0,stopLossHits:2,expired:0,insufficientData:0,invalidLevels:0,unavailable:0,profitablePercent:0}},{...result(2,'xauusd',2,'tick'),simulation:{...counts,takeProfitHits:0,stopLossHits:0,expired:0,insufficientData:0,invalidLevels:0,unavailable:2,profitablePercent:0,reason:'Trade simulation requires OHLC bars; tick data is unsupported.'}},{...result(3,'eurusd',0),status:'failed',error:'Unreadable CSV'}]);
 await expect(page.getByRole('columnheader',{name:'Profitable, %',exact:true})).toBeVisible();
 const first=page.getByRole('row',{name:'BTCUSD d1 · 7 matches',exact:true}),zero=page.getByRole('row',{name:'ETHUSD d1 · 2 matches',exact:true}),unavailable=page.getByRole('row',{name:'XAUUSD tick · 2 matches',exact:true});
 await expect(first.locator('.analysis-profit>strong')).toHaveText('28.57%');await expect(first.locator('summary')).toHaveText('2 / 7 hit TP');
 await first.locator('summary').click();await expect(first.locator('details')).toContainText('1 hit SL');await expect(first.locator('details')).toContainText('1 expired');await expect(first.locator('details')).toContainText('1 insufficient future data');await expect(first.locator('details')).toContainText('1 invalid levels');await expect(first.locator('details')).toContainText('1 unavailable');
 await expect(page.getByRole('dialog',{name:'Analysis match chart',exact:true})).toHaveCount(0);
 await expect(zero.locator('.analysis-profit>strong')).toHaveText('0%');await expect(unavailable.locator('.analysis-profit>strong')).toHaveText('Unavailable');
 await unavailable.locator('summary').click();await expect(unavailable.locator('details')).toContainText('tick data is unsupported');
 await expect(page.getByRole('row',{name:'EURUSD d1 · 0 matches',exact:true}).locator('.analysis-profit')).toContainText('No matching bars');
 await control(page,'Take profit field').selectOption('field:ema_200');await control(page,'Trade duration in bars').fill('8');
 await expect(page.locator('.analysis-simulation-summary')).toContainText('TP: high · 5 bars');
 await page.getByRole('button',{name:'Remove simulation',exact:true}).click();await expect(page.getByRole('columnheader',{name:'Profitable, %',exact:true})).toBeVisible();
 await expect(page.locator('.analysis-simulation-summary')).toContainText('TP: high · 5 bars');
 await control(page,'Result asset category').selectOption('Cryptocurrencies');await expect(first).toBeVisible();await expect(unavailable).toHaveCount(0);
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 await complete(page,[result(0)]);await expect(page.getByRole('columnheader',{name:'Profitable, %',exact:true})).toHaveCount(0);await expect(page.locator('.analysis-simulation-summary')).toHaveCount(0);
});

test('normal close flushes the latest complete simulation while an invalid duration stays local',async({page})=>{
 await open(page);await page.evaluate(()=>(window as any).__testHoldAnalysisSaves());
 await page.getByRole('button',{name:'Simulate trade',exact:true}).click();await control(page,'Stop Loss field').selectOption('low');await control(page,'Take profit field').selectOption('field:high');await control(page,'Trade duration in bars').fill('6');
 await control(page,'Trade duration in bars').fill('');
 await page.evaluate(()=>(window as any).__testEmit('prepare-close',{token:'simulation-save'}));
 expect(await page.evaluate(()=>(window as any).__testCloseConfirmation())).toBeNull();
 await page.evaluate(()=>(window as any).__testReleaseAnalysisSaves());
 await expect.poll(()=>page.evaluate(()=>(window as any).__testCloseConfirmation())).toEqual({token:'simulation-save',discard:false});
 expect((await page.evaluate(()=>(window as any).__testAnalysisView())).tradeSimulation).toEqual({stopLoss:'low',takeProfit:'high',duration:6});
});

test('SL Bars ago and risk targets validate, persist with named conditions and keep applied summaries stable',async({page})=>{
 await open(page);await page.getByRole('button',{name:'Simulate trade',exact:true}).click();
 const apply=page.getByRole('button',{name:'Apply conditions',exact:true}),save=page.getByRole('button',{name:'Save as new',exact:true}),offset=control(page,'Stop Loss bars ago'),profit=control(page,'Take profit field');
 await expect(offset).toHaveValue('0');await expect(profit.locator('optgroup[label="Stop Loss distance"] option')).toHaveText(['1xSL','2xSL','3xSL']);
 await control(page,'Stop Loss field').selectOption('low');await profit.selectOption('risk:1');await expect(apply).toBeEnabled();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation)).toMatchObject({stopLoss:'low',takeProfitMultiple:1,duration:20});
 for(const invalid of ['', '-1','0.5','10001']){
  await offset.fill(invalid);await expect(apply).toBeDisabled();await expect(save).toBeDisabled();
  await expect(page.getByText('Stop Loss Bars ago must be a whole number from 0 to 10,000.',{exact:true})).toBeVisible();
  expect((await page.evaluate(()=>(window as any).__testAnalysisView())).tradeSimulation.stopLossBarsAgo??0).toBe(0);
 }
 // Editing another valid control must not discard an invalid local number.
 await profit.selectOption('risk:3');await expect(offset).toHaveValue('10001');await expect(apply).toBeDisabled();
 await offset.fill('2');await control(page,'Trade duration in bars').fill('');await offset.fill('3');await expect(control(page,'Trade duration in bars')).toHaveValue('');await expect(apply).toBeDisabled();
 await control(page,'Trade duration in bars').fill('7');await offset.fill('2');await profit.selectOption('field:high');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation)).toMatchObject({takeProfit:'high',stopLossBarsAgo:2});
 expect((await page.evaluate(()=>(window as any).__testAnalysisView())).tradeSimulation.takeProfitMultiple).toBeUndefined();
 await profit.selectOption('risk:2');await saveCondition(page,'Risk target');
 const saved=await page.evaluate(()=>(window as any).__testSavedAnalysisConditions()[0]);
 expect(saved.request.tradeSimulation).toEqual({stopLoss:'low',stopLossBarsAgo:2,takeProfit:'',takeProfitMultiple:2,duration:7});
 const rename=await openRename(page,'Risk target');await control(page,'Condition name').fill('Earlier stop');await rename.getByRole('button',{name:'Rename',exact:true}).click();await expect(rename).toHaveCount(0);
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(offset).toHaveValue('2');await expect(profit).toHaveValue('risk:2');await expect(control(page,'Trade duration in bars')).toHaveValue('7');
 await page.getByRole('button',{name:'Remove simulation',exact:true}).click();await page.getByRole('button',{name:'Load condition Earlier stop',exact:true}).click();
 await expect(offset).toHaveValue('2');await expect(profit).toHaveValue('risk:2');expect(await page.evaluate(()=>(window as any).__testAnalysisRequest())).toBeNull();
 await apply.click();expect((await page.evaluate(()=>(window as any).__testAnalysisRequest())).tradeSimulation).toEqual(saved.request.tradeSimulation);await expect(offset).toBeDisabled();
 await complete(page,[result(0)]);await expect(offset).toBeEnabled();await expect(page.locator('.analysis-simulation-summary')).toContainText('SL: low (2 bars ago) · TP: 2xSL · 7 bars');
 await offset.fill('1');await profit.selectOption('risk:3');await expect(page.locator('.analysis-simulation-summary')).toContainText('SL: low (2 bars ago) · TP: 2xSL · 7 bars');
});

test('profitable chart matches render green dots across themes and navigation without leaking chart resources',async({page})=>{
 await open(page,[file(0)]);await complete(page,[result(0,'btcusd',3)]);
 const start=Date.UTC(2024,0,1),bars=Array.from({length:9},(_,index)=>({index,time:start+index*86400000,values:{open:100+index,high:104+index,low:98+index,close:102+index}}));
 const base:AnalysisChart={resultId:'result-0',name:file(0).name,symbol:'btcusd',timeframe:'d1',occurrence:0,totalMatches:3,matchTime:bars[3].time,matchIndex:3,startIndex:0,fields:['open','high','low','close'],bars,profitableMatches:[{index:1,time:bars[1].time},{index:3,time:bars[3].time},{index:6,time:bars[6].time}]};
 await page.evaluate(charts=>(window as any).__testSetAnalysisCharts(charts),{'result-0:0':base,'result-0:1':{...base,occurrence:1,matchIndex:4,matchTime:bars[4].time,profitableMatches:[]},'result-0:2':{...base,occurrence:2,matchIndex:6,matchTime:bars[6].time,profitableMatches:[{index:6,time:bars[6].time}]}});
 const greenPixels=()=>page.getByTestId('analysis-chart').locator('canvas').evaluateAll(canvases=>canvases.reduce((count,element)=>{const canvas=element as HTMLCanvasElement,context=canvas.getContext('2d');if(!context)return count;const pixels=context.getImageData(0,0,canvas.width,canvas.height).data;for(let i=0;i<pixels.length;i+=4)if(pixels[i]===22&&pixels[i+1]===163&&pixels[i+2]===74&&pixels[i+3]===255)count++;return count;},0));
 await page.getByRole('row',{name:'BTCUSD d1 · 3 matches',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});
 await expect(dialog.getByText('Green dot: match whose simulated trade hit TP.',{exact:true})).toHaveCount(0);
 for(const theme of ['dark','light','matrix','cyberpunk','red-sands','light']){
  await page.evaluate(theme=>{document.documentElement.dataset.theme=theme;},theme);
  await expect.poll(greenPixels).toBeGreaterThan(15);await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:2});
 }
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();await expect(dialog.getByText('Occurrence 2 of 3',{exact:true})).toBeVisible();
 await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);await expect.poll(greenPixels).toBe(0);await expect.poll(()=>resources(page)).toEqual({charts:1,observers:2,listeners:2});
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();await expect(dialog.getByText('Occurrence 3 of 3',{exact:true})).toBeVisible();await expect.poll(greenPixels).toBeGreaterThan(15);
 await dialog.getByRole('button',{name:'← Previous match',exact:true}).click();await expect(dialog.getByText('Occurrence 2 of 3',{exact:true})).toBeVisible();await expect.poll(greenPixels).toBe(0);
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});

test('Match Inspection distinguishes Long and Short stop outcomes from TP and retains off-window execution bars',async({page})=>{
 await open(page,[file(0)]);await complete(page,[result(0,'btcusd',4)]);
 const day=86400000,start=Date.UTC(2025,0,1),bars=Array.from({length:9},(_,index)=>({index,time:start+index*day,values:{open:100,high:105,low:95,close:101}}));
 const base:AnalysisChart={resultId:'result-0',name:file(0).name,symbol:'btcusd',timeframe:'d1',occurrence:0,totalMatches:4,matchTime:bars[7].time,matchIndex:7,startIndex:0,fields:['open','high','low','close'],bars,trade:{entry:100,stopLoss:90,takeProfit:110},tradeExecution:{entryTime:start+9*day,outcome:'stopLoss',exitTime:start+30*day},profitableMatches:[]};
 await page.evaluate(charts=>(window as any).__testSetAnalysisCharts(charts),{
  'result-0:0':base,
  'result-0:1':{...base,occurrence:1,matchIndex:8,matchTime:bars[8].time,trade:{entry:100,stopLoss:110,takeProfit:90},tradeExecution:{entryTime:start+10*day,outcome:'stopLoss',exitTime:start+31*day}},
  'result-0:2':{...base,occurrence:2,tradeExecution:{entryTime:start+9*day,outcome:'takeProfit',exitTime:start+9*day},profitableMatches:[{index:7,time:bars[7].time}]},
  'result-0:3':{...base,occurrence:3,tradeExecution:undefined,trade:undefined},
 });
 await page.getByRole('row',{name:'BTCUSD d1 · 4 matches',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true}),execution=dialog.getByLabel('Selected trade timing and outcome',{exact:true});
 await expect(execution.locator('dt')).toHaveText(['Signal bar start','Entry bar start','Outcome','Exit bar start']);
 await expect(execution.locator('dd')).toHaveText(['2025-01-08 00:00:00 UTC','2025-01-10 00:00:00 UTC','Stop Loss hit','2025-01-31 00:00:00 UTC']);
 await expect(execution).not.toContainText('Take Profit hit');await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);
 await expect(dialog.getByLabel('Simulated trade prices',{exact:true})).toHaveCount(0);
 const canvas=await dialog.getByTestId('analysis-chart').locator('canvas').first().boundingBox();expect(canvas).not.toBeNull();
 await page.mouse.move(canvas!.x+canvas!.width*0.45,canvas!.y+canvas!.height*0.35);
 await expect(dialog.getByLabel('Match bar values',{exact:true}).locator('strong')).toContainText('Hovered bar:');
 await expect(execution.locator('dd')).toHaveText(['2025-01-08 00:00:00 UTC','2025-01-10 00:00:00 UTC','Stop Loss hit','2025-01-31 00:00:00 UTC']);
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();
 await expect(execution.locator('dd')).toHaveText(['2025-01-09 00:00:00 UTC','2025-01-11 00:00:00 UTC','Stop Loss hit','2025-02-01 00:00:00 UTC']);
 await expect(dialog.getByLabel('Simulated trade prices',{exact:true})).toHaveCount(0);
 await expect(execution).not.toContainText('Take Profit hit');await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();
 await expect(execution.locator('dd')).toHaveText(['2025-01-08 00:00:00 UTC','2025-01-10 00:00:00 UTC','Take Profit hit','2025-01-10 00:00:00 UTC']);
 await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();
 await expect(dialog.getByText('Occurrence 4 of 4',{exact:true})).toBeVisible();await expect(execution).toHaveCount(0);
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});

test('switching occurrences and closing a pending chart cannot restore stale trade outcomes',async({page})=>{
 await open(page,[file(0)]);await complete(page,[result(0,'btcusd',2)]);
 const start=Date.UTC(2025,0,8),bars=Array.from({length:4},(_,index)=>({index,time:start+index*86400000,values:{open:100,high:105,low:95,close:101}}));
 const base:AnalysisChart={resultId:'result-0',name:file(0).name,symbol:'btcusd',timeframe:'d1',occurrence:0,totalMatches:2,matchTime:start,matchIndex:0,startIndex:0,fields:['open','high','low','close'],bars,trade:{entry:100,stopLoss:90,takeProfit:110},tradeExecution:{entryTime:bars[1].time,outcome:'takeProfit',exitTime:bars[1].time},profitableMatches:[{index:0,time:start}]};
 await page.evaluate(charts=>(window as any).__testSetAnalysisCharts(charts),{'result-0:0':base,'result-0:1':{...base,occurrence:1,matchTime:bars[1].time,matchIndex:1}});
 const inspect=page.getByRole('row',{name:'BTCUSD d1 · 2 matches',exact:true});await inspect.click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true}),execution=dialog.getByLabel('Selected trade timing and outcome',{exact:true});
 await expect(execution).toContainText('Take Profit hit');
 await page.evaluate(()=>(window as any).__testAnalysisChartDelay(600));
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();
 await expect(execution).toHaveCount(0);await expect(dialog.getByText('Loading bars and enriched indicators around this match…',{exact:true})).toBeVisible();
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();
 await page.evaluate(chart=>{(window as any).__testAnalysisChartDelay(0);(window as any).__testSetAnalysisCharts({'result-0:0':chart});},{...base,tradeExecution:{entryTime:bars[1].time,outcome:'stopLoss',exitTime:bars[2].time},profitableMatches:[]});
 await inspect.click();await expect(execution).toContainText('Stop Loss hit');
 await page.waitForTimeout(700);await expect(execution).toContainText('Stop Loss hit');await expect(execution).not.toContainText('Take Profit hit');
 await expect(dialog.getByText('Occurrence 1 of 2',{exact:true})).toBeVisible();
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});


test('Short simulation defaults and risk targets persist in drafts and saved conditions and remain attached to results',async({page})=>{
 await open(page,[file(0)]);await page.getByRole('button',{name:'Simulate trade',exact:true}).click();
 const direction=control(page,'Trade type'),stop=control(page,'Stop Loss field'),profit=control(page,'Take profit field'),apply=page.getByRole('button',{name:'Apply conditions',exact:true});
 await expect(direction).toHaveValue('long');await expect(direction.locator('option')).toHaveText(['Long','Short']);
 await direction.selectOption('short');await expect(stop).toHaveValue('high');await expect(profit).toHaveValue('field:low');
 await expect(page.locator('.analysis-trade-simulation')).toContainText('Stop Loss must be above entry and Take profit below entry');
 await expect(page.locator('.analysis-trade-simulation')).toContainText('entry − 1, 2 or 3 × (Stop Loss − entry)');
 await control(page,'Stop Loss bars ago').fill('2');await profit.selectOption('risk:3');await control(page,'Trade duration in bars').fill('7');
 const expected={direction:'short',stopLoss:'high',stopLossBarsAgo:2,takeProfit:'',takeProfitMultiple:3,duration:7};
 await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation)).toEqual(expected);
 await saveCondition(page,'Short setup');
 expect((await page.evaluate(()=>(window as any).__testSavedAnalysisConditions()[0])).request.tradeSimulation).toEqual(expected);
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(direction).toHaveValue('short');await expect(stop).toHaveValue('high');await expect(profit).toHaveValue('risk:3');await expect(control(page,'Stop Loss bars ago')).toHaveValue('2');
 await direction.selectOption('long');await expect(stop).toHaveValue('low');await expect(profit).toHaveValue('risk:3');
 await page.getByRole('button',{name:'Load condition Short setup',exact:true}).click();await expect(direction).toHaveValue('short');
 await apply.click();expect((await page.evaluate(()=>(window as any).__testAnalysisRequest())).tradeSimulation).toEqual(expected);await expect(direction).toBeDisabled();
 await complete(page,[result(0)]);await expect(direction).toBeEnabled();
 await expect(page.locator('.analysis-simulation-summary')).toContainText('Simulated short trades · SL: high (2 bars ago) · TP: 3xSL · 7 bars');
 await direction.selectOption('long');await expect(page.locator('.analysis-simulation-summary')).toContainText('Simulated short trades');
});

test('changing trade type adapts conventional OHLC choices and retains custom indicator levels',async({page})=>{
 await open(page,[{...file(0),fields:[...fields,'sma_200']}]);await page.getByRole('button',{name:'Simulate trade',exact:true}).click();
 const direction=control(page,'Trade type'),stop=control(page,'Stop Loss field'),profit=control(page,'Take profit field');
 await stop.selectOption('low');await profit.selectOption('field:high');
 await direction.selectOption('short');await expect(stop).toHaveValue('high');await expect(profit).toHaveValue('field:low');
 await direction.selectOption('long');await expect(stop).toHaveValue('low');await expect(profit).toHaveValue('field:high');
 await stop.selectOption('ema_200');await profit.selectOption('field:sma_200');
 await direction.selectOption('short');await expect(stop).toHaveValue('ema_200');await expect(profit).toHaveValue('field:sma_200');
 await direction.selectOption('long');await expect(stop).toHaveValue('ema_200');await expect(profit).toHaveValue('field:sma_200');
});

test('legacy saved simulations without direction remain Long until explicitly changed',async({page})=>{
 await open(page,[file(0)]);
 await page.evaluate(()=>{const request=(window as any).__testAnalysisView();request.tradeSimulation={stopLoss:'low',takeProfit:'high',duration:5};(window as any).__testSetAnalysisView(request);});
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(control(page,'Trade type')).toHaveValue('long');await expect(control(page,'Stop Loss field')).toHaveValue('low');await expect(control(page,'Take profit field')).toHaveValue('field:high');
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect((await page.evaluate(()=>(window as any).__testAnalysisRequest())).tradeSimulation).toEqual({stopLoss:'low',takeProfit:'high',duration:5});
 await complete(page,[result(0)]);await expect(page.locator('.analysis-simulation-summary')).toContainText('Simulated long trades');
});

test('Take profit field names cannot collide with SL multiple choices',async({page})=>{
 await open(page,[{...file(0),fields:[...fields,'risk:1','field:risk:1']}]);await page.getByRole('button',{name:'Simulate trade',exact:true}).click();
 const profit=control(page,'Take profit field');await control(page,'Stop Loss field').selectOption('low');
 for(const field of ['risk:1','field:risk:1']){
  await profit.selectOption(`field:${field}`);await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation?.takeProfit)).toBe(field);
  expect((await page.evaluate(()=>(window as any).__testAnalysisView())).tradeSimulation.takeProfitMultiple).toBeUndefined();
 }
 await profit.selectOption('risk:1');await expect.poll(()=>page.evaluate(()=>(window as any).__testAnalysisView().tradeSimulation)).toEqual({stopLoss:'low',takeProfit:'',takeProfitMultiple:1,duration:20});
 await profit.selectOption('field:risk:1');await saveCondition(page,'Raw risk field');
 await page.reload();await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(profit).toHaveValue('field:risk:1');await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect((await page.evaluate(()=>(window as any).__testAnalysisRequest())).tradeSimulation).toEqual({stopLoss:'low',takeProfit:'risk:1',duration:20});
});

test('Match Inspection shows Long or Short, SL and TP labels and triples the fitted bar width',async({page})=>{
 await open(page,[file(0)]);await complete(page,[result(0,'btcusd',3)]);
 const start=Date.UTC(2024,0,1),bars=Array.from({length:201},(_,index)=>({index,time:start+index*86400000,values:{open:100,high:140,low:85,close:105}}));
 const base:AnalysisChart={resultId:'result-0',name:file(0).name,symbol:'btcusd',timeframe:'d1',occurrence:0,totalMatches:3,matchTime:bars[120].time,matchIndex:120,startIndex:0,fields:['open','high','low','close'],bars,direction:'long',trade:{entry:105,stopLoss:90,takeProfit:135},profitableMatches:[{index:120,time:bars[120].time}]};
 await page.evaluate(charts=>{
  (window as any).__testSetAnalysisCharts(charts);
  const original=CanvasRenderingContext2D.prototype.fillText;
  (window as any).__analysisDrawnTexts=[];
  CanvasRenderingContext2D.prototype.fillText=function(text,x,y,maxWidth){
   if(text==='Match'||/^(Entry|SL|TP) /.test(text)||/^(Long|Short) /.test(text))(window as any).__analysisDrawnTexts.push({text,y,height:this.canvas.height});
   if(maxWidth===undefined)original.call(this,text,x,y);else original.call(this,text,x,y,maxWidth);
  };
 },{'result-0:0':base,'result-0:1':{...base,occurrence:1,matchIndex:121,matchTime:bars[121].time,direction:'short',trade:{entry:100,stopLoss:110,takeProfit:80},profitableMatches:[]},'result-0:2':{...base,occurrence:2,matchIndex:122,matchTime:bars[122].time,direction:undefined,trade:undefined,profitableMatches:[]}});
 await page.getByRole('row',{name:'BTCUSD d1 · 3 matches',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true});
 const prices=dialog.getByLabel('Simulated trade prices',{exact:true});
 await expect(dialog.getByTestId('analysis-chart')).toHaveCSS('height','655px');
 expect((await dialog.boundingBox())!.height).toBeLessThanOrEqual(page.viewportSize()!.height*.94);
 await expect(prices).toHaveCount(0);await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);
 const widthRatio=()=>page.getByTestId('analysis-chart').evaluate(element=>Number((element as HTMLElement).dataset.initialBarSpacing)/Number((element as HTMLElement).dataset.fittedBarSpacing));
 await expect.poll(widthRatio).toBeCloseTo(3,5);
 await expect.poll(()=>page.evaluate(()=>{
  const texts=(window as any).__analysisDrawnTexts,lines=['Long 105','SL 90','TP 135'].map(text=>texts.findLast((item:any)=>item.text===text));
  return lines.every((line:any)=>line&&line.y<line.height)&&lines[0].y<lines[1].y&&lines[1].y<lines[2].y&&!texts.some((item:any)=>item.text==='Match'||/^Entry /.test(item.text));
 })).toBe(true);
 await page.screenshot({path:'../.tools/verification/analysis-long-entry-label.png',fullPage:true});
 const initialTheme=await page.evaluate(()=>document.documentElement.dataset.theme);
 const themeIds=THEME_OPTIONS.map(theme=>theme.id),initialIndex=themeIds.findIndex(theme=>theme===initialTheme);
 expect(initialIndex).toBeGreaterThanOrEqual(0);
 // Start with a different palette and return to the original last. Selecting
 // the current theme is a no-op, so it cannot promise another canvas draw.
 for(const theme of [...themeIds.slice(initialIndex+1),...themeIds.slice(0,initialIndex+1)]){
  expect(await page.evaluate(()=>document.documentElement.dataset.theme)).not.toBe(theme);
  await page.evaluate(theme=>{(window as any).__analysisDrawnTexts=[];document.documentElement.dataset.theme=theme;},theme);
  await expect.poll(()=>page.evaluate(()=>(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='TP 135'))).toBe(true);
 }
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();await expect(prices).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='Short 100')&&(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='SL 110')&&(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='TP 80'))).toBe(true);
 await expect.poll(widthRatio).toBeCloseTo(3,5);await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);
 await page.screenshot({path:'../.tools/verification/analysis-short-entry-label.png',fullPage:true});
 await page.evaluate(()=>(window as any).__analysisDrawnTexts=[]);
 await dialog.getByRole('button',{name:'Next match →',exact:true}).click();await expect(prices).toHaveCount(0);await expect.poll(widthRatio).toBeCloseTo(3,5);
 await expect.poll(()=>page.evaluate(()=>(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='Match'))).toBe(true);
 expect(await page.evaluate(()=>(window as any).__analysisDrawnTexts.some((item:any)=>/^(Long|Short) /.test(item.text)))).toBe(false);
 await dialog.getByRole('button',{name:'← Previous match',exact:true}).click();await expect(prices).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='Short 100')&&(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='SL 110')&&(window as any).__analysisDrawnTexts.some((item:any)=>item.text==='TP 80'))).toBe(true);
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});


test('Match Inspection opens with readable candles despite distant price overlays and lower indicator panes',async({page})=>{
 await open(page,[file(0)]);await complete(page,[result(0,'btcusd',1)]);
 await page.evaluate(()=>{document.documentElement.dataset.theme='light';});
 const start=Date.UTC(2025,0,1),bars=Array.from({length:201},(_,index)=>{
  const open=1000+Math.sin(index/5)*12,close=open+(index%2?4:-4);
  return {index,time:start+index*86400000,values:{open,high:Math.max(open,close)+5,low:Math.min(open,close)-5,close,sma_200:500+index/10,senkou_b_52:1500+index/10,kijun_26:1005,volume:20+index%7,weekday:index%7+1,macd_histogram_12_26_9:Math.sin(index/4)*5}};
 });
 const chart:AnalysisChart={resultId:'result-0',name:file(0).name,symbol:'btcusd',timeframe:'d1',occurrence:0,totalMatches:1,matchTime:bars[120].time,matchIndex:120,startIndex:0,fields:Object.keys(bars[0].values),bars,direction:'long',trade:{entry:995,stopLoss:980,takeProfit:1025},profitableMatches:[{index:120,time:bars[120].time}]};
 await page.evaluate(chart=>{
  (window as any).__testSetAnalysisCharts({'result-0:0':chart});
  const original=CanvasRenderingContext2D.prototype.fillText;(window as any).__analysisDrawnTexts=[];
  CanvasRenderingContext2D.prototype.fillText=function(text,x,y,maxWidth){
   if(text==='Match'||/^(Entry|SL|TP) /.test(text)||/^(Long|Short) /.test(text))(window as any).__analysisDrawnTexts.push({text,y,height:this.canvas.height});
   if(maxWidth===undefined)original.call(this,text,x,y);else original.call(this,text,x,y,maxWidth);
  };
 },chart);
 await page.getByRole('row',{name:'BTCUSD d1 · 1 matches',exact:true}).click();
 const dialog=page.getByRole('dialog',{name:'Analysis match chart',exact:true}),plot=dialog.getByTestId('analysis-chart');
 await expect(plot).toHaveAttribute('data-pane-count','4');
 await expect(dialog.getByLabel('Simulated trade prices',{exact:true})).toHaveCount(0);await expect(dialog.locator('.analysis-chart-legend')).toHaveCount(0);
 // Inspect the actual price-pane pixels, rather than mirroring scale options:
 // distant SMA/Ichimoku values previously squeezed all candle wicks to a few pixels.
 const candleFraction=()=>plot.locator('canvas').first().evaluate(element=>{
  const canvas=element as HTMLCanvasElement,context=canvas.getContext('2d')!,pixels=context.getImageData(0,0,canvas.width,canvas.height).data;
  let top=canvas.height,bottom=-1;
  for(let y=0;y<canvas.height;y++)for(let x=0;x<canvas.width;x++){
   const offset=(y*canvas.width+x)*4;
   if(pixels[offset+3]===255&&((pixels[offset]===21&&pixels[offset+1]===123&&pixels[offset+2]===101)||(pixels[offset]===189&&pixels[offset+1]===69&&pixels[offset+2]===84))){top=Math.min(top,y);bottom=Math.max(bottom,y);}
  }
  return bottom<top?0:(bottom-top+1)/canvas.height;
 });
 await expect.poll(candleFraction).toBeGreaterThan(0.4);
 await expect.poll(()=>page.evaluate(()=>{
  const texts=(window as any).__analysisDrawnTexts,lines=['Long 995','SL 980','TP 1,025'].map(text=>texts.findLast((item:any)=>item.text===text));
  return lines.every((line:any)=>line&&line.y<line.height)&&lines[0].y<lines[1].y&&lines[1].y<lines[2].y&&!texts.some((item:any)=>item.text==='Match'||/^Entry /.test(item.text));
 })).toBe(true);
 await page.screenshot({path:'../.tools/verification/analysis-vertical.png',fullPage:true});
 const before=await candleFraction(),canvas=await plot.locator('canvas').first().boundingBox(),host=await plot.boundingBox();expect(canvas).not.toBeNull();expect(host).not.toBeNull();
 const axisX=canvas!.x+canvas!.width+(host!.width-canvas!.width)/2;
 await page.mouse.move(axisX,canvas!.y+canvas!.height*.45);await page.mouse.down();await page.mouse.move(axisX,canvas!.y+canvas!.height*.7,{steps:12});await page.mouse.up();
 await expect.poll(async()=>Math.abs(await candleFraction()-before)).toBeGreaterThan(.03);
 await page.screenshot({path:'../.tools/verification/analysis-vertical-manual.png',fullPage:true});
 await dialog.getByRole('button',{name:'Close analysis chart',exact:true}).click();await expect.poll(()=>resources(page)).toEqual({charts:0,observers:0,listeners:0});
});
