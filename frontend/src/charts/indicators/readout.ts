import type {IndicatorConfig} from '../../types';
import type {IndicatorPoint} from './math';
import {calendarRangeNames,isCalendarRange} from '../../../../screener-runtime/calendar-ranges.mjs';

export interface IndicatorReadout {indicatorId:string;component:string;label:string;value:number|undefined}
export interface IndicatorOutput {component:string;label:string;points:readonly IndicatorPoint[]}

/** Look up the exact plotted timestamp; never borrow a preceding/future value. */
export function indicatorValueAt(points:readonly IndicatorPoint[],time:number|null):number|undefined{
 if(time===null)return undefined;
 let left=0,right=points.length;
 while(left<right){const middle=(left+right)>>>1;if(points[middle].time<time)left=middle+1;else right=middle;}
 const point=points[left];return point?.time===time&&Number.isFinite(point.value)?point.value:undefined;
}

export function indicatorOutputLabel(config:IndicatorConfig,component:string):string{
 const p=config.parameters;
 if(isCalendarRange(config.type))return calendarRangeNames[config.type];
 if(config.type==='sma'||config.type==='ema')return `${config.type.toUpperCase()} (${p.period??20})`;
 if(config.type==='low'||config.type==='high')return `${config.type==='low'?'Low':'High'} (${p.period??10})`;
 if(config.type==='macd'){
  const periods=`${p.fast??12}, ${p.slow??26}${component==='macd'?'':`, ${p.signal??9}`}`;
  return `${component==='macd'?'MACD':component==='signal'?'MACD signal':'MACD histogram'} (${periods})`;
 }
 const conversion=p.conversion??9,base=p.base??26,spanB=p.spanB??52,displacement=p.displacement??26;
 switch(component){
  case 'conversion':return `Tenkan (${conversion})`;
  case 'base':return `Kijun (${base})`;
  case 'spanA':return `Span A (${conversion}, ${base}; shift ${displacement})`;
  case 'spanB':return `Span B (${spanB}; shift ${displacement})`;
  case 'lagging':return `Lagging (shift ${-displacement})`;
  default:return `Cloud midpoint (${conversion}, ${base}, ${spanB}; shift ${displacement})`;
 }
}

export const formatIndicatorValue=(value:number|undefined)=>value===undefined?'—':value.toLocaleString('en-US',{maximumSignificantDigits:10});
