import type {ComparisonCatalog,ComparisonOverview,ComparisonResult,ComparisonView} from './comparison';
import {comparisonFeedIdentity,comparisonIdentity} from './comparison';

export type ComparisonMemoryValue={layout:'single';result:ComparisonResult}|{layout:'overview';overview:ComparisonOverview};

export const comparisonClosedDay=(now=Date.now())=>Math.floor(now/86400000)*86400-86400;

/** The configured order, window and resolved native feeds all affect a result. */
export function comparisonMemoryKey(view:ComparisonView,layout:'single'|'overview',last:number,catalog:ComparisonCatalog):string{
 const sources=new Map([...(catalog.assets??[]),...(catalog.markets??[])].map(asset=>[comparisonIdentity(asset),[comparisonFeedIdentity(asset)??null,asset.quoteAsset]]));
 return JSON.stringify([layout,view.weeks,last,view.assets.map(id=>[id,sources.get(id)??null])]);
}

function complete(result:ComparisonResult):boolean{
 const expected=result.weeks*7+1;
 return result.lastClosedTime===result.baselineTime+(expected-1)*86400&&result.series.length>0&&result.series.every(series=>!series.error&&series.points.length===expected&&series.points.every((point,index)=>point.time===result.baselineTime+index*86400&&typeof point.close==='number'&&Number.isFinite(point.close)&&point.close>0&&typeof point.pct==='number'&&Number.isFinite(point.pct)));
}

/** Only complete successful queries are reused; failures and gaps can retry. */
export class ComparisonDailyMemory {
 private values=new Map<string,ComparisonMemoryValue>();
 constructor(private readonly limit=8){}
 get(key:string):ComparisonMemoryValue|undefined{
  const value=this.values.get(key);if(!value)return;
  this.values.delete(key);this.values.set(key,value);return value;
 }
 remember(key:string,value:ComparisonMemoryValue):void{
  const panels=value.layout==='single'?[value.result]:value.overview.panels;
  this.values.delete(key);
  if(!panels.length||value.layout==='overview'&&(panels.length!==4||panels.some((panel,index)=>panel.weeks!==[2,4,8,12][index]))||!panels.every(complete))return;
  this.values.set(key,value);
  while(this.values.size>this.limit)this.values.delete(this.values.keys().next().value!);
 }
 clear():void{this.values.clear();}
}
