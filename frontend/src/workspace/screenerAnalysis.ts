import {syntheticOnlyCategories} from './syntheticInstruments';
import type {SyntheticProvenance,ScreenerDataSource} from '../types';
import {calendarRangeNames,isCalendarRange,isIntradayPeriod} from '../../../screener-runtime/calendar-ranges.mjs';

export type AnalysisOperator='above'|'aboveOrEqual'|'below'|'belowOrEqual'|'equal'|'crossesAbove'|'crossesBelow'|'between'|'withinDistance'|'occurredWithin'|'remainedFor'|'highest'|'lowest';
export interface AnalysisOperand {kind:'field'|'number';field?:string;value?:number;timeframe?:string;offset?:number;aggregate?:'value'|'highest'|'lowest'|'';window?:number}
export interface AnalysisCondition {id:string;operator:AnalysisOperator;comparison?:string;left:AnalysisOperand;right:AnalysisOperand;upper?:AnalysisOperand;distance?:AnalysisOperand;multiplier?:number;bars?:number}
export type AnalysisTradeDirection='long'|'short';
export interface AnalysisTradeSimulation {direction?:AnalysisTradeDirection|'';stopLoss:string;stopLossBarsAgo?:number;takeProfit:string;takeProfitMultiple?:number;duration:number}
export interface AnalysisSimulationResult {takeProfitHits:number;stopLossHits:number;expired:number;insufficientData:number;invalidLevels:number;unavailable:number;profitablePercent:number;reason?:string}
export type AnalysisPeriod='all'|'w1'|'d1'|'h1';
export interface AnalysisRequest {dataSource?:ScreenerDataSource;conditions:AnalysisCondition[];period?:AnalysisPeriod|'';categories?:string[]|null;tradeSimulation?:AnalysisTradeSimulation|null;profitabilityFilter?:number;onlyOneSignalPerDay?:boolean}
export interface AnalysisResultFilter {categories?:string[]|null;includeEmpty:boolean;profitableSort?:'asc'|'desc'|'';profitabilityFilter?:number}
export interface SavedConditionProfitability {synthetic?:boolean;simulationBasis?:string;profitabilityUnavailable?:boolean;symbol:string;timeframe:string;fileName:string;matches:number;takeProfitHits:number;profitablePercent:number}
export interface SavedConditionAnalysis {analyzedAt:number;failedFiles?:number;assets:SavedConditionProfitability[]}
export interface SavedAnalysisCondition {id:string;name:string;request:AnalysisRequest;analysis?:SavedConditionAnalysis|null}
export interface SavedConditionRename {previousName:string;condition:SavedAnalysisCondition}
export interface AnalysisFile {synthetic?:boolean;provenance?:SyntheticProvenance;dataSource?:ScreenerDataSource;id:string;name:string;symbol:string;timeframe:string;fields:string[];bytes:number;from?:string;to?:string;error?:string;description?:string;category?:string}
export interface AnalysisCatalog {dataSource?:ScreenerDataSource;directory:string;fields:string[];timeframes:string[];files:AnalysisFile[];categories:string[]}
export interface AnalysisResult {synthetic?:boolean;provenance?:SyntheticProvenance;simulationBasis?:string;id:string;fileId:string;name:string;symbol:string;timeframe:string;status:string;error?:string;rows:number;matches:number;assetMatches?:number;assetFiles?:number;firstTime?:number;lastTime?:number;description?:string;category?:string;simulation?:AnalysisSimulationResult|null}
export interface AnalysisInfo {dataSource?:ScreenerDataSource;active:boolean;phase:'idle'|'indexing'|'scanning'|'completed'|'cancelled';total:number;completed:number;failed:number;currentFile:string;progress:number;rows:number;totalMatches:number;matchedFiles:number;results:AnalysisResult[];offset:number;limit:number;totalResults:number;error?:string;tradeSimulation?:AnalysisTradeSimulation|null;profitabilityFilter?:number}
export interface AnalysisBar {index:number;time:number;values:Record<string,number>}
export interface AnalysisTradeExecution {entryTime:number;outcome:'takeProfit'|'stopLoss'|'expired'|'insufficientData'|'unavailable';exitTime?:number}
export interface AnalysisIchimokuCloud {conversion:string;base:string;spanA:string;spanB:string;midpoint:string}
export interface AnalysisChart {synthetic?:boolean;provenance?:SyntheticProvenance;simulationBasis?:string;resultId:string;name:string;symbol:string;timeframe:string;occurrence:number;totalMatches:number;matchTime:number;matchIndex:number;startIndex:number;fields:string[];bars:AnalysisBar[];direction?:'long'|'short';profitableMatches?:Array<{index:number;time:number}>;trade?:{entry:number;stopLoss:number;takeProfit:number};signal?:{entry:number;stopLoss?:number;takeProfit?:number};tradeExecution?:AnalysisTradeExecution;ichimoku?:AnalysisIchimokuCloud[]}
export interface ScreenerAnalysisBackend {
 GetScreenerAnalysisCatalog():Promise<AnalysisCatalog>;
 GetScreenerAnalysisCatalogForSource(source:ScreenerDataSource):Promise<AnalysisCatalog>;
 GetScreenerAnalysisView():Promise<AnalysisRequest>;
 SaveScreenerAnalysisView(request:AnalysisRequest):Promise<AnalysisRequest>;
 GetScreenerSavedConditions():Promise<SavedAnalysisCondition[]>;
 GetScreenerSavedConditionSummaries():Promise<SavedAnalysisCondition[]>;
 SaveScreenerAnalysisCondition(name:string,request:AnalysisRequest):Promise<SavedAnalysisCondition>;
 UpdateScreenerAnalysisCondition(id:string,request:AnalysisRequest):Promise<SavedAnalysisCondition>;
 RenameScreenerAnalysisCondition(id:string,name:string):Promise<SavedAnalysisCondition>;
 DeleteScreenerAnalysisCondition(id:string):Promise<void>;
 StartScreenerAnalysis(request:AnalysisRequest):Promise<AnalysisInfo>;
 GetScreenerAnalysis(offset:number,limit:number):Promise<AnalysisInfo>;
 GetScreenerAnalysisFiltered(offset:number,limit:number,filter:AnalysisResultFilter):Promise<AnalysisInfo>;
 CancelScreenerAnalysis():Promise<AnalysisInfo>;
 GetScreenerAnalysisChart(resultID:string,occurrence:number,before:number,after:number):Promise<AnalysisChart>;
}

export const numberOperand=(value=0):AnalysisOperand=>({kind:'number',value});
export const fieldOperand=(field='close'):AnalysisOperand=>({kind:'field',field,timeframe:'same',offset:0,aggregate:'value',window:1});
export const newAnalysisCondition=(id:string=crypto.randomUUID()):AnalysisCondition=>({id,operator:'above',left:fieldOperand(),right:fieldOperand(),upper:numberOperand(100),distance:fieldOperand('atr_14'),multiplier:0.2,bars:3,comparison:'above'});
export const initialAnalysisView=():AnalysisRequest=>({dataSource:'dukascopy',conditions:[newAnalysisCondition('condition-1')],profitabilityFilter:85});
/** Keep custom levels; adapt the conventional OHLC choices when changing sides. */
export function changeSimulationDirection(value:AnalysisTradeSimulation,direction:AnalysisTradeDirection,fields:readonly string[]):AnalysisTradeSimulation{
 const previous=value.direction||'long',stopLoss=direction==='short'?'high':'low',takeProfit=direction==='short'?'low':'high';
 return {...value,direction,
  stopLoss:(!value.stopLoss||value.stopLoss===(previous==='short'?'high':'low'))&&fields.includes(stopLoss)?stopLoss:value.stopLoss,
  takeProfit:!value.takeProfitMultiple&&(!value.takeProfit||value.takeProfit===(previous==='short'?'low':'high'))&&fields.includes(takeProfit)?takeProfit:value.takeProfit,
 };
}
export const analysisOperators:Array<{id:AnalysisOperator;label:string}>=[
 {id:'above',label:'Is above'},{id:'aboveOrEqual',label:'Is above or equal'},{id:'below',label:'Is below'},{id:'belowOrEqual',label:'Is below or equal'},{id:'equal',label:'Is equal'},
 {id:'crossesAbove',label:'Crosses above'},{id:'crossesBelow',label:'Crosses below'},
 {id:'between',label:'Is between'},{id:'withinDistance',label:'Is within a distance'},
 {id:'occurredWithin',label:'Occurred within'},{id:'remainedFor',label:'Remained true for'},
 {id:'highest',label:'Highest in window'},{id:'lowest',label:'Lowest in window'},
];
const priceFields=new Set(['open','high','low','close','price','bidprice','askprice']);
const fieldNames:Record<string,string>={open:'Open',high:'High',low:'Low',close:'Close',price:'Price',bidprice:'Bid price',askprice:'Ask price',volume:'Volume',askvolume:'Ask volume',bidvolume:'Bid volume',weekday:'Weekday',hour:'Hour',...calendarRangeNames};
const families:Record<string,string>={low:'Price range',high:'Price range',bb:'Bollinger Bands',bbw:'Bollinger Band Width',donchian:'Donchian Channels',stochastic:'Stochastic',tenkan:'Ichimoku',kijun:'Ichimoku',senkou:'Ichimoku',force:'Force Index'};
/** Use the existing enriched-column format so drafts, saved rules and Live Alerts agree. */
export function analysisRollingField(field:string){
 const match=/^(low|high)_(.+)$/i.exec(field),period=Number(match?.[2]);
 return match&&Number.isFinite(period)?{family:match[1].toLowerCase() as 'low'|'high',period}:null;
}
export type AnalysisFieldScope=Pick<AnalysisRequest,'period'|'categories'>;
export function analysisEnrichmentMessage(operand:AnalysisOperand,catalog:AnalysisCatalog|null,scope:AnalysisFieldScope={}){
 const rolling=operand.kind==='field'?analysisRollingField(operand.field??''):null;
 const range=operand.kind==='field'&&isCalendarRange(operand.field??'');
 const midpoint=operand.kind==='field'?/^senkou_midpoint_(\d+)_(\d+)_(\d+)$/i.exec(operand.field??''):null;
 if(!catalog||!rolling&&!range&&!midpoint||rolling&&(!Number.isInteger(rolling.period)||rolling.period<1||rolling.period>2000))return'';
 const timeframe=operand.timeframe&&operand.timeframe!=='same'?operand.timeframe:scope.period==='all'?'':scope.period;
 const source=catalog.dataSource||'dukascopy',sourceName=({dukascopy:'Dukascopy',hyperliquid:'Hyperliquid',freecryptoapi:'FreeCryptoAPI'})[source],categories=scope.categories?new Set(scope.categories):null;
 const files=catalog.files.filter(file=>(file.dataSource||'dukascopy')===source&&(!categories||categories.has(file.category||'Other'))&&(!timeframe||file.timeframe===timeframe));
 const missing=files.filter(file=>!file.fields.some(field=>field.toLowerCase()===operand.field?.toLowerCase())).length;
 if(files.length&&!missing)return'';
 const indicator=rolling?`${rolling.family==='low'?'Low':'High'} with Period ${rolling.period}`:midpoint?`Ichimoku cloud with Tenkan ${midpoint[1]}, Kijun ${midpoint[2]}, Span B ${midpoint[3]}`:analysisFieldLabel(operand.field!),unavailable=files.length?`is missing from ${missing} of ${files.length} selected ${sourceName}${timeframe?` ${timeframe}`:''} files`:`is not available in downloaded ${sourceName}${timeframe?` ${timeframe}`:''} files`;
 return `${analysisFieldLabel(operand.field!)} (${operand.field}) ${unavailable}. Open Screener → Enrichment, add ${indicator}, enrich those files, then click Refresh fields.${range?' Day/week ranges require intraday candle periods below D1.':''}`;
}
function fieldParts(field:string){const [qualified,qualifiers='']=field.split(/(?=\[)/,2),colon=qualified.indexOf(':');return{base:(colon<0?qualified:qualified.slice(colon+1)).trim(),timeframe:colon<0?'':qualified.slice(0,colon),qualifiers:field.includes('[')?field.slice(field.indexOf('[')):qualifiers};}
export function analysisFieldGroup(field:string){const {base,timeframe}=fieldParts(field),key=base.toLowerCase(),family=key.split('_')[0];const group=priceFields.has(key)?'Price / OHLC':isCalendarRange(key)?'Day / Week ranges':['weekday','hour'].includes(key)?'Time':/volume$/.test(key)?'Volume':families[family]??family.toUpperCase();return`${group}${timeframe?` · ${timeframe}`:''}`;}
export function analysisFieldLabel(field:string){
 const {base,timeframe,qualifiers}=fieldParts(field),key=base.toLowerCase(),suffix=`${timeframe?` · ${timeframe}`:''}${qualifiers?` ${qualifiers}`:''}`;if(fieldNames[key])return fieldNames[key]+suffix;
 const rolling=analysisRollingField(key);if(rolling)return`${rolling.family==='low'?'Low':'High'} (last ${rolling.period} bars)${suffix}`;
 const midpoint=/^senkou_midpoint_(\d+)_(\d+)_(\d+)$/.exec(key);if(midpoint)return`Ichimoku cloud midpoint (${midpoint.slice(1).join(', ')})${suffix}`;
 const cloudLine=/^(tenkan|kijun|senkou_a|senkou_b)_(\d+(?:_\d+)*)$/.exec(key);
 if(cloudLine)return`${({tenkan:'Tenkan',kijun:'Kijun',senkou_a:'Span A',senkou_b:'Span B'} as Record<string,string>)[cloudLine[1]]} (${cloudLine[2].split('_').join(', ')})${suffix}`;
 const parts=key.split('_'),family=parts.shift()!,parameters=parts.filter(part=>/^\d+(?:\.\d+)?$/.test(part)),component=parts.filter(part=>!/^\d+(?:\.\d+)?$/.test(part)).map(part=>part.charAt(0).toUpperCase()+part.slice(1)).join(' ');
 return `${component||families[family]||family.toUpperCase()}${parameters.length?` (${parameters.join(', ')})`:''}${suffix}`;
}
export function analysisFieldGroups(fields:string[]){
 const groups=new Map<string,string[]>();for(const field of fields){if(field.toLowerCase()==='timestamp')continue;const group=analysisFieldGroup(field),items=groups.get(group);if(items)items.push(field);else groups.set(group,[field]);}return [...groups].sort(([a],[b])=>a==='Price / OHLC'?-1:b==='Price / OHLC'?1:a.localeCompare(b));
}
export function analysisPriceOverlay(field:string){const base=fieldParts(field).base;return isCalendarRange(base.toLowerCase())||priceFields.has(base.toLowerCase())||/^(?:low|high|sma|ema|wma|wsma|rma|dema|tema|trima|zlema|hma|kama|alma|vwma|vwap|bb_(?:lower|middle|upper)|donchian|tenkan|kijun|senkou)(?:_|$)/i.test(base);}
export {utcDate as analysisDate} from './time';
export function analysisInputError(view:AnalysisRequest){
 if((view.dataSource??'dukascopy')==='dukascopy'&&syntheticOnlyCategories(view.categories)){
  if(view.period==='h1')return 'Synthetic Instruments support D1 and W1 only.';
  if(view.conditions.some(condition=>{
   const operator=condition.operator==='occurredWithin'||condition.operator==='remainedFor'?condition.comparison||'above':condition.operator;
   const operands=[condition.left,condition.right,...(operator==='between'?[condition.upper]:[]),...(operator==='withinDistance'?[condition.distance]:[])];
   return operands.some(operand=>operand?.kind==='field'&&operand.timeframe&&!['same','d1','w1'].includes(operand.timeframe));
  }))return 'Synthetic Instruments require Same as file, D1 or W1 operand timeframes.';
 }
 if(view.dataSource&&!['dukascopy','hyperliquid','freecryptoapi'].includes(view.dataSource))return'Choose Dukascopy, Hyperliquid or FreeCryptoAPI as the data source.';
 if(view.profitabilityFilter!==undefined&&(!Number.isInteger(view.profitabilityFilter)||view.profitabilityFilter<0||view.profitabilityFilter>100||view.profitabilityFilter%5!==0))return'Profitability must be 0–100 in steps of 5.';
 if(view.period&&!['all','w1','d1','h1'].includes(view.period))return'Choose All periods, w1, d1 or h1 before scanning.';
 if(view.categories&&view.categories.length===0)return'Select at least one asset category before scanning.';
 if(!view.conditions.length)return'Add at least one condition before scanning.';
 if(view.conditions.length>32)return'Use at most 32 conditions.';
 if(view.tradeSimulation){
  if(view.tradeSimulation.direction&&!['long','short'].includes(view.tradeSimulation.direction))return'Choose Long or Short as the trade type.';
  const {stopLoss,takeProfit,stopLossBarsAgo=0,takeProfitMultiple=0}=view.tradeSimulation;
  if(![0,1,2,3].includes(takeProfitMultiple))return'Take profit must use a field, 1xSL, 2xSL or 3xSL.';
  if(!stopLoss.trim()||!takeProfitMultiple&&!takeProfit.trim())return'Choose a Stop Loss field and a Take profit field or SL multiple to simulate trades.';
  if(!Number.isInteger(stopLossBarsAgo)||stopLossBarsAgo<0||stopLossBarsAgo>10000)return'Stop Loss Bars ago must be a whole number from 0 to 10,000.';
  if(!Number.isInteger(view.tradeSimulation.duration)||view.tradeSimulation.duration<1||view.tradeSimulation.duration>10000)return'Trade duration must be a whole number from 1 to 10,000 bars.';
 }
 for(const condition of view.conditions){
  const operator=condition.operator==='occurredWithin'||condition.operator==='remainedFor'?condition.comparison||'above':condition.operator;
  const operands=[condition.left,condition.right,...(operator==='between'?[condition.upper]:[]),...(operator==='withinDistance'?[condition.distance]:[])];
  if(operands.some(operand=>!operand||!['field','number'].includes(operand.kind)||operand.kind==='number'&&!Number.isFinite(operand.value)||operand.kind==='field'&&(!operand.field||!Number.isInteger(operand.offset??0)||(operand.offset??0)<0||(operand.offset??0)>10000||operand.aggregate&&operand.aggregate!=='value'&&(!Number.isInteger(operand.window)||(operand.window??0)<1||(operand.window??0)>10000))))return'Choose a valid field or constant for every operand; bar windows and offsets cannot exceed 10,000.';
  if(operands.some(operand=>{const rolling=operand?.kind==='field'?analysisRollingField(operand.field??''):null;return rolling&&(!Number.isInteger(rolling.period)||rolling.period<1||rolling.period>2000);}))return'Low / High lookback must be a whole number from 1 to 2,000 bars, matching Enrichment.';
  if(operands.some(operand=>{if(operand?.kind!=='field'||!isCalendarRange(operand.field??''))return false;const timeframe=operand.timeframe&&operand.timeframe!=='same'?operand.timeframe:view.period;return timeframe&&timeframe!=='all'&&!isIntradayPeriod(timeframe);}))return'Day/week range fields require an intraday candle timeframe below D1. Use Same as file with h1 data, or another enriched intraday timeframe.';
  if((['highest','lowest','occurredWithin','remainedFor'].includes(condition.operator))&&(!Number.isInteger(condition.bars)||(condition.bars??0)<1||(condition.bars??0)>10000))return'Bar windows must be whole numbers from 1 to 10,000.';
  if(operator==='withinDistance'&&(!Number.isFinite(condition.multiplier)||(condition.multiplier??0)<0))return'Distance multiplier must be a non-negative number.';
 }
 return'';
}

/** Debounced durable writer. Explicit flushes drain the latest snapshot before navigation or scanning. */
export class AnalysisViewWriter {
 private pending?:AnalysisRequest;private flight?:Promise<void>;private timer?:ReturnType<typeof setTimeout>;private acknowledged?:string;
 constructor(private persist:(request:AnalysisRequest)=>Promise<AnalysisRequest>,private onError:(error:unknown)=>void){}
 restore(value:AnalysisRequest){if(!this.pending&&!this.flight)this.acknowledged=analysisRequestIdentity(value);}
 edit(value:AnalysisRequest){
  this.pending=structuredClone(value);this.cancelScheduled();
  if(!this.flight&&analysisRequestIdentity(this.pending)===this.acknowledged){this.pending=undefined;return;}
  this.timer=setTimeout(()=>{this.timer=undefined;void this.flush().catch(this.onError);},500);
 }
 cancelScheduled(){if(this.timer!==undefined){clearTimeout(this.timer);this.timer=undefined;}}
 async flush():Promise<void>{
  for(;;){
   this.cancelScheduled();
   // Another flush waiter can start the next write before this waiter resumes.
   // Recheck both flight and pending until the writer is completely drained.
   if(this.flight){await this.flight;continue;}
   const next=this.pending;if(!next)return;this.pending=undefined;
   const identity=analysisRequestIdentity(next);if(identity===this.acknowledged)continue;
   const save=Promise.resolve().then(()=>this.persist(next)).then(()=>{this.acknowledged=identity;},error=>{if(!this.pending)this.pending=next;throw error;}).finally(()=>{if(this.flight===save)this.flight=undefined;});
   this.flight=save;await save;
  }
 }
}

/** The saved backtest is evidence for this condition and base period only. */
export function savedConditionProfitability(condition:SavedAnalysisCondition,symbol:string,period:string):SavedConditionProfitability|undefined{
 const threshold=condition.request.profitabilityFilter??0;
 return condition.analysis?.assets.filter(row=>row.symbol===symbol&&row.timeframe===period&&row.matches>0&&!row.profitabilityUnavailable&&row.takeProfitHits>=0&&row.takeProfitHits<=row.matches&&Number.isFinite(row.profitablePercent)&&(threshold===0||100*row.takeProfitHits/row.matches>=threshold)).sort((a,b)=>b.takeProfitHits/b.matches-a.takeProfitHits/a.matches||(a.fileName<b.fileName?-1:a.fileName>b.fileName?1:0))[0];
}
export function savedConditionAllowsAsset(condition:SavedAnalysisCondition,symbol:string,period:string):boolean{
 return (condition.request.profitabilityFilter??0)===0?!!condition.analysis?.assets.some(row=>row.symbol===symbol&&row.timeframe===period&&row.matches>0):!!savedConditionProfitability(condition,symbol,period);
}
export function profitabilityLabel(value:SavedConditionProfitability):string{return`${value.synthetic?'Analytical TP rate':'Profitability'}: ${value.profitablePercent.toFixed(2)}%, ${value.takeProfitHits} / ${value.matches} hit TP`;}

/** Compare semantic rule values across Go JSON defaults and older saved drafts. */
export function analysisRequestIdentity(value:AnalysisRequest,includeProfitability=true):string{
 const operand=(item?:AnalysisOperand)=>item?.kind==='number'?{kind:'number',value:item.value??0}:item?.kind==='field'?{kind:'field',field:item.field??'',timeframe:item.timeframe||'same',offset:item.offset??0,aggregate:item.aggregate||'value',window:item.aggregate==='highest'||item.aggregate==='lowest'?item.window??1:1}:{kind:''};
 return JSON.stringify({dataSource:value.dataSource||'dukascopy',period:value.period||'all',categories:value.categories?.slice().sort()??null,profitabilityFilter:includeProfitability?value.profitabilityFilter??0:undefined,onlyOneSignalPerDay:value.onlyOneSignalPerDay??false,
  tradeSimulation:value.tradeSimulation?{direction:value.tradeSimulation.direction||'long',stopLoss:value.tradeSimulation.stopLoss,stopLossBarsAgo:value.tradeSimulation.stopLossBarsAgo??0,takeProfit:value.tradeSimulation.takeProfit,takeProfitMultiple:value.tradeSimulation.takeProfitMultiple??0,duration:value.tradeSimulation.duration}:null,
  conditions:value.conditions.map(condition=>({operator:condition.operator,comparison:condition.comparison||'above',left:operand(condition.left),right:operand(condition.right),upper:operand(condition.upper),distance:operand(condition.distance),multiplier:condition.multiplier??0,bars:condition.bars??0}))});
}
