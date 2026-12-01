import {describe,expect,it} from 'vitest';
import type {ComparisonAsset,ComparisonCatalog,ComparisonResult} from './comparison';
import {ComparisonDailyMemory,comparisonClosedDay,comparisonMemoryKey} from './comparisonCache';

const day=86400,last=Date.UTC(2026,11,1)/1000;
const asset:ComparisonAsset={id:'BTC',symbol:'BTC',name:'Bitcoin',exchange:'hyperliquid',market:'perpetual',nativeId:'BTC',quoteAsset:'USDC'};
const catalog:ComparisonCatalog={assets:[asset],markets:[],warnings:[]};
const result=(weeks=2):ComparisonResult=>({requestId:'test',weeks,baselineTime:last-weeks*7*day,lastClosedTime:last,asOf:last+day,series:[{asset,points:Array.from({length:weeks*7+1},(_,index)=>({time:last-weeks*7*day+index*day,close:100+index,pct:index})),error:''}],warnings:[]});

describe('Comparison completed daily query memory',()=>{
 it('uses UTC completed-day freshness rather than a minute timer',()=>{
  expect(comparisonClosedDay(Date.UTC(2026,11,2,0,0))).toBe(last);
  expect(comparisonClosedDay(Date.UTC(2026,11,2,23,59))).toBe(last);
  expect(comparisonClosedDay(Date.UTC(2026,11,3,0,0))).toBe(last+day);
 });
 it('keys configured order, windows, layout and exact resolved feed identity',()=>{
  const view={weeks:4,assets:['BTC','ETH']},key=comparisonMemoryKey(view,'overview',last,catalog);
  expect(comparisonMemoryKey({...view,assets:['ETH','BTC']},'overview',last,catalog)).not.toBe(key);
  expect(comparisonMemoryKey({...view,weeks:8},'overview',last,catalog)).not.toBe(key);
  expect(comparisonMemoryKey(view,'single',last,catalog)).not.toBe(key);
  expect(comparisonMemoryKey(view,'overview',last+day,catalog)).not.toBe(key);
  expect(comparisonMemoryKey(view,'overview',last,{...catalog,assets:[{...asset,exchange:'binance',nativeId:'BTCUSDT',quoteAsset:'USDT'}]})).not.toBe(key);
  expect(comparisonMemoryKey(view,'overview',last,{...catalog,assets:[{...asset,market:'spot'}]})).not.toBe(key);
  expect(comparisonMemoryKey(view,'overview',last,{...catalog,assets:[{...asset,quoteAsset:'USD'}]})).not.toBe(key);
  expect(comparisonMemoryKey(view,'overview',last,{...catalog,assets:[{...asset,name:'Presentation-only name'}]})).toBe(key);
 });
 it('retains the exact successful snapshot object so returning does not replace chart data',()=>{
  const memory=new ComparisonDailyMemory(),single={layout:'single' as const,result:result()},overview={layout:'overview' as const,overview:{requestId:'group',panels:[2,4,8,12].map(result)}};
  memory.remember('single',single);memory.remember('overview',overview);
  expect(memory.get('single')).toBe(single);expect(memory.get('overview')).toBe(overview);
  memory.clear();expect(memory.get('single')).toBeUndefined();expect(memory.get('overview')).toBeUndefined();
 });
 it('never retains failed, missing, invalid or unordered observations as complete data',()=>{
  for(const change of [
   (value:ComparisonResult)=>{value.series[0].error='Provider failed';},
   (value:ComparisonResult)=>{value.series[0].points[2].close=null;},
   (value:ComparisonResult)=>{value.series[0].points[2].pct=null;},
   (value:ComparisonResult)=>{value.series[0].points[2].close=Infinity;},
   (value:ComparisonResult)=>{value.series[0].points[2].close=0;},
   (value:ComparisonResult)=>{value.series[0].points[2].time=value.series[0].points[1].time;},
   (value:ComparisonResult)=>{value.series[0].points.pop();},
   (value:ComparisonResult)=>{value.lastClosedTime-=day;},
  ]){
   const memory=new ComparisonDailyMemory();memory.remember('key',{layout:'single',result:result()});const value=result();change(value);memory.remember('key',{layout:'single',result:value});expect(memory.get('key')).toBeUndefined();
  }
 });
 it('does not retain partially successful overview groups',()=>{
  const memory=new ComparisonDailyMemory(),panels=[2,4,8,12].map(result);panels[2].series[0].error='Missing old baseline';
  memory.remember('partial',{layout:'overview',overview:{requestId:'group',panels}});expect(memory.get('partial')).toBeUndefined();
  memory.remember('wrong-panels',{layout:'overview',overview:{requestId:'group',panels:[result()]}});expect(memory.get('wrong-panels')).toBeUndefined();
 });
 it('bounds retained queries and evicts the least recently reused window',()=>{
  const memory=new ComparisonDailyMemory(2),value={layout:'single' as const,result:result()};
  memory.remember('a',value);memory.remember('b',value);memory.get('a');memory.remember('c',value);
  expect(memory.get('b')).toBeUndefined();expect(memory.get('a')).toBe(value);expect(memory.get('c')).toBe(value);
 });
});
