import type {ComparisonSeries,ComparisonAsset} from './comparison';

export const DAY=86400;
export const FEE=0.001;
export type Strategy='A'|'B';
export interface StrategySettings {strategy:Strategy;startMonth:string;universeSize:30|50|100;startingCapital:number;portfolioMode:'compound'|'reset';dailyDefense:boolean}
export const defaultStrategySettings=():StrategySettings=>({strategy:'A',startMonth:'2021-01',universeSize:50,startingCapital:10000,portfolioMode:'compound',dailyDefense:false});
export interface History {asset:ComparisonAsset;rank:number;prices:Map<number,number>}
export interface Candidate {history:History;price:number;momentum:number;confirmation:number|null;eligible:boolean;reason:string}
export interface Signal {strategy:Strategy;date:number;positive:number;valid:number;breadth:number|null;btc:number|null;status:'BUY'|'CASH'|'DATA_WAIT';reason:string;candidates:Candidate[];selected:Candidate[]}
export interface Review {date:number;signalDate:number;reason:string;breadth:number|null;holdings:string[];value:number;fee:number}
export interface Annual {year:number;start:number;end:number;returnPercent:number;drawdown:number;fees:number}
export interface Simulation {annual:Annual[];reviews:Review[];equity:{date:number;value:number}[];final:number;drawdown:number;fees:number}
export const dateText=(day:number)=>new Date(day*1000).toISOString().slice(0,10);
export const monthStart=(year:number,month:number)=>Date.UTC(year,month,1)/1000;
export const latestClosed=()=>Math.floor(Date.now()/1000/DAY)*DAY-DAY;
/** A selected month starts on its first UTC day, only after that day has closed. */
export function strategyStartTime(value:string,lastClosed=latestClosed()):number|null{
 if(!/^\d{4}-(0[1-9]|1[0-2])$/.test(value)||!Number.isFinite(lastClosed))return null;
 const [year,month]=value.split('-').map(Number);
 if(year<2009)return null;
 const start=monthStart(year,month-1);
 return start<=lastClosed?start:null;
}
export const priorCalendarMonth=(day:number)=>{
 const d=new Date(day*1000),last=new Date(Date.UTC(d.getUTCFullYear(),d.getUTCMonth(),0)).getUTCDate();
 return Date.UTC(d.getUTCFullYear(),d.getUTCMonth()-1,Math.min(d.getUTCDate(),last))/1000;
};
export function assembleHistory(groups:ComparisonSeries[][]):History[]{
 const rows=new Map<string,History>();
 for(const group of groups)for(const row of group){
  const id=row.asset.id||[row.asset.exchange,row.asset.market,row.asset.nativeId].join('|');
  let h=rows.get(id);
  if(!h){h={asset:row.asset,rank:row.rank??Infinity,prices:new Map()};rows.set(id,h);}
  for(const p of row.strategyCloses??[]){
   if(!Number.isFinite(p.close)||p.close<=0||!Number.isInteger(p.time)||p.time%DAY!==0)continue;
   const old=h.prices.get(p.time);
   if(old!==undefined&&old!==p.close)throw Error('Conflicting authoritative close for '+h.asset.symbol+' on '+dateText(p.time));
   h.prices.set(p.time,p.close);
  }
 }
 return [...rows.values()].sort((a,b)=>a.rank-b.rank||a.asset.symbol.localeCompare(b.asset.symbol));
}
function pct(h:History,date:number,base:number):number|null{
 const p=h.prices.get(date),q=h.prices.get(base);
 if(p===undefined||q===undefined||base>=date)return null;
 for(let t=base;t<=date;t+=DAY)if(!h.prices.has(t))return null;
 const n=100*(p/q-1);
 return Number.isFinite(n)?n:null;
}
export function selectStrategy(histories:History[],strategy:Strategy,date:number,previous:number):Signal{
 const candidates:Candidate[]=[];
 for(const history of histories){
  const momentum=pct(history,date,date-90*DAY);
  if(momentum===null)continue;
  const confirmation=pct(history,date,previous);
  const reason=momentum<=0?'Nonpositive 90d momentum':momentum>100?'Above 100% cap':strategy==='B'&&(confirmation===null||confirmation<=0)?'Monthly confirmation unavailable or nonpositive':'Eligible';
  candidates.push({history,price:history.prices.get(date)!,momentum,confirmation,eligible:reason==='Eligible',reason});
 }
 candidates.sort((a,b)=>b.momentum-a.momentum||a.history.rank-b.history.rank||a.history.asset.symbol.localeCompare(b.history.asset.symbol));
 const valid=candidates.length,positive=candidates.filter(c=>c.momentum>0).length;
 const breadth=valid?100*positive/valid:null;
 const btcHistory=histories.find(h=>h.asset.symbol==='BTC'),btc=btcHistory?pct(btcHistory,date,previous):null;
 const base={strategy,date,positive,valid,breadth,btc,candidates,selected:[] as Candidate[]};
 if(breadth===null)return {...base,status:'DATA_WAIT',reason:'No verified 90-day windows'};
 if(breadth<30)return {...base,status:'CASH',reason:'Market breadth below 30%'};
 if(strategy==='A'&&btc===null)return {...base,status:'DATA_WAIT',reason:'BTC monthly confirmation unavailable'};
 if(strategy==='A'&&btc!==null&&btc< -5)return {...base,status:'CASH',reason:'BTC monthly return below -5%'};
 const selected=candidates.filter(c=>c.eligible).slice(0,strategy==='A'?4:3);
 return {...base,selected,status:selected.length?'BUY':'CASH',reason:selected.length?'Market and asset gates passed':'No eligible assets'};
}
export function simulateStrategy(histories:History[],strategy:Strategy,start:number,end:number,initial:number,reset:boolean,dailyDefense=false):Simulation{
 if(!Number.isFinite(initial)||initial<=0||!Number.isFinite(start)||!Number.isFinite(end)||start>end||start%DAY||end%DAY||new Date(start*1000).getUTCDate()!==1||Number.isNaN(new Date(end*1000).getTime()))throw Error('Choose a positive balance and a valid first-of-month start.');
 let cash=initial,units=new Map<History,number>(),peak=initial,maxDrawdown=0,totalFees=0,yearStart=initial,yearPeak=initial,yearDD=0,yearFees=0;
 const annual:Annual[]=[],reviews:Review[]=[],equity:Simulation['equity']=[];
 function price(h:History,date:number):number{
  const p=h.prices.get(date);
  if(p===undefined)throw Error('DATA_WAIT: missing execution/valuation close for '+h.asset.symbol+' on '+dateText(date));
  return p;
 }
 function value(date:number){let v=cash;for(const [h,q] of units)v+=q*price(h,date);return v;}
 function charge(f:number){totalFees+=f;yearFees+=f;}
 function rebalance(date:number,targets:History[]){
  const gross=value(date),old=new Map<History,number>();
  for(const [h,q] of units)old.set(h,q*price(h,date));
  const all=new Set([...old.keys(),...targets]);
  for(const h of targets)price(h,date);
  const traded=(net:number)=>{
   let v=0;for(const h of all)v+=Math.abs((targets.includes(h)?net/targets.length:0)-(old.get(h)??0));return v;
  };
  // Solve net equity after commissions on actual buys/sells, rather than selling retained positions.
  let lo=0,hi=gross;
  for(let i=0;i<55;i++){const mid=(lo+hi)/2;if(mid+FEE*traded(mid)>gross)hi=mid;else lo=mid;}
  const net=(lo+hi)/2,fee=FEE*traded(net);
  units=new Map(targets.map(h=>[h,net/targets.length/price(h,date)]));
  cash=targets.length?0:net;charge(fee);return fee;
 }
 function liquidate(date:number,remove:History[]){
  let fee=0;
  for(const h of remove){const q=units.get(h);if(q===undefined)continue;const gross=q*price(h,date),f=gross*FEE;cash+=gross-f;fee+=f;units.delete(h);}
  charge(fee);return fee;
 }
 for(let date=start;date<=end;date+=DAY){
  const d=new Date(date*1000),year=d.getUTCFullYear(),month=d.getUTCMonth();
  if(d.getUTCDate()===1){
   const signalDate=date-2*DAY,previous=monthStart(year,month-1)-2*DAY;
   const s=selectStrategy(histories,strategy,signalDate,previous);
   if(s.status==='DATA_WAIT')throw Error('DATA_WAIT: '+dateText(signalDate)+' '+s.reason);
   const fee=rebalance(date,s.selected.map(c=>c.history));
   reviews.push({date,signalDate,reason:s.reason,breadth:s.breadth,holdings:[...units.keys()].map(h=>h.asset.symbol),value:value(date),fee});
  }else if(dailyDefense&&units.size){
   const signalDate=date-DAY,s=selectStrategy(histories,strategy,signalDate,priorCalendarMonth(signalDate));
   if(s.status==='DATA_WAIT')throw Error('DATA_WAIT: '+dateText(signalDate)+' '+s.reason);
   const gated=s.breadth!==null&&s.breadth>=30&&(strategy==='B'||s.btc!==null&&s.btc>=-5);
   const remove=[...units.keys()].filter(h=>!gated||!s.candidates.some(c=>c.history===h&&c.eligible));
   if(remove.length){const fee=liquidate(date,remove);reviews.push({date,signalDate,reason:'Daily defensive exit',breadth:s.breadth,holdings:[...units.keys()].map(h=>h.asset.symbol),value:value(date),fee});}
  }
  const yearEnd=month===11&&d.getUTCDate()===31;
  // Annual resets close positions; continuous runs only liquidate on the final date.
  if(date===end||yearEnd&&reset)liquidate(date,[...units.keys()]);
  const v=value(date);
  peak=Math.max(peak,v);yearPeak=Math.max(yearPeak,v);maxDrawdown=Math.max(maxDrawdown,100*(1-v/peak));yearDD=Math.max(yearDD,100*(1-v/yearPeak));
  equity.push({date,value:v});
  if(yearEnd||date===end){
   annual.push({year,start:yearStart,end:v,returnPercent:100*(v/yearStart-1),drawdown:yearDD,fees:yearFees});
   if(date!==end){
    if(reset){cash=initial;units.clear();peak=initial;}
    yearStart=reset?initial:v;yearPeak=yearStart;yearDD=0;yearFees=0;
   }
  }
 }
 return {annual,reviews,equity,final:annual.at(-1)!.end,drawdown:maxDrawdown,fees:totalFees};
}
