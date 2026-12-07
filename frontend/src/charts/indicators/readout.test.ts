import {describe,expect,it} from 'vitest';
import {formatIndicatorValue,indicatorOutputLabel,indicatorValueAt} from './readout';

describe('Indicator hover values',()=>{
 it('requires exact finite observations instead of borrowing a neighboring bar',()=>{
  const points=[{time:10,value:2},{time:30,value:4},{time:40,value:NaN}];
  expect(indicatorValueAt(points,30)).toBe(4);for(const time of [null,0,20,40,50])expect(indicatorValueAt(points,time)).toBeUndefined();
  expect(indicatorValueAt([],10)).toBeUndefined();
 });
 it('labels effective defaults and component arguments, including projected cloud shifts',()=>{
  expect(indicatorOutputLabel({id:'s',type:'sma',parameters:{}},'value')).toBe('SMA (20)');
  expect(indicatorOutputLabel({id:'m',type:'macd',parameters:{fast:3,slow:5,signal:2}},'signal')).toBe('MACD signal (3, 5, 2)');
  expect(indicatorOutputLabel({id:'i',type:'ichimoku',parameters:{conversion:3,base:5,spanB:7,displacement:2}},'midpoint')).toBe('Cloud midpoint (3, 5, 7; shift 2)');
 });
 it('keeps tiny values and meaningful precision instead of rounding indicators to the candle tick size',()=>{
  expect(formatIndicatorValue(undefined)).toBe('—');expect(formatIndicatorValue(0)).toBe('0');expect(formatIndicatorValue(1e-15)).toBe('0.000000000000001');expect(formatIndicatorValue(1234.56789)).toBe('1,234.56789');
 });
});
