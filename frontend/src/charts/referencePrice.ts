import type {PriceFormatCustom} from 'lightweight-charts';
import type {Candle} from '../types';

/** Reference prices have no advertised executable tick; keep meaningful digits. */
export function referencePrice(value:unknown):string{
 const number=Number(value);return Number.isFinite(number)?Number(number.toPrecision(10)).toLocaleString('en-US',{maximumSignificantDigits:10}):'—';
}
export function referencePriceFormat(bars:readonly Candle[]):PriceFormatCustom{
 let magnitude=Infinity;
 for(const bar of bars)for(const field of ['open','high','low','close'] as const){const value=Math.abs(Number(bar[field]));if(Number.isFinite(value)&&value>0)magnitude=Math.min(magnitude,value);}
 const exponent=Number.isFinite(magnitude)?Math.max(-308,Math.min(0,Math.floor(Math.log10(magnitude))-8)):-8;
 // Decimal parsing gives the same nearest representation on every engine;
 // exponentiation can differ by one ULP between JavaScript runtimes.
 return{type:'custom',minMove:Number(`1e${exponent}`),base:Number(`1e${-exponent}`),formatter:value=>Number(value.toPrecision(10)).toString()};
}
