import type {ComparisonBackend,ComparisonCatalog} from '../workspace/comparison';
import {comparisonIdentity} from '../workspace/comparison';
import type {RotationAsset,RotationConfig,RotationProgress,RotationResult} from '../workspace/rotation';

/** Explicit offline UI fixtures, not a strategy implementation or production fallback. */
export function rotationBridge(catalog:()=>ComparisonCatalog):Pick<ComparisonBackend,'AnalyzeComparisonRotation'|'GetComparisonRotationProgress'>{
 const requests:Array<{requestId:string;selections:string[];config:RotationConfig}>=[],pending=new Map<string,{result:RotationResult;resolve:(result:RotationResult)=>void;reject:(error:Error)=>void}>();
 let patch:Partial<RotationResult>={},error='',hold=0,progress:Partial<RotationProgress>={},lastResult:RotationResult|undefined;
 const fixture=(config:RotationConfig,selections:string[]):RotationResult=>{
  const day=86400,asOf=Math.floor(Date.now()/1000),today=Math.floor(asOf/day)*day,date=new Date(asOf*1000),reviewTime=Date.UTC(date.getUTCFullYear(),date.getUTCMonth(),1)/1000,nextReviewTime=Date.UTC(date.getUTCFullYear(),date.getUTCMonth()+1,1)/1000;
  const signalEnd=config.mode==='monthly'?reviewTime-day:today-day,signalStart=signalEnd-90*day;
  const assets=selections.map((id,index)=>{
   const found=[...(catalog().markets??[]),...catalog().assets].find(item=>comparisonIdentity(item)===id);
   const asset:RotationAsset={id,symbol:found?.symbol??id,exchange:found?.exchange??'',market:found?.market??'',nativeId:found?.nativeId??id,quoteAsset:found?.quoteAsset??''};
   return{asset,rank:index+1,historicalPrice:100,latestPrice:120-index*5,return90d:20-index*5,startTime:signalStart,endTime:signalEnd,executionPrice:125-index*5,executionTime:config.mode==='monthly'?reviewTime:signalEnd,estimatedUSDPrice:120-index*5,completeness:'91 / 91 expected daily closes',eligibility:'eligible' as const,status:'Complete verified daily history (explicit test fixture)',normalizedQuote:'USD',expectedCloses:91,validCloses:91,issues:[]};
  });
  const instrument=assets[0]?.asset??null,holding=config.currentHolding,action=!instrument?'ANALYSIS PENDING':holding===instrument.id?'HOLD':holding==='CASH'?'BUY':'SELL & BUY';
  const trading=action==='BUY'||action==='SELL & BUY';
  return{mode:config.mode,asOf,reviewTime:config.mode==='monthly'?reviewTime:today,signalStart,signalEnd,nextReviewTime,executionTime:config.mode==='monthly'?reviewTime:signalEnd,executionReady:config.mode!=='monthly'||reviewTime+day<=asOf,monthlyActionAllowed:false,signalReady:!!instrument,readyAssets:assets.length,pendingAssets:0,ineligibleAssets:0,issues:[],assets,
   recommendation:{action,instrument,currentHolding:holding,allocationPercent:instrument?100:0,reason:action==='HOLD'?'The current holding is already the highest-ranked eligible instrument; switching is unnecessary.':'The highest-ranked eligible asset has a strictly positive 90-day return.',steps:action==='HOLD'?['Hold the existing position; no switching or trading fees are needed.']:action==='ANALYSIS PENDING'?['Resolve missing market data before allocating.']:[...(action==='SELL & BUY'?[`Sell 100% of the existing ${holding} position.`]:[]),`Allocate 100% of the available balance to ${instrument?.symbol}.`,'Hold until the next scheduled monthly review unless a completed daily portfolio stop triggers.']},
   portfolio:{available:!!instrument,reason:'',grossSaleProceeds:action==='SELL & BUY'?config.portfolioValue:0,sellingFee:action==='SELL & BUY'?10:0,purchaseBudget:trading?9990:0,buyingFee:trading?9.98:0,purchasedUnits:trading?83.1668:0,remainingCash:holding==='CASH'&&!trading?config.portfolioValue:0,valueAfterFees:trading?9980.02:config.portfolioValue,purchasePrice:trading?120:null},
   stop:{evaluated:false,triggered:false,reason:holding==='CASH'?'Trailing stop is inactive while entirely in cash.':'Trailing stop cannot be evaluated without a high-water mark and dated historical portfolio state.',highWatermark:config.highWatermark??null,stopLevel:config.highWatermark?config.highWatermark*.7:null,equityTime:0,exitTime:0,exitReady:false,cashLockedUntil:0},warnings:['Explicit browser test data; not live prices.'],...structuredClone(patch)};
 };
 Object.assign(window,{
  __testRotationRequests:()=>structuredClone(requests),__testRotationLastResult:()=>structuredClone(lastResult),__testRotationResult:(value:Partial<RotationResult>)=>{patch=structuredClone(value);},__testRotationError:(value:string)=>{error=value;},__testRotationHoldNext:()=>{hold++;},__testRotationPending:()=>[...pending.keys()],__testRotationProgress:(value:Partial<RotationProgress>)=>{progress={...value};},
  __testRotationRelease:(id:string,value:Partial<RotationResult>={})=>{const item=pending.get(id);if(!item)throw Error('No held rotation request');pending.delete(id);lastResult={...item.result,...structuredClone(value)};item.resolve(lastResult);},
  __testRotationReject:(id:string,message:string)=>{const item=pending.get(id);if(!item)throw Error('No held rotation request');pending.delete(id);item.reject(Error(message));},
 });
 return{
  async AnalyzeComparisonRotation(requestId,selections,config){requests.push({requestId,selections:[...selections],config:structuredClone(config)});if(error)throw Error(error);const result=fixture(config,selections);if(hold>0){hold--;return new Promise((resolve,reject)=>{pending.set(requestId,{result,resolve,reject});});}lastResult=result;return result;},
  async GetComparisonRotationProgress(requestId){return{requestId,completed:0,total:requests.at(-1)?.selections.length??0,message:'Retrieving verified daily candles…',...progress};},
 };
}
