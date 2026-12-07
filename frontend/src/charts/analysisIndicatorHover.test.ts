import {describe,expect,it} from 'vitest';
import type {IChartApi,ISeriesApi,MouseEventParams,Time} from 'lightweight-charts';
import {analysisIndicatorAtPointer,type AnalysisHoverTarget} from './analysisIndicatorHover';

const chart={timeScale:()=>({timeToCoordinate:()=>100,width:()=>300}),panes:()=>[{getHeight:()=>200},{getHeight:()=>100}]} as unknown as IChartApi;
const target=(field:string,y:number|null,pane=0,options={})=>({field,pane,series:{options:()=>({visible:true,crosshairMarkerVisible:true,crosshairMarkerRadius:4,crosshairMarkerBorderWidth:2,...options}),priceToCoordinate:()=>y} as unknown as ISeriesApi<'Line'>});
const event=(targets:AnalysisHoverTarget[],x=100,y=80,paneIndex=0)=>({time:1000,point:{x,y},paneIndex,seriesData:new Map(targets.map(({series})=>[series,{time:1000,value:42}]))} as unknown as MouseEventParams<Time>);

describe('Match Inspection indicator dot hover',()=>{
 it('selects the closest dot, rather than every series on the time line or a nearby curve hit',()=>{
  const targets=[target('ema_20',20),target('sma_50',80)];
  expect(analysisIndicatorAtPointer(chart,event(targets),targets)).toBe('sma_50');
  expect(analysisIndicatorAtPointer(chart,event(targets,100,20),targets)).toBe('ema_20');
  const away={...event(targets,120,80),hoveredSeries:targets[1].series};
  expect(analysisIndicatorAtPointer(chart,away,targets)).toBeNull();
  expect(analysisIndicatorAtPointer(chart,event(targets,100,86),targets)).toBe('sma_50');
  expect(analysisIndicatorAtPointer(chart,event(targets,100,89),targets)).toBeNull();
 });
 it('uses local coordinates only in the active pane and ignores absent or nonfinite observations',()=>{
  const targets=[target('ema_20',80),target('rsi_14',80,1)];
  expect(analysisIndicatorAtPointer(chart,event(targets,100,80,1),targets)).toBe('rsi_14');
  expect(analysisIndicatorAtPointer(chart,event(targets),targets)).toBe('ema_20');
  const missing=event(targets,100,80,1);missing.seriesData.delete(targets[1].series);
  expect(analysisIndicatorAtPointer(chart,missing,targets)).toBeNull();
  const invalid=event(targets);invalid.seriesData.set(targets[0].series,{time:invalid.time!,value:NaN});
  expect(analysisIndicatorAtPointer(chart,invalid,targets)).toBeNull();
 });
 it('never identifies hidden/disabled dots, unavailable coordinates or an off-plot pointer',()=>{
  for(const item of [target('hidden',80,0,{visible:false}),target('disabled',80,0,{crosshairMarkerVisible:false}),target('unscaled',null)])expect(analysisIndicatorAtPointer(chart,event([item]),[item])).toBeNull();
  const targets=[target('average',80)];
  for(const point of [[-1,80],[301,80],[100,-1],[100,201],[NaN,80]])expect(analysisIndicatorAtPointer(chart,event(targets,...point as [number,number]),targets)).toBeNull();
  expect(analysisIndicatorAtPointer(chart,{...event(targets),point:undefined},targets)).toBeNull();
  expect(analysisIndicatorAtPointer(chart,{...event(targets),time:undefined},targets)).toBeNull();
 });
 it('keeps coincident values to one field, preferring a native hit only within the dot',()=>{
  const targets=[target('ema_20',80),target('sma_50',80)],pointer=event(targets);
  expect(analysisIndicatorAtPointer(chart,pointer,targets)).toBe('sma_50');
  expect(analysisIndicatorAtPointer(chart,{...pointer,hoveredSeries:targets[0].series},targets)).toBe('ema_20');
 });
});
