import {expect,test,type Locator,type Page} from '@playwright/test';
import starter from '../../examples/starter-one-tab-one-chart.json' with {type:'json'};
import {intervalSeconds,type Workspace} from '../src/types';
import type {ChartGapDiagnostic} from '../src/charts/rightGap';
import {openTestApp} from './helpers/testApp';

type ChartTestWindow=Window&{
 __testChartGaps():ChartGapDiagnostic[];
 __testChartPan(id:string,position:number):void;
};

const gaps=(page:Page)=>page.evaluate(()=>(window as ChartTestWindow).__testChartGaps());
const chart=(page:Page,id:string)=>page.locator(`[data-testid="chart-cell"][data-chart-id="${id}"]`);
const readout=(cell:Locator)=>cell.getByLabel('OHLCV');

async function hoverBar(page:Page,cell:Locator,metric:ChartGapDiagnostic,offset:number){
 const box=(await cell.getByTestId('chart-canvas').boundingBox())!;
 const x=metric.lastX+offset*metric.barSpacing;
 expect(x).toBeGreaterThan(0);
 expect(x).toBeLessThan(metric.timeScaleWidth);
 await page.mouse.move(box.x+x,box.y+Math.min(120,box.height/3));
}

// Inspect the transparent plot canvas where Lightweight Charts paints the
// native cursor. A vertical stroke has painted pixels across many rows.
async function hasVerticalCrosshair(cell:Locator,metric:ChartGapDiagnostic,offset:number){
 return cell.getByTestId('chart-canvas').evaluate((host,{width,x})=>{
  const canvases=[...host.querySelectorAll('canvas')].filter(canvas=>canvas.clientWidth===width);
  const upper=canvases[1];
  if(!upper)return false;
  const scale=upper.width/width,column=Math.round(x*scale),height=Math.floor(upper.height/2);
  if(column<1||column+1>=upper.width||height<1)return false;
  const data=upper.getContext('2d')!.getImageData(column-1,0,3,height).data;
  let painted=0;
  for(let row=0;row<height;row++)if(data[row*12+3]||data[row*12+7]||data[row*12+11])painted++;
  return painted>height*.2;
 },{width:metric.timeScaleWidth,x:metric.lastX+offset*metric.barSpacing});
}

test('workspace cursor follows the shared time in visible chart windows and clears on leave',async({page})=>{
 await page.clock.setFixedTime(new Date('2026-11-08T18:45:00Z'));
 const workspace=structuredClone(starter) as Workspace,tab=workspace.tabs[0];
 const source={...tab.charts[0],timeframe:'15m' as const};
 const peer={...source,id:'00000000-0000-4000-8000-000000000101',chartType:'line' as const};
 const hourly={...source,id:'00000000-0000-4000-8000-000000000102',timeframe:'1h' as const};
 tab.grid={rows:2,columns:2,rowFractions:[.5,.5],columnFractions:[.5,.5]};
 tab.charts=[source,peer,hourly];
 await page.addInitScript(workspace=>sessionStorage.setItem('cryptodesk-explicit-test-workspace',JSON.stringify(workspace)),workspace);
 await openTestApp(page);
 await expect.poll(async()=>(await gaps(page)).filter(metric=>metric.timeScaleWidth>0&&Math.abs(metric.gapBars-10)<.01).length).toBe(3);
 const metrics=await gaps(page),sourceMetric=metrics.find(metric=>metric.id===source.id)!,peerMetric=metrics.find(metric=>metric.id===peer.id)!,hourlyMetric=metrics.find(metric=>metric.id===hourly.id)!;
 const sourceCell=chart(page,source.id),peerCell=chart(page,peer.id),hourlyCell=chart(page,hourly.id);
 const offset=-5,time=sourceMetric.latestTime+offset*intervalSeconds['15m'],hour=Math.floor(time/3600)*3600;
 const hourOffset=(hour-hourlyMetric.latestTime)/3600;
 await hoverBar(page,sourceCell,sourceMetric,offset);
 await expect(readout(sourceCell)).toHaveAttribute('data-readout-time',String(time));
 await expect(readout(peerCell)).toHaveAttribute('data-readout-time',String(time));
 await expect(readout(hourlyCell)).toHaveAttribute('data-readout-time',String(hour));
 await expect.poll(()=>hasVerticalCrosshair(peerCell,peerMetric,offset)).toBe(true);
 await expect.poll(()=>hasVerticalCrosshair(hourlyCell,hourlyMetric,hourOffset)).toBe(true);

 // Moving only the receiving viewport retracts its crosshair and returning it
 // to a matching period reapplies the same shared instant without pointer input.
 await page.evaluate(id=>(window as ChartTestWindow).__testChartPan(id,-65),peer.id);
 await expect(readout(peerCell)).toHaveAttribute('data-readout-time',String(peerMetric.latestTime));
 await expect(readout(hourlyCell)).toHaveAttribute('data-readout-time',String(hour));
 await page.evaluate(({id,position})=>(window as ChartTestWindow).__testChartPan(id,position),{id:peer.id,position:peerMetric.gapBars});
 await expect(readout(peerCell)).toHaveAttribute('data-readout-time',String(time));

 // The next physical pointer source takes ownership and leaving it clears all
 // synchronized cursors and restores each chart's usual latest-candle readout.
 await hoverBar(page,hourlyCell,hourlyMetric,0);
 await expect(readout(sourceCell)).toHaveAttribute('data-readout-time',String(hourlyMetric.latestTime));
 await expect(readout(peerCell)).toHaveAttribute('data-readout-time',String(hourlyMetric.latestTime));
 await page.mouse.move(0,0);
 for(const metric of metrics)await expect(readout(chart(page,metric.id))).toHaveAttribute('data-readout-time',String(metric.latestTime));
 await expect.poll(()=>hasVerticalCrosshair(peerCell,peerMetric,offset)).toBe(false);
});
