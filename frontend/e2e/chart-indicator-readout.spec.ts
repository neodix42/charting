import {test,expect,type Locator,type Page} from '@playwright/test';
import starter from '../../examples/starter-one-tab-one-chart.json' with {type:'json'};
import type {IndicatorConfig,Workspace} from '../src/types';
import {openTestApp} from './helpers/testApp';

const id=(index:number)=>`10000000-0000-4000-8000-${String(index).padStart(12,'0')}`;
const config=(index:number,type:IndicatorConfig['type'],parameters:IndicatorConfig['parameters'],extra:Partial<IndicatorConfig>={}):IndicatorConfig=>({id:id(index),type,parameters,...extra});
const indicators=[
 config(1,'sma',{period:3}),config(2,'ema',{period:3}),config(3,'low',{period:3}),config(4,'high',{period:3}),
 config(5,'ichimoku',{conversion:3,base:5,spanB:7,displacement:2},{visibility:{conversion:false,midpoint:false}}),
 config(6,'macd',{fast:3,slow:5,signal:3},{visibility:{signal:false,histogram:false}}),
 config(7,'sma',{period:2000}),
];
async function open(page:Page){
 const workspace=structuredClone(starter) as Workspace;workspace.tabs[0].charts[0].indicators=indicators;
 await page.addInitScript(workspace=>sessionStorage.setItem('cryptodesk-explicit-test-workspace',JSON.stringify(workspace)),workspace);
 await openTestApp(page);
 const chart=page.getByTestId('chart-cell');
 await expect(chart.getByLabel('OHLCV')).toContainText(/O\s+[\d,.]+.*C\s+[\d,.]+/);
 await expect(chart.locator('.ohlcv [data-indicator-id]')).not.toHaveCount(0);
 return chart;
}
const output=(chart:Locator,index:number,component='value')=>chart.locator(`.ohlcv > span[data-indicator-id="${id(index)}"][data-component="${component}"]`);
const numeric=(chart:Locator,index:number,component='value')=>output(chart,index,component).locator('b');
const value=async(locator:Locator)=>Number((await locator.textContent())!.replaceAll(',',''));
const openValue=(chart:Locator)=>chart.getByLabel('OHLCV').locator('span').filter({hasText:/^O\s/}).locator('b');

async function hoverOffset(page:Page,chart:Locator,offset:number){
 await expect.poll(async()=>{
  const point=await chart.getByTestId('chart-canvas').evaluate((element,offset)=>{
   const id=element.closest('[data-chart-id]')!.getAttribute('data-chart-id'),host=element.getBoundingClientRect();
   const geometry=(window as any).__testChartGaps().find((entry:{id:string})=>entry.id===id);
   if(!geometry)return null;
   const x=geometry.lastX+offset*geometry.barSpacing;
   return x>0&&x<Math.min(host.width,geometry.timeScaleWidth)?{x:host.x+x,y:host.y+Math.min(100,host.height*.2)}:null;
  },offset);
  if(!point)return false;
  await page.mouse.move(point.x,point.y);return true;
 }).toBe(true);
}

test('regular charts show every output at the hovered bar, including hidden components, without reconnecting',async({page},testInfo)=>{
 const errors:string[]=[];page.on('pageerror',error=>errors.push(error.message));
 const chart=await open(page),attachments=await page.evaluate(()=>(window as any).__testAttachCount());
 // The explicit feed is a linear sequence. These expectations are calculated
 // from its OHLC values, independently of the indicator implementation.
 for(const offset of [-12,-29]){
  await hoverOffset(page,chart,offset);
  await expect.poll(()=>value(openValue(chart))).toBe(60990+offset*10);
  const current=await value(openValue(chart));
  for(const [index,expected] of [[1,current],[2,current],[3,current-40],[4,current+30]])await expect.poll(()=>value(numeric(chart,index))).toBe(expected);
  for(const [component,expected] of [['conversion',current-5],['base',current-15],['spanA',current-30],['spanB',current-45],['midpoint',current-37.5],['lagging',current+30]] as const){
   await expect.poll(()=>value(numeric(chart,5,component))).toBe(expected);
  }
  await expect.poll(()=>value(numeric(chart,6,'macd'))).toBeCloseTo(10,8);
  await expect.poll(()=>value(numeric(chart,6,'signal'))).toBeCloseTo(10,8);
  await expect.poll(()=>value(numeric(chart,6,'histogram'))).toBeCloseTo(0,8);
 }
 await expect(numeric(chart,7)).toHaveText('—');
 await expect(output(chart,5,'conversion')).toContainText('3');
 await expect(output(chart,5,'spanA')).toContainText('5');
 await expect(output(chart,6,'signal')).toContainText('3');
 const order=await chart.locator('.ohlcv > span').evaluateAll(elements=>elements.map(element=>({text:element.textContent!,indicator:element.hasAttribute('data-indicator-id')})));
 expect(order.findIndex(item=>item.indicator)).toBeGreaterThan(order.findIndex(item=>/^C\s/.test(item.text)));
 const close=await chart.getByLabel('OHLCV').locator('span').filter({hasText:/^C\s/}).boundingBox(),firstIndicator=await output(chart,1).boundingBox();
 expect(firstIndicator!.x).toBeGreaterThan(close!.x+close!.width);expect(Math.abs(firstIndicator!.y-close!.y)).toBeLessThan(1);
 await page.setViewportSize({width:800,height:1000});
 await expect.poll(async()=>{const first=await openValue(chart).boundingBox(),last=await output(chart,7).boundingBox();return last!.y-first!.y;}).toBeGreaterThan(5);
 expect(await chart.getByLabel('OHLCV').evaluate(element=>element.scrollWidth<=element.clientWidth)).toBe(true);
 await chart.screenshot({path:testInfo.outputPath('regular-indicator-readout.png')});
 await page.mouse.move(0,0);await expect.poll(()=>value(openValue(chart))).toBe(60990);
 await chart.getByRole('button',{name:'Remove EMA (3)',exact:true}).click();await expect(output(chart,2)).toHaveCount(0);
 expect(await page.evaluate(()=>(window as any).__testAttachCount())).toBe(attachments);
 await page.getByRole('tab',{name:'Screener',exact:true}).click();
 await expect(page.getByTestId('chart-cell')).toHaveCount(0);
 await expect.poll(()=>page.evaluate(()=>window.__cryptodeskDiagnostics?.())).toMatchObject({chartInstances:0,consumers:0});
 expect(errors).toEqual([]);
});

test('future cloud hover keeps projected values independent from unavailable candles and resets on leave',async({page})=>{
 const chart=await open(page),attachments=await page.evaluate(()=>(window as any).__testAttachCount());
 await hoverOffset(page,chart,1);
 await expect(chart.getByLabel('OHLCV')).toContainText('awaiting public market data');
 await expect(openValue(chart)).toHaveCount(0);
 await expect.poll(()=>value(numeric(chart,5,'spanA'))).toBe(60970);
 await expect.poll(()=>value(numeric(chart,5,'spanB'))).toBe(60955);
 await expect.poll(()=>value(numeric(chart,5,'midpoint'))).toBe(60962.5);
 for(const component of ['conversion','base','lagging'])await expect(numeric(chart,5,component)).toHaveText('—');
 await expect(numeric(chart,1)).toHaveText('—');await expect(numeric(chart,6,'macd')).toHaveText('—');
 await page.mouse.move(0,0);await expect.poll(()=>value(openValue(chart))).toBe(60990);
 await expect.poll(()=>value(numeric(chart,1))).toBe(60990);
 await chart.getByRole('button',{name:'Timeframe 1d',exact:true}).click();
 await expect(chart.getByRole('button',{name:'Timeframe 1d',exact:true})).toHaveAttribute('aria-pressed','true');
 await expect.poll(()=>value(numeric(chart,1))).toBe(60990);
 expect(await page.evaluate(()=>(window as any).__testAttachCount())).toBe(attachments+1);
});
