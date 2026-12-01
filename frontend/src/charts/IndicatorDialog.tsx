import {useEffect,useRef,useState} from 'react';
import {createPortal} from 'react-dom';
import type {IndicatorConfig,IndicatorLineWidth,IndicatorParameters,IndicatorType,IndicatorVisibility} from '../types';
import {uuid} from '../workspace/model';
import {indicatorComponents} from './indicatorVisibility';
import './IndicatorDialog.css';
import {calendarRangeNames,isCalendarRange} from '../../../screener-runtime/calendar-ranges.mjs';

export const indicatorNames:Record<IndicatorType,string>={sma:'SMA',ema:'EMA',low:'Low',high:'High',ichimoku:'Ichimoku Cloud',macd:'MACD',...calendarRangeNames};
/** Both chart pickers share the same category and period availability. */
export function IndicatorOptions({rangesDisabled=false}:{rangesDisabled?:boolean}){
 const types=Object.keys(indicatorNames) as IndicatorType[];
 return <><option value="">Indicators</option>{types.filter(type=>!isCalendarRange(type)).map(type=><option key={type} value={type}>{indicatorNames[type]}</option>)}<optgroup label="Day / Week ranges">{types.filter(isCalendarRange).map(type=><option key={type} value={type} disabled={rangesDisabled}>{indicatorNames[type]}</option>)}</optgroup></>;
}
const defaults:Partial<Record<IndicatorType,IndicatorParameters>>={sma:{period:200},ema:{period:20},low:{period:10},high:{period:10},ichimoku:{conversion:9,base:26,spanB:52,displacement:26},macd:{fast:12,slow:26,signal:9}};
const colors:Partial<Record<IndicatorType,string>>={sma:'#ff0000',ema:'#61b6ef',low:'#26a69a',high:'#ef5350',ichimoku:'#b58cf1',macd:'#61b6ef'};
const fields:Partial<Record<IndicatorType,Array<[keyof IndicatorParameters,string]>>>={sma:[['period','Period']],ema:[['period','Period']],low:[['period','Period']],high:[['period','Period']],ichimoku:[['conversion','Conversion period'],['base','Base period'],['spanB','Leading span B period'],['displacement','Displacement']],macd:[['fast','Fast period'],['slow','Slow period'],['signal','Signal period']]};
export function indicatorLabel(config:IndicatorConfig){if(isCalendarRange(config.type))return indicatorNames[config.type];const p=config.parameters;return `${indicatorNames[config.type]} (${['sma','ema','low','high'].includes(config.type)?p.period:config.type==='macd'?`${p.fast}, ${p.slow}, ${p.signal}`:`${p.conversion}, ${p.base}, ${p.spanB}, ${p.displacement}`})`;}

export function IndicatorDialog({type,existing,scopeLabel,onSave,onClose}:{type:IndicatorType;existing?:IndicatorConfig;scopeLabel?:string;onSave(value:IndicatorConfig):void;onClose():void}){
 const [values,setValues]=useState<IndicatorParameters>(()=>({...defaults[type],...existing?.parameters})),[color,setColor]=useState(existing?.color??colors[type]??(type.endsWith('_low')?'#26a69a':'#ef5350')),[lineWidth,setLineWidth]=useState<IndicatorLineWidth>(existing?.lineWidth??2),[error,setError]=useState('');
 const [visibility,setVisibility]=useState<IndicatorVisibility>(()=>({...existing?.visibility}));
 const movingAverage=type==='sma'||type==='ema';
 const form=useRef<HTMLFormElement>(null),previousFocus=useRef<HTMLElement|null>(null);
 useEffect(()=>{previousFocus.current=document.activeElement as HTMLElement;form.current?.querySelector<HTMLInputElement>('input')?.focus();return ()=>{previousFocus.current?.focus();};},[]);
 const submit=()=>{for(const [key,label] of fields[type]??[]){const value=values[key];const min=key==='displacement'?0:1,max=key==='displacement'?500:2000;if(value===undefined||!Number.isInteger(value)||value<min||value>max){setError(`${label} must be a whole number from ${min} to ${max}.`);return;}}if(type==='macd'&&values.fast!>=values.slow!){setError('Fast period must be smaller than slow period.');return;}if(!/^#[0-9a-f]{6}$/i.test(color)){setError('Choose a valid color.');return;}if(movingAverage&&![1,2,3,4].includes(lineWidth)){setError('Line width must be a whole number from 1 to 4.');return;}const indicator:IndicatorConfig={...existing,id:existing?.id??uuid(),type,parameters:values,color,...(movingAverage?{lineWidth}:{})};if(Object.keys(visibility).length)indicator.visibility={...visibility};else delete indicator.visibility;onSave(indicator);};
 return createPortal(<div className="modal-backdrop indicator-backdrop" onMouseDown={event=>{if(event.target===event.currentTarget)onClose();}} onKeyDown={event=>{
  event.stopPropagation();if(event.key==='Escape'){event.preventDefault();onClose();return;}if(event.key!=='Tab')return;const controls=form.current?.querySelectorAll<HTMLElement>('button:not(:disabled),input:not(:disabled),select:not(:disabled)');if(!controls?.length)return;const first=controls[0],last=controls[controls.length-1];if(event.shiftKey&&document.activeElement===first){event.preventDefault();last.focus();}else if(!event.shiftKey&&document.activeElement===last){event.preventDefault();first.focus();}
 }}><form ref={form} className="modal indicator-modal" role="dialog" aria-modal="true" aria-label={`${indicatorNames[type]} parameters`} onSubmit={event=>{event.preventDefault();submit();}}>
  <div className="modal-header"><h2>{indicatorNames[type]} parameters</h2><button type="button" aria-label="Close indicator parameters" onClick={onClose}>×</button></div>
  {scopeLabel&&<p className="indicator-description">{scopeLabel}</p>}
  <p className="indicator-description">{isCalendarRange(type)?'Intraday candles only. UTC days and Monday-start weeks. Open holds the first candle’s open; current close follows the latest observed close, including the live bar. Current extrema include this bar and earlier bars; previous values use the preceding available completed period. Day offsets use one completed day, never a rolling 48/72-hour range. Empty market days are skipped. Incomplete leading periods stay blank.':type==='ichimoku'?'Periods and displacement are measured in chart bars. The cloud projects forward by the displacement. Its thin dashed midpoint is (cloud top + cloud bottom) / 2 and follows the same projection.':type==='macd'?'MACD uses the close price and appears in a separate pane. Periods are measured in chart bars.':type==='low'||type==='high'?`The ${type==='low'?'lowest low':'highest high'} of the last N bars, including the current bar. Appears after a full period.`:'Calculated from candle close prices. The period is measured in chart bars.'}</p>
  {(fields[type]??[]).map(([key,label])=><label className="indicator-field" key={key}><span>{label}</span><input aria-label={label} type="number" min={key==='displacement'?0:1} max={key==='displacement'?500:2000} step="1" required value={values[key]??''} onChange={event=>{setValues({...values,[key]:event.target.value===''?undefined:Number(event.target.value)});setError('');}}/></label>)}
  {!!(indicatorComponents[type]??[]).length&&<fieldset className="indicator-visibility"><legend>Visible components</legend><p>Choose what appears on the chart. All periods still apply to the calculation.</p><div>{(indicatorComponents[type]??[]).map(({key,label})=><label key={key}><input type="checkbox" checked={visibility[key]!==false} onChange={event=>setVisibility(current=>{const next={...current};if(event.target.checked)delete next[key];else next[key]=false;return next;})}/><span>{label}</span></label>)}</div></fieldset>}
  <label className="indicator-field"><span>Color</span><input aria-label="Indicator color" type="color" value={color} onChange={event=>setColor(event.target.value)}/></label>
  {movingAverage&&<label className="indicator-field"><span>Line width</span><select aria-label="Line width" value={lineWidth} onChange={event=>{setLineWidth(Number(event.target.value) as IndicatorLineWidth);setError('');}}>{([1,2,3,4] as const).map(width=><option key={width} value={width}>{width} px</option>)}</select></label>}
  {error&&<p className="indicator-error" role="alert">{error}</p>}
  <div className="modal-actions"><button type="button" onClick={onClose}>Cancel</button><button className="primary" type="submit">OK</button></div>
 </form></div>,document.body);
}
