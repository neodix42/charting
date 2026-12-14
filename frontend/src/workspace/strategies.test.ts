import {describe,expect,it} from 'vitest';
import {assembleHistory,DAY,FEE,monthStart,priorCalendarMonth,selectStrategy,simulateStrategy,strategyStartTime,type History} from './strategies';
import type {ComparisonSeries} from './comparison';

const signal=monthStart(2024,0)-2*DAY;
function history(symbol:string,rank:number,momentum:number,monthly:number,fill=100):History{
 const prices=new Map<number,number>();
 const prior=monthStart(2023,11)-2*DAY;
 for(let t=signal-90*DAY;t<=signal+DAY*40;t+=DAY)prices.set(t,100);
 prices.set(signal-90*DAY,100/(1+momentum/100));
 prices.set(prior,100/(1+monthly/100));
 prices.set(signal,100);
 prices.set(signal+2*DAY,fill);
 return {asset:{id:symbol,symbol,name:symbol,exchange:'coinbase',market:'spot',nativeId:symbol+'-USD',quoteAsset:'USD'},rank,prices};
}
const prior=monthStart(2023,11)-2*DAY;
describe('Strategy A/B',()=>{
 it('accepts a selected completed UTC month and rejects malformed, pre-2009 or future months',()=>{
  const latest=Date.UTC(2024,5,14)/1000;
  expect(strategyStartTime('2024-06',latest)).toBe(Date.UTC(2024,5,1)/1000);
  expect(strategyStartTime('2009-01',latest)).toBe(Date.UTC(2009,0,1)/1000);
  for(const value of ['', '2024-6','2024-00','2024-13','2024-06-01','2008-12','2024-07','2025-01'])expect(strategyStartTime(value,latest)).toBeNull();
  // On the first UTC day, yesterday is still in the previous month.
  expect(strategyStartTime('2024-06',monthStart(2024,5)-DAY)).toBeNull();
  expect(strategyStartTime('2024-06',monthStart(2024,5))).toBe(monthStart(2024,5));
 });
 it('starts a midyear backtest exactly in the chosen month with earlier prices used only for signals',()=>{
  const start=monthStart(2024,5),end=monthStart(2024,7)-DAY,prices=new Map<number,number>();
  for(let at=start-92*DAY;at<=end;at+=DAY)prices.set(at,100*Math.pow(1.001,(at-start)/DAY));
  const row:History={...history('BTC',1,10,1),prices};
  for(const reset of [false,true]){
   const result=simulateStrategy([row],'B',start,end,10000,reset);
   expect(result.equity[0].date).toBe(start);
   expect(result.equity.at(-1)?.date).toBe(end);
   expect(result.reviews.map(review=>review.date)).toEqual([start,monthStart(2024,6)]);
   expect(result.reviews[0]).toMatchObject({signalDate:start-2*DAY,holdings:['BTC']});
   expect(result.annual).toHaveLength(1);
   expect(result.annual[0]).toMatchObject({year:2024,start:10000});
   expect(result.final).toBeCloseTo(10000/(1+FEE)*Math.pow(1.001,(end-start)/DAY)*(1-FEE),7);
  }
 });
 it('rejects invalid simulation dates without returning a partial result',()=>{
  const start=monthStart(2024,0);
  for(const [from,to] of [[NaN,start],[start,NaN],[start,Infinity],[start+DAY,start+2*DAY],[start,start-DAY]])expect(()=>simulateStrategy([],'B',from,to,10000,false)).toThrow('valid first-of-month start');
 });
 it('uses valid-window breadth including capped-out assets, and rejects weak breadth',()=>{
  const a=history('BTC',1,-10,5),b=history('X',2,120,15);
  const c=history('Y',3,-5,1),d=history('Z',4,-20,1);
  const missing=history('M',5,50,2);missing.prices.delete(signal-DAY*40);
  const s=selectStrategy([a,b,c,d,missing],'A',signal,prior);
  expect(s.valid).toBe(4);expect(s.positive).toBe(1);expect(s.breadth).toBe(25);
  expect(s.status).toBe('CASH');expect(s.selected).toEqual([]);
 });
 it('requires BTC defense for A, but only individual confirmation for B',()=>{
  const rows=[history('BTC',1,30,-6),history('X',2,95,-1),history('Y',3,80,5),history('Z',4,60,4),history('W',5,40,2),history('CAP',6,150,8)];
  expect(selectStrategy(rows,'A',signal,prior).status).toBe('CASH');
  expect(selectStrategy(rows,'B',signal,prior).selected.map(c=>c.history.asset.symbol)).toEqual(['Y','Z','W']);
 });
 it('uses rank ties and at most four/three with inclusive cap',()=>{
  const rows=[history('BTC',1,10,1),history('X',2,100,1),history('Y',3,80,1),history('Z',4,80,1),history('W',5,60,1),history('CAP',6,101,1)];
  expect(selectStrategy(rows,'A',signal,prior).selected.map(c=>c.history.asset.symbol)).toEqual(['X','Y','Z','W']);
  expect(selectStrategy(rows,'B',signal,prior).selected.map(c=>c.history.asset.symbol)).toEqual(['X','Y','Z']);
 });
 it('does not treat missing BTC as a passing A gate',()=>{
  const s=selectStrategy([history('X',2,30,1)],'A',signal,prior);
  expect(s.status).toBe('DATA_WAIT');
 });
 it('uses first-day execution prices rather than signal prices, and charges entry and terminal fees',()=>{
  const rows=[history('BTC',1,10,1),history('X',2,90,5,200)];
  const start=monthStart(2024,0),end=start+DAY;
  const r=simulateStrategy(rows,'B',start,end,10000,false);
  // BTC fills at 100, X fills at 200, both close at 100 on the following day.
  expect(r.final).toBeCloseTo(10000/(1+FEE)*0.75*(1-FEE),7);
  expect(r.reviews[0].signalDate).toBe(signal);
  expect(r.drawdown).toBeGreaterThan(25);
 });
 it('halts on missing selected execution price rather than silently substituting',()=>{
  const rows=[history('BTC',1,10,1),history('X',2,90,5)];
  const start=monthStart(2024,0);rows[1].prices.delete(start);
  expect(()=>simulateStrategy(rows,'A',start,start+DAY,10000,false)).toThrow('DATA_WAIT');
 });
 it('clamps one-calendar-month confirmation to the prior month end',()=>{
  expect(priorCalendarMonth(Date.UTC(2024,2,31)/1000)).toBe(Date.UTC(2024,1,29)/1000);
 });
 it('rejects conflicting close values for an identical market/date',()=>{
  const h=history('BTC',1,10,1),row:ComparisonSeries={asset:h.asset,rank:1,error:'',points:[],strategyCloses:[{time:signal,close:100}]};
  expect(()=>assembleHistory([[row],[{...row,strategyCloses:[{time:signal,close:101}]}]])).toThrow('Conflicting');
 });
});
