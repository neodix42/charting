import {expect,it,vi} from 'vitest';
import {initialScreenerView,normalizeScreenerView,ScreenerViewWriter,syntheticSourceLabel} from '../workspace/screenerView';

it('serializes durable Screener choices and flushes the latest symbols, period and category states',async()=>{
 let release!:()=>void;const first=new Promise<void>(resolve=>{release=resolve;});
 const persist=vi.fn(async value=>{if(persist.mock.calls.length===1)await first;return value;});
 const writer=new ScreenerViewWriter(persist,()=>{}),view=initialScreenerView();
 writer.edit({...view,symbols:['btcusd']});writer.edit({...view,symbols:['ethusd'],timeframe:'m15'});writer.edit({...view,symbols:['btcusd','ethusd'],timeframe:'h4',concurrency:7,collapsedCategories:['Bonds']});
 expect(persist).toHaveBeenCalledTimes(1);const flushed=writer.flush();release();await flushed;
 expect(persist).toHaveBeenCalledTimes(2);expect(persist.mock.calls[1][0]).toMatchObject({symbols:['btcusd','ethusd'],timeframe:'h4',concurrency:7,collapsedCategories:['Bonds']});
});

it('retains a failed latest selection so controlled close can retry instead of losing it',async()=>{
 const error=vi.fn(),persist=vi.fn().mockRejectedValueOnce(Error('disk full')).mockImplementation(async value=>value);
 const writer=new ScreenerViewWriter(persist,error),view={...initialScreenerView(),timeframe:'m1'};
 writer.edit(view);await expect(writer.flush()).rejects.toThrow('disk full');await writer.flush();
 expect(error).toHaveBeenCalled();expect(persist.mock.calls[1][0]).toEqual(view);
});

it('preserves legacy worker metadata without forcing serial downloads or changing saved selections',async()=>{
 const original={...initialScreenerView(),symbols:['btcusd','ethusd'],timeframe:'h4',from:'2021-01-01',to:'2024-01-01',concurrency:20,collapsedCategories:['Bonds','Forex']};
 const normalized=normalizeScreenerView(original);
 expect(normalized).toEqual(original);expect(original.concurrency).toBe(20);
 const persist=vi.fn(async value=>value),writer=new ScreenerViewWriter(persist,()=>{});
 writer.edit(original);await writer.flush();expect(persist).toHaveBeenCalledWith(normalized);
 expect(initialScreenerView().concurrency).toBe(5);
});

it('normalizes invalid compatibility worker counts without aliasing saved symbol selections',()=>{
 for(const concurrency of [0,-1,21,1.5,NaN]){
  const original={...initialScreenerView(),symbols:['btcusd'],concurrency},normalized=normalizeScreenerView(original);
  expect(normalized.concurrency).toBe(5);normalized.symbols.push('ethusd');expect(original.symbols).toEqual(['btcusd']);
 }
});

it('defaults legacy views to Dukascopy and durably keeps an intentionally empty Hyperliquid selection',async()=>{
 const legacy={symbols:['btcusd'],timeframe:'d1',from:'2024-01-01',to:'2024-02-01',concurrency:5,collapsedCategories:[]};
 expect(normalizeScreenerView(legacy).dataSource).toBe('dukascopy');
 const value={...legacy,dataSource:'hyperliquid' as const,hyperliquidSymbols:[],hyperliquidSelectionInitialized:true};
 const persist=vi.fn(async view=>view),writer=new ScreenerViewWriter(persist,()=>{});
 writer.edit(value);await writer.flush();expect(persist).toHaveBeenCalledWith({...value,syntheticSource:'h1-close'});
 expect(value.symbols).toEqual(['btcusd']);
});

it('defaults new and saved-view submissions to fast observations while preserving selected tick mode and legacy job labels',async()=>{
 expect(initialScreenerView().syntheticSource).toBe('h1-close');
 const legacy={...initialScreenerView(),syntheticSource:undefined};
 expect(normalizeScreenerView(legacy).syntheticSource).toBe('h1-close');
 expect(legacy.syntheticSource).toBeUndefined();
 const persist=vi.fn(async value=>value),writer=new ScreenerViewWriter(persist,()=>{});
 writer.edit({...legacy,syntheticSource:'ticks'});await writer.flush();
 expect(persist.mock.calls[0][0].syntheticSource).toBe('ticks');
 expect(syntheticSourceLabel(undefined)).toBe('Tick observations');
 expect(syntheticSourceLabel('ticks')).toBe('Tick observations');
 expect(syntheticSourceLabel('h1-close')).toBe('Fast hourly observations');
});

it('keeps All data sources and three independent selections across durable saves without aliasing',async()=>{
 const value={...initialScreenerView(),dataSource:'all' as const,symbols:['eurusd'],hyperliquidSymbols:['hyperliquid-spot'+'a'.repeat(64)],hyperliquidSelectionInitialized:true,freecryptoapiSymbols:['freecryptoapi-btc'],freecryptoapiSelectionInitialized:true,collapsedCategories:['Forex']};
 const persist=vi.fn(async view=>view),writer=new ScreenerViewWriter(persist,()=>{});
 writer.edit(value);await writer.flush();expect(persist.mock.calls[0][0]).toEqual(value);
 const normalized=normalizeScreenerView(value);normalized.symbols.push('btcusd');normalized.hyperliquidSymbols!.length=0;normalized.freecryptoapiSymbols!.length=0;
 expect(value.symbols).toEqual(['eurusd']);expect(value.hyperliquidSymbols).toHaveLength(1);expect(value.freecryptoapiSymbols).toHaveLength(1);expect(normalized.dataSource).toBe('all');
});

it('retains a selected FreeCryptoAPI source and intentionally empty selection without falling back to Dukascopy',()=>{
 const value={...initialScreenerView(),dataSource:'freecryptoapi' as const,freecryptoapiSymbols:[],freecryptoapiSelectionInitialized:true};
 expect(normalizeScreenerView(value)).toMatchObject({dataSource:'freecryptoapi',freecryptoapiSymbols:[],freecryptoapiSelectionInitialized:true});
});
