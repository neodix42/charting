import type {IndicatorComponent,IndicatorConfig,IndicatorType} from '../types';

export const indicatorComponents:Record<IndicatorType,ReadonlyArray<{key:IndicatorComponent;label:string}>>={
 sma:[],ema:[],low:[],high:[],today_open:[],today_close:[],previous_day_open:[],previous_day_close:[],two_days_ago_open:[],two_days_ago_close:[],three_days_ago_open:[],three_days_ago_close:[],week_open:[],week_close:[],previous_week_open:[],previous_week_close:[],today_low:[],today_high:[],previous_day_low:[],previous_day_high:[],week_low:[],week_high:[],previous_week_low:[],previous_week_high:[],two_days_ago_low:[],two_days_ago_high:[],three_days_ago_low:[],three_days_ago_high:[],
 ichimoku:[
  {key:'conversion',label:'Show conversion line'},
  {key:'base',label:'Show base line'},
  {key:'spanA',label:'Show leading span A'},
  {key:'spanB',label:'Show leading span B'},
  {key:'lagging',label:'Show lagging line'},
  {key:'cloud',label:'Show cloud fill'},
  {key:'midpoint',label:'Show cloud midpoint'},
 ],
 macd:[
  {key:'macd',label:'Show MACD line'},
  {key:'signal',label:'Show signal line'},
  {key:'histogram',label:'Show histogram'},
  {key:'zero',label:'Show zero line'},
 ],
};

/** Omitted components are enabled by default, including newly added plots. */
export const indicatorComponentVisible=(config:IndicatorConfig,key:IndicatorComponent)=>config.visibility?.[key]!==false;
