import {describe,expect,it} from 'vitest';
import type {BarPrice} from 'lightweight-charts';
import type {Candle} from '../types';
import {referencePrice,referencePriceFormat} from './referencePrice';
const bar=(price:string):Candle=>({time:1,open:price,high:price,low:price,close:price,volume:'',volumeUnavailable:true,closed:true,quality:'authoritative',sourceRevision:1});
describe('Reference data price display',()=>{
 it('retains tiny crypto values and meaningful digits without an invented cent tick',()=>{
  expect(referencePrice('0.0000000000123456789')).toBe('0.0000000000123456789');
  expect(referencePrice('1234.567891')).toBe('1,234.567891');expect(referencePrice(undefined)).toBe('—');
  const format=referencePriceFormat([bar('0.0000000000123456789')]);expect(format.minMove).toBe(1e-19);expect(format.formatter(1.23456789e-11 as BarPrice)).toBe('1.23456789e-11');
 });
 it('adapts to price magnitude and uses a bounded format before history exists',()=>{
  expect(referencePriceFormat([bar('65000')]).minMove).toBe(.0001);
  expect(referencePriceFormat([]).minMove).toBe(1e-8);
 });
});
