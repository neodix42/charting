/** Read-only DTOs mirror internal/rotation; all strategy maths live in Go. */
export interface RotationAsset {id:string;symbol:string;exchange:string;market:string;nativeId:string;quoteAsset:string}
export interface RotationConfig {mode:'latest'|'monthly';currentHolding:string;portfolioValue:number;feePercent:number;trailingStopPercent:number;highWatermark?:number;equityTime?:number;watermarkTime?:number;stopTriggeredTime?:number;lastStopExitTime?:number}
export interface RotationDataIssue {stage:'signal'|'execution'|'portfolio'|'stop';code:string;assetId?:string;dates?:number[];fromTime?:number;toTime?:number;count?:number;availableAt?:number;message:string;action:string;blocking:boolean}
export interface AssetMomentumResult {asset:RotationAsset;rank:number;historicalPrice:number|null;latestPrice:number|null;return90d:number|null;startTime:number;endTime:number;executionPrice:number|null;executionTime:number;estimatedUSDPrice:number|null;completeness:string;eligibility:'eligible'|'ineligible'|'pending';status:string;normalizedQuote:string;expectedCloses:number;validCloses:number;issues:RotationDataIssue[]}
export interface RotationRecommendation {action:string;instrument:RotationAsset|null;currentHolding:string;allocationPercent:number;reason:string;steps:string[]}
export interface RotationPortfolioEstimate {available:boolean;reason:string;grossSaleProceeds:number;sellingFee:number;purchaseBudget:number;buyingFee:number;purchasedUnits:number;remainingCash:number;valueAfterFees:number;purchasePrice:number|null}
export interface RotationStop {evaluated:boolean;triggered:boolean;reason:string;highWatermark:number|null;stopLevel:number|null;equityTime:number;exitTime:number;exitReady:boolean;cashLockedUntil:number}
export interface RotationResult {mode:'latest'|'monthly';asOf:number;reviewTime:number;signalStart:number;signalEnd:number;nextReviewTime:number;executionTime:number;executionReady:boolean;monthlyActionAllowed:boolean;assets:AssetMomentumResult[];recommendation:RotationRecommendation;portfolio:RotationPortfolioEstimate;stop:RotationStop;warnings:string[];signalReady:boolean;readyAssets:number;pendingAssets:number;ineligibleAssets:number;issues:RotationDataIssue[]}
export interface RotationProgress {requestId:string;completed:number;total:number;message:string}
export const defaultRotationConfig=():RotationConfig=>({mode:'latest',currentHolding:'CASH',portfolioValue:10000,feePercent:.1,trailingStopPercent:30});
const money=new Intl.NumberFormat('en-US',{minimumFractionDigits:2,maximumFractionDigits:2});
const units=new Intl.NumberFormat('en-US',{maximumSignificantDigits:12});
export const rotationMoney=(value:number|null|undefined)=>typeof value==='number'&&Number.isFinite(value)?`${money.format(value)} USD`:'—';
export const rotationUnits=(value:number|null|undefined)=>typeof value==='number'&&Number.isFinite(value)?units.format(value):'—';
export const rotationTimestamp=(time:number|undefined)=>time&&Number.isFinite(time)?new Intl.DateTimeFormat('en-GB',{timeZone:'UTC',day:'2-digit',month:'short',year:'numeric',hour:'2-digit',minute:'2-digit',hour12:false}).format(new Date(time*1000))+' UTC':'—';
export const rotationDateInput=(time:number)=>time?new Date(time*1000).toISOString().slice(0,10):'';
export const rotationDateTime=(value:string)=>value?Date.parse(value+'T00:00:00Z')/1000:undefined;
/** Freeze the already resolved source, matching Go's url.QueryEscape identity. */
export const rotationSourceID=(asset:{exchange:string;market:string;nativeId:string})=>asset.exchange&&asset.market&&asset.nativeId?`${asset.exchange}|${asset.market}|${encodeURIComponent(asset.nativeId).replace(/[!'()*]/g,char=>'%'+char.charCodeAt(0).toString(16).toUpperCase()).replace(/%20/g,'+')}`:undefined;
export type RotationSortKey='rank'|'instrument'|'exchange'|'market'|'quote'|'historicalPrice'|'latestPrice'|'return90d'|'completeness'|'eligibility'|'status';
/** Sorting only changes presentation; strategy rank and configured tie order remain intact. */
export function sortRotationAssets(rows:AssetMomentumResult[],key:RotationSortKey,descending:boolean):AssetMomentumResult[]{
 const value=(row:AssetMomentumResult):string|number|null=>{
  switch(key){case 'rank':return row.rank>0?row.rank:null;case 'instrument':return row.asset.symbol;case 'exchange':return row.asset.exchange;case 'market':return row.asset.market;case 'quote':return row.asset.quoteAsset;default:return row[key];}
 };
 return rows.map((row,index)=>({row,index})).sort((a,b)=>{
  const left=value(a.row),right=value(b.row),missing=(item:typeof left)=>item===null||typeof item==='number'&&!Number.isFinite(item);
  if(missing(left)||missing(right))return missing(left)&&missing(right)?a.index-b.index:missing(left)?1:-1;
  const order=typeof left==='number'&&typeof right==='number'?left-right:String(left).localeCompare(String(right));
  return(order*(descending?-1:1))||a.index-b.index;
 }).map(item=>item.row);
}
