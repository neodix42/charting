import {describe,expect,it,vi} from 'vitest';
import type {ISeriesApi} from 'lightweight-charts';
import type {AnalysisChart,AnalysisIchimokuCloud} from '../workspace/screenerAnalysis';
import {analysisCloudSegments,attachAnalysisClouds} from './analysisClouds';

const cloud:AnalysisIchimokuCloud={conversion:'tenkan_2',base:'kijun_3',spanA:'senkou_a_2_3',spanB:'senkou_b_4',midpoint:'senkou_midpoint_2_3_4'};
const bars=[0,1,2,3,4,5,6].map(index=>({index,time:(index+1)*1000,values:{[cloud.spanA]:10+index,[cloud.spanB]:20-index}}));

describe('Match inspection cloud',()=>{
 it('fills the paired evaluated values at their actual timestamps, splitting missing interior data',()=>{
  const missing=bars.map(bar=>({...bar,values:{...bar.values}}));delete missing[2].values[cloud.spanB];missing[5].values[cloud.spanA]=NaN;
  expect(analysisCloudSegments(missing,cloud)).toEqual([
   [{time:1,a:10,b:20},{time:2,a:11,b:19}],
   [{time:4,a:13,b:17},{time:5,a:14,b:16}],
  ]);
  expect(analysisCloudSegments(bars,cloud)[0].at(-1)).toEqual({time:7,a:16,b:14});
 });
 it('accepts source CSV capitalization for both line hosts and paired values',()=>{
  const upper=bars.map(bar=>({...bar,values:Object.fromEntries(Object.entries(bar.values).map(([name,value])=>[name.toUpperCase(),value]))}));
  expect(analysisCloudSegments(upper,cloud)).toEqual(analysisCloudSegments(bars,cloud));
  const host={attachPrimitive:vi.fn(),detachPrimitive:vi.fn()} as unknown as ISeriesApi<'Line'>;
  const descriptor={...cloud,spanA:cloud.spanA.toUpperCase(),spanB:cloud.spanB.toUpperCase()};
  const dispose=attachAnalysisClouds({ichimoku:[descriptor]} as AnalysisChart,upper,new Map([[cloud.spanA,host],[cloud.spanB,host]]));
  expect(host.attachPrimitive).toHaveBeenCalledOnce();dispose();expect(host.detachPrimitive).toHaveBeenCalledOnce();
 });
 it('attaches to the displayed span A, requires both boundaries and detaches every segment on cleanup',()=>{
  const a={attachPrimitive:vi.fn(),detachPrimitive:vi.fn()} as unknown as ISeriesApi<'Line'>,b={} as ISeriesApi<'Line'>;
  const chart={ichimoku:[cloud],bars} as AnalysisChart;
  const hidden=attachAnalysisClouds(chart,bars,new Map([[cloud.spanA,a]]));expect(a.attachPrimitive).not.toHaveBeenCalled();hidden();
  const dispose=attachAnalysisClouds(chart,bars,new Map([[cloud.spanA,a],[cloud.spanB,b]]));
  expect(a.attachPrimitive).toHaveBeenCalledOnce();const primitive=vi.mocked(a.attachPrimitive).mock.calls[0][0];
  dispose();expect(a.detachPrimitive).toHaveBeenCalledWith(primitive);
 });
});
