import type {ISeriesApi} from 'lightweight-charts';
import type {AnalysisBar,AnalysisChart,AnalysisIchimokuCloud} from '../workspace/screenerAnalysis';
import {CloudPrimitive} from './indicators/CloudPrimitive';
import type {CloudPoint} from './indicators/math';

/** Keep the inspected/evaluated spans at their actual causal CSV timestamps.
 * Missing paired values break the fill instead of bridging unavailable data. */
export function analysisCloudSegments(bars:readonly AnalysisBar[],cloud:AnalysisIchimokuCloud):CloudPoint[][]{
 const segments:CloudPoint[][]=[];let segment:CloudPoint[]=[];
 const value=(bar:AnalysisBar,field:string)=>bar.values[field]??Object.entries(bar.values).find(([name])=>name.toLowerCase()===field.toLowerCase())?.[1];
 for(const bar of bars){
  const a=value(bar,cloud.spanA),b=value(bar,cloud.spanB);
  if(!Number.isFinite(a)||!Number.isFinite(b)){if(segment.length>1)segments.push(segment);segment=[];continue;}
  segment.push({time:bar.time/1000,a:a!,b:b!});
 }
 if(segment.length>1)segments.push(segment);
 return segments;
}

export function attachAnalysisClouds(data:AnalysisChart,bars:readonly AnalysisBar[],lines:ReadonlyMap<string,ISeriesApi<'Line'>>):()=>void{
 const attached:Array<{series:ISeriesApi<'Line'>;cloud:CloudPrimitive}>=[];
 for(const descriptor of data.ichimoku??[]){
  const series=lines.get(descriptor.spanA.toLowerCase());
  if(!series||!lines.has(descriptor.spanB.toLowerCase()))continue;
  for(const points of analysisCloudSegments(bars,descriptor)){
   const cloud=new CloudPrimitive();series.attachPrimitive(cloud);cloud.setData(points);attached.push({series,cloud});
  }
 }
 return ()=>{for(const {series,cloud} of attached)series.detachPrimitive(cloud);};
}
