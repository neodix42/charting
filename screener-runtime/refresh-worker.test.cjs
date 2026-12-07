'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs/promises');
const path=require('node:path');
const os=require('node:os');
const {createHash}=require('node:crypto');
const {parse}=require('csv-parse/sync');
const api=require('dukascopy-node');
const {refresh,recipesFor,closedBoundary}=require('./refresh-worker.cjs');
const {calculator,catalog}=require('./enrich-worker.cjs');

const header=['timestamp','open','high','low','close','volume'];
const day=86400000,start=Date.UTC(2024,0,1);
const row=(timestamp,price)=>[timestamp,price,price+1,price-1,price,10];
const csv=rows=>`${header.join(',')}\n${rows.map(value=>value.join(',')).join('\n')}\n`;
async function fixture(t,text){
  const directory=await fs.mkdtemp(path.join(os.tmpdir(),'cryptodesk-refresh-'));
  t.after(()=>fs.rm(directory,{recursive:true,force:true}));
  const input=path.join(directory,'input.csv'),output=path.join(directory,'output.csv');
  await fs.writeFile(input,text);
  return {input,output,symbol:'eurusd',timeframe:'d1',from:'2024-01-01'};
}
const read=async filename=>parse(await fs.readFile(filename,'utf8'),{columns:true});
const transport=fetcher=>({...api,BufferFetcher:class extends api.BufferFetcher{
  constructor(options){super({...options,fetcherFn:fetcher});}
}});

test('midpoint alone restores all custom Ichimoku periods and refreshes causal values',async t=>{
  const original=csv([row(start,10)]),request={...await fixture(t,original),requiredFields:['senkou_midpoint_4_2_3']};
  const recipes=await recipesFor(header,[],request.requiredFields,'d1');
  assert.deepEqual(recipes,[{indicator:'ichimoku',parameters:{conversion:4,base:2,spanB:3},source:'close'}]);
  await refresh(request,{now:start+6*day,emit:()=>{},download:async input=>{
    await fs.writeFile(input.output,csv(Array.from({length:6},(_,index)=>row(start+index*day,10+index*10))));
  }});
  const actual=await read(request.output);
  assert.deepEqual(actual.map(value=>value.senkou_midpoint_4_2_3),['','','','30','40','50']);
  assert.equal(await fs.readFile(request.input,'utf8'),original);
});

test('first refresh repairs an internal hole, revises overlap and enriches all appended rows using real public library decoding',async t=>{
  const original=`${header.join(',')},sma_2\n${row(start,10).join(',')},\n${row(start+2*day,50).join(',')},30\n`;
  const request=await fixture(t,original),events=[];
  let fetches=0;
  const result=await refresh(request,{now:start+3*day,emit:event=>events.push(event),pauseMs:0,api:transport(async url=>{
    fetches++;assert.match(url,/\/v1\/candles\/day\//);
    return Buffer.from(JSON.stringify({timestamp:start,shift:day,multiplier:1,open:10,high:11,low:9,close:10,
      times:[0,1,1],opens:[0,10,10],highs:[0,10,10],lows:[0,10,10],closes:[0,10,10],volumes:[10,10,10]}));
  })});
  assert.equal(fetches,1);
  assert.equal(result.rows,3);assert.equal(result.addedRows,1);assert.equal(result.updatedRows,1);
  assert.equal(await fs.readFile(request.input,'utf8'),original);
  const actual=await read(request.output);
  assert.deepEqual(actual.map(value=>Number(value.close)),[10,20,30]);
  assert.deepEqual(actual.map(value=>value.sma_2),['','15','25']);
  assert.deepEqual(result.recipes,[{indicator:'sma',parameters:{period:2},source:'close'}]);
  assert.equal(result.firstTimestamp,start);assert.equal(result.lastTimestamp,start+2*day);
  assert.equal(result.checkedThrough,start+3*day);
  assert.equal(events.at(-1).type,'done');
});

test('all 68 indicator, time and range field headers can migrate their complete applied recipes and reproduce columns',async()=>{
  for(const definition of catalog.indicators){
    const original=await calculator({indicator:definition.id,source:'auto'},header,'h1');
    const recipes=await recipesFor([...header,...original.columns],[],[],'h1');
    const restored=(await Promise.all(recipes.map(recipe=>calculator(recipe,header,'h1')))).flatMap(value=>value.columns);
    assert.ok(original.columns.every(column=>restored.includes(column)),definition.id);
    const required=await recipesFor(header,[],original.columns,'h1');
    const ensured=(await Promise.all(required.map(recipe=>calculator(recipe,header,'h1')))).flatMap(value=>value.columns);
    assert.ok(original.columns.every(column=>ensured.includes(column)),`${definition.id}: missing required columns`);
  }
  const tick=['timestamp','askPrice','bidPrice','askVolume','bidVolume'];
  for(const source of ['auto','askprice']){
    const initial=await calculator({indicator:'macd',parameters:{fast:3,slow:5,signal:2},source},tick);
    const recipes=await recipesFor([...tick,...initial.columns]);
    const restored=(await Promise.all(recipes.map(recipe=>calculator(recipe,tick)))).flatMap(value=>value.columns);
    assert.deepEqual(restored,initial.columns);
  }
  const scientific=await calculator({indicator:'alma',parameters:{period:3,offset:1e-7,sigma:6},source:'close'},header);
  assert.deepEqual(scientific.columns,['alma_3_1e-7_6']);
  assert.deepEqual(await recipesFor([...header,...scientific.columns]),[{indicator:'alma',parameters:{period:3,offset:1e-7,sigma:6},source:'close'}]);
});

test('refresh restores required condition fields, fills missing bars and recalculates every output before publishing',async t=>{
  const original=`${header.join(',')},ema_2\n${row(start,10).join(',')},\n${row(start+2*day,50).join(',')},30\n`;
  const asOf=start+3*day+12345,request={...await fixture(t,original),asOf,requiredFields:['weekday','kijun_2','sma_2','close']};
  let endpoint;
  const result=await refresh(request,{emit:()=>{},download:async input=>{
    endpoint=input.to;
    await fs.writeFile(input.output,csv([row(start,10),row(start+day,20),row(start+2*day,30),row(start+3*day,40)]));
  }});
  const actual=await read(request.output);
  assert.equal(endpoint,new Date(asOf).toISOString());
  assert.equal(result.checkedThrough,asOf);assert.equal(result.lastTimestamp,start+2*day);
  assert.equal(result.addedRows,1);assert.equal(result.updatedRows,1);
  assert.deepEqual(actual.map(value=>Number(value.close)),[10,20,30]);
  assert.deepEqual(actual.map(value=>value.weekday),['1','2','3']);
  assert.deepEqual(actual.map(value=>value.kijun_2),['','15','25']);
  assert.deepEqual(actual.map(value=>value.sma_2),['','15','25']);
  assert.deepEqual(new Set(result.recipes.map(value=>value.indicator)),new Set(['ema','weekday','kijun','sma']));
  assert.equal(await fs.readFile(request.input,'utf8'),original);
});

test('unknown or invalid required condition fields fail before provider access and preserve the input',async t=>{
  const original=csv([row(start,10)]),request=await fixture(t,original);
  for(const requiredFields of [['unknown_17'],['weekday',null],Array(513).fill('weekday')]){
    await assert.rejects(refresh({...request,requiredFields},{now:start+day,emit:()=>{},download:()=>assert.fail('invalid field reached the provider')}),/Required condition fields|unrecognized derived column/);
    assert.equal(await fs.readFile(request.input,'utf8'),original);
    await assert.rejects(fs.stat(request.output),{code:'ENOENT'});
  }
});

test('tick companions retain bid-price inputs while adding required indicators and time fields',async t=>{
  const tickHeader='timestamp,askPrice,bidPrice,askVolume,bidVolume';
  const original=`${tickHeader}\n${start},2,1,10,20\n`;
  const request={...await fixture(t,original),timeframe:'tick',requiredFields:['bidprice','weekday','sma_2_bidprice']};
  await refresh(request,{now:start+1000,emit:()=>{},download:async input=>{
    await fs.writeFile(input.output,`${tickHeader}\n${start},2,1,10,20\n${start+500},4,3,10,20\n`);
  }});
  const actual=await read(request.output);
  assert.deepEqual(actual.map(value=>value.bidPrice),['1','3']);
  assert.deepEqual(actual.map(value=>value.weekday),['1','1']);
  assert.deepEqual(actual.map(value=>value.sma_2_bidprice),['','2']);
  assert.equal(await fs.readFile(request.input,'utf8'),original);
});

test('the batch execution cutoff controls the download endpoint, newest closed bar and appended indicator values',async t=>{
  const original=`${header.join(',')},sma_2\n${row(start,10).join(',')},\n`;
  const asOf=start+3*day+12345;
  const request={...await fixture(t,original),asOf};
  let endpoint;
  const result=await refresh(request,{emit:()=>{},download:async input=>{
    endpoint=input.to;
    await fs.writeFile(input.output,csv([row(start,10),row(start+day,20),row(start+2*day,30),row(start+3*day,40)]));
  }});
  assert.equal(endpoint,new Date(asOf).toISOString());
  assert.equal(result.checkedThrough,asOf);
  assert.equal(result.lastTimestamp,start+2*day);
  assert.equal(result.addedRows,2);
  assert.deepEqual((await read(request.output)).map(value=>value.sma_2),['','15','25']);
  assert.equal(await fs.readFile(request.input,'utf8'),original);
});

test('invalid execution cutoffs fail before scanning or downloading data',async t=>{
  const request=await fixture(t,csv([row(start,10)]));
  for(const asOf of [-1,NaN,Infinity,1.25,'2024-01-01',8640000000000001]){
    await assert.rejects(refresh({...request,asOf},{emit:()=>{},download:()=>assert.fail('invalid cutoff reached transport')}),/Refresh cutoff/);
  }
});

test('verified coverage fetches bounded overlap only, preserves earlier data and does not add an open candle',async t=>{
  const request={...await fixture(t,csv([row(start,10),row(start+day,20),row(start+2*day,30),row(start+3*day,40)])),coverageVerified:true};
  request.coverageDigest=createHash('sha256').update(await fs.readFile(request.input)).digest('hex');
  let seen;
  const result=await refresh(request,{now:start+4*day+day/2,emit:()=>{},download:async input=>{
    seen=input;
    await fs.writeFile(input.output,csv([row(start+day,20),row(start+2*day,30),row(start+3*day,40),row(start+4*day,50)]));
  }});
  assert.equal(seen.from,new Date(start+day).toISOString());
  assert.equal(seen.sourceBatchSize,1,'refresh must fetch only one source at a time');
  assert.equal(result.rows,4);assert.equal(result.addedRows,0);
  assert.equal((await read(request.output))[0].close,'10');
});

test('a changed CSV digest invalidates coverage even when a saved size and modification time are reused',async t=>{
  const request={...await fixture(t,csv([row(start,10),row(start+3*day,40)])),coverageVerified:true,coverageDigest:'0'.repeat(64)};
  let seen;
  await refresh(request,{now:start+4*day,emit:()=>{},download:async input=>{seen=input;await fs.writeFile(input.output,csv([row(start,10),row(start+day,20),row(start+2*day,30),row(start+3*day,40)]));}});
  assert.equal(seen.from,new Date(start).toISOString());
  assert.equal((await read(request.output)).length,4);
});

test('an already present incomplete candle is revised while a newly supplied open candle is excluded',async t=>{
  for(const alreadyPresent of [false,true]){
    const rows=[row(start,10),...(alreadyPresent?[row(start+day,15)]:[])];
    const request=await fixture(t,csv(rows));
    const result=await refresh(request,{now:start+day+day/2,emit:()=>{},download:async input=>fs.writeFile(input.output,csv([row(start,10),row(start+day,20)]))});
    const actual=await read(request.output);
    assert.equal(result.rows,alreadyPresent?2:1);
    assert.equal(result.updatedRows,alreadyPresent?1:0);
    if(alreadyPresent)assert.equal(actual[1].close,'20');
  }
});

test('repeat refresh is idempotent and tick multiplicities survive same-timestamp merges',async t=>{
  const tickHeader='timestamp,askPrice,bidPrice,askVolume,bidVolume,sma_2_bidprice';
  const original=`${tickHeader}\n${start},12,10,3,4,\n${start},12,10,3,4,10\n${start},13,11,3,4,10.5\n`;
  let request={...await fixture(t,original),timeframe:'tick'};
  const downloaded=`timestamp,askPrice,bidPrice,askVolume,bidVolume\n${start},12,10,3,4\n${start},12,10,3,4\n${start},13,11,3,4\n${start},14,12,3,4\n${start+1},15,13,3,4\n`;
  const download=async input=>fs.writeFile(input.output,downloaded);
  const initial=await refresh(request,{now:start+1000,download,emit:()=>{}});
  assert.equal(initial.rows,5);assert.equal(initial.addedRows,2);
  const actual=await read(request.output);
  assert.deepEqual(actual.map(value=>value.sma_2_bidprice),['','10','10.5','11.5','12.5']);
  request={...request,input:request.output,output:path.join(path.dirname(request.output),'second.csv'),coverageVerified:true,coverageDigest:initial.checksum,recipes:initial.recipes};
  const second=await refresh(request,{now:start+1000,download,emit:()=>{}});
  assert.equal(second.rows,5);assert.equal(second.addedRows,0);
  assert.equal(await fs.readFile(request.input,'utf8'),await fs.readFile(request.output,'utf8'));
});

test('Refresh migrates mixed calendar and SMA columns and populates appended Sunday-to-Monday rows',async t=>{
  const sunday=Date.UTC(2023,11,31,23,59),monday=sunday+60000;
  const original=`${header.join(',')},sma_2,weekday,hour\n${row(sunday,10).join(',')},,7,23\n`;
  const request={...await fixture(t,original),timeframe:'m1',from:'2023-12-31'};
  const download=async input=>fs.writeFile(input.output,csv([row(sunday,10),row(monday,20),row(monday+60000,30)]));
  const result=await refresh(request,{now:monday+180000,download,emit:()=>{}});
  assert.equal(result.addedRows,2);assert.equal(result.rows,3);
  assert.deepEqual(result.columns,['sma_2','weekday','hour']);
  assert.deepEqual(result.recipes.map(recipe=>recipe.indicator),['sma','weekday','hour']);
  assert.ok(result.recipes.filter(recipe=>recipe.indicator!=='sma').every(recipe=>recipe.source==='auto'&&Object.keys(recipe.parameters).length===0));
  const actual=parse(await fs.readFile(request.output),{columns:true});
  assert.deepEqual(actual.map(value=>[value.sma_2,value.weekday,value.hour]),[['','7','23'],['15','1','0'],['25','1','0']]);
  assert.equal(await fs.readFile(request.input,'utf8'),original);
  const repeat={...request,input:request.output,output:path.join(path.dirname(request.output),'again.csv'),recipes:result.recipes,coverageVerified:true,coverageDigest:result.checksum};
  const again=await refresh(repeat,{now:monday+180000,download,emit:()=>{}});
  assert.equal(again.addedRows,0);assert.equal(again.recipes.length,3);
  assert.equal(await fs.readFile(repeat.output,'utf8'),await fs.readFile(request.output,'utf8'));
});

test('market closures with no new provider rows preserve history and still replay indicators',async t=>{
  const request=await fixture(t,`${header.join(',')},sma_2\n${row(start,10).join(',')},old\n${row(start+day,20).join(',')},old\n`);
  const result=await refresh(request,{now:start+3*day,emit:()=>{},download:async()=>{throw Error('Dukascopy returned no rows for this symbol and date range.');}});
  assert.equal(result.rows,2);assert.equal(result.addedRows,0);
  assert.equal(result.checkedThrough,start+3*day);
  assert.deepEqual((await read(request.output)).map(value=>value.sma_2),['','15']);
});

test('valid empty daily and hourly provider JSON preserves enriched history and verifies the checked closure',async t=>{
  for(const timeframe of ['d1','h1'])await t.test(timeframe,async t=>{
    const duration=timeframe==='d1'?day:3600000;
    const original=`${header.join(',')},sma_2\n${row(start,10).join(',')},\n${row(start+duration,20).join(',')},15\n`;
    const request={...await fixture(t,original),timeframe},events=[];
    let fetches=0;
    const result=await refresh(request,{now:start+3*duration,pauseMs:0,emit:event=>events.push(event),api:transport(async url=>{
      fetches++;assert.match(url,timeframe==='d1'?/\/candles\/day\//:/\/candles\/hour\//);
      return Buffer.from(JSON.stringify({timestamp:start,shift:duration,multiplier:1,open:10,high:11,low:9,close:10,
        times:[],opens:[],highs:[],lows:[],closes:[],volumes:[]}));
    })});
    assert.equal(fetches,1,'the real downloader must receive the valid empty wire response');
    assert.equal(result.rows,2);assert.equal(result.addedRows,0);assert.equal(result.updatedRows,0);
    assert.equal(await fs.readFile(request.input,'utf8'),original);
    assert.equal(await fs.readFile(request.output,'utf8'),original);
    assert.deepEqual(result.recipes,[{indicator:'sma',parameters:{period:2},source:'close'}]);
    assert.deepEqual(result.coverage,[{from:start,to:start+3*duration}]);
    assert.equal(result.checkedThrough,start+3*duration);
    assert.equal(result.lastTimestamp,start+duration,'an empty interval cannot invent its missing candle');
    assert.equal(events.at(-1).type,'done');
  });
});

test('refresh keeps valid older bars when the newest yearly response contains valid empty candle arrays',async t=>{
  const previous=Date.UTC(2023,11,30),next=previous+day;
  const original=`${header.join(',')},sma_2\n${row(previous,10).join(',')},\n`;
  const request={...await fixture(t,original),from:'2023-12-30'},seen=[];
  const result=await refresh(request,{now:start+2*day,pauseMs:0,emit:()=>{},api:transport(async url=>{
    seen.push(url);
    const empty=url.endsWith('/2024');
    return Buffer.from(JSON.stringify({timestamp:empty?start:next,shift:day,multiplier:1,open:20,high:21,low:19,close:20,
      times:empty?[]:[0],opens:empty?[]:[0],highs:empty?[]:[0],lows:empty?[]:[0],closes:empty?[]:[0],volumes:empty?[]:[10]}));
  })});
  assert.equal(seen.length,2);assert.ok(seen[0].endsWith('/2023'));assert.ok(seen[1].endsWith('/2024'));
  const actual=await read(request.output);
  assert.deepEqual(actual.map(value=>Number(value.timestamp)),[previous,next]);
  assert.deepEqual(actual.map(value=>value.sma_2),['','15']);
  assert.equal(result.addedRows,1);assert.equal(result.rows,2);
  assert.equal(result.lastTimestamp,next);assert.equal(result.checkedThrough,start+2*day);
  assert.equal(await fs.readFile(request.input,'utf8'),original);
});

test('unknown derived columns, invalid recipes and transport errors leave the source unchanged',async t=>{
  for(const mode of ['unknown','network','bad-recipe']){
    const original=mode==='unknown'?`${header.join(',')},unknown_indicator\n${row(start,10).join(',')},42\n`:csv([row(start,10)]);
    const request=await fixture(t,original);
    if(mode==='bad-recipe')request.recipes=[{indicator:'script',parameters:{}}];
    await assert.rejects(refresh(request,{now:start+day,emit:()=>{},download:async()=>{throw Error('Public endpoint HTTP 403');}}),mode==='unknown'?/unrecognized derived/:mode==='network'?/HTTP 403/:/Unsupported/);
    assert.equal(await fs.readFile(request.input,'utf8'),original);
  }
});

test('future timestamps and malformed original market data cannot be marked as verified',async t=>{
  for(const text of [csv([row(start+day,10)]),csv([[start,10,9,11,10,1]]),csv([[start,10,11,9,'',1]])]){
    const request=await fixture(t,text);
    await assert.rejects(refresh(request,{now:start+1000,emit:()=>{},download:async()=>assert.fail('invalid history reached transport')}),/future timestamps|OHLC bounds|non-finite/);
    assert.equal(await fs.readFile(request.input,'utf8'),text);
  }
});

test('closed boundaries use UTC month transitions and exact daily/minute intervals',()=>{
  assert.equal(closedBoundary(Date.UTC(2024,2,15),'mn1'),Date.UTC(2024,2,1));
  assert.equal(closedBoundary(start+123456,'m1'),start+120000);
  assert.equal(closedBoundary(start+123456,'d1'),start);
});

test('Refresh recovers Low/High recipes from columns and replays them on merged candles',async()=>{
  const recipes=await recipesFor([...header,'low_3','high_3']);
  assert.deepEqual(recipes,[{indicator:'low',parameters:{period:3},source:'auto'},{indicator:'high',parameters:{period:3},source:'auto'}]);
  for(const recipe of recipes){
    const calculate=await calculator(recipe,header,'h1');
    const values=[10,4,20,15,12].map((price,i)=>calculate.next(row(start+i*day,price).map(String),i+2)[0]);
    assert.deepEqual(values,recipe.indicator==='low'?['','','3','3','11']:['','','21','21','21']);
  }
});
