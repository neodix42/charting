import {test,expect,type Page} from '@playwright/test';
import {openTestApp,reloadTestApp} from './helpers/testApp';

const fakeKey='explicit-test-freecryptoapi-key';
async function settings(page:Page){
 await page.getByRole('button',{name:'Open settings',exact:true}).click();
 await page.getByRole('tab',{name:'FreeCryptoAPI',exact:true}).click();
 const form=page.getByRole('form',{name:'FreeCryptoAPI settings',exact:true});
 await expect(form.getByLabel('FreeCryptoAPI API key',{exact:true})).toBeEnabled();return form;
}
async function configure(page:Page){const form=await settings(page);await form.getByLabel('FreeCryptoAPI API key',{exact:true}).fill(fakeKey);await form.getByRole('button',{name:'Save API key',exact:true}).click();await expect(form.getByText('FreeCryptoAPI API key saved.',{exact:true})).toBeVisible();await page.getByRole('button',{name:'Close settings',exact:true}).click();}

test('FreeCryptoAPI settings keep the API key private and expose explicit save, test and removal',async({page})=>{
 await openTestApp(page);expect(await page.evaluate(()=>(window as any).__testFreeCryptoAPICalls())).toEqual({reads:0,writes:0,tests:0});
 let form=await settings(page);const input=form.getByLabel('FreeCryptoAPI API key',{exact:true});
 await expect(input).toHaveAttribute('type','password');await expect(form.getByText('No API key configured.',{exact:true})).toBeVisible();
 await input.fill(fakeKey);await form.getByRole('button',{name:'Save API key',exact:true}).click();await expect(input).toHaveValue('');await expect(form.getByText('API key configured.',{exact:true})).toBeVisible();
 expect(await page.evaluate(()=>JSON.stringify((window as any).__testWorkspace()))).not.toContain(fakeKey);
 expect(await page.evaluate(()=>window.go!.main!.App!.GetFreeCryptoAPISettings())).toEqual({configured:true});
 await form.getByRole('button',{name:'Test connection',exact:true}).click();await expect(form.getByText('FreeCryptoAPI connection verified.',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Close settings',exact:true}).click();await reloadTestApp(page);form=await settings(page);
 await expect(form.getByLabel('FreeCryptoAPI API key',{exact:true})).toHaveValue('');await expect(form.getByText('API key configured.',{exact:true})).toBeVisible();
 await form.getByRole('button',{name:'Remove API key',exact:true}).click();await expect(form.getByText('No API key configured.',{exact:true})).toBeVisible();await expect(form.getByRole('button',{name:'Test connection',exact:true})).toBeDisabled();
 expect(await page.evaluate(()=>window.go!.main!.App!.GetFreeCryptoAPISettings())).toEqual({configured:false});
});

test('missing or unreadable FreeCryptoAPI credentials never block the other data sources',async({page})=>{
 await openTestApp(page);const chart=page.getByTestId('chart-cell');await chart.getByRole('combobox',{name:'Exchange',exact:true}).selectOption('freecryptoapi');await expect(chart.locator('.chart-message')).toContainText('Configure an API key');
 await chart.getByRole('combobox',{name:'Exchange',exact:true}).selectOption('binance');await expect(chart.getByLabel('OHLCV',{exact:true})).toContainText(/C\s+[\d,.]+/);
 await page.evaluate(()=>(window as any).__testFreeCryptoAPIErrors({read:true}));await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Downloader',exact:true}).click();
 await expect(page.getByRole('region',{name:'Dukascopy instruments',exact:true})).toBeVisible();await expect(page.getByRole('checkbox',{name:'Select all symbols',exact:true})).toBeEnabled();
 await expect(page.locator('.screener-error')).toHaveCount(0);
});

test('closing settings waits for a pending key save and save errors preserve the configured key',async({page})=>{
 await openTestApp(page);await configure(page);const form=await settings(page);
 await page.evaluate(()=>(window as any).__testHoldFreeCryptoAPISaves());await form.getByLabel('FreeCryptoAPI API key',{exact:true}).fill('explicit-replacement-key');await form.getByRole('button',{name:'Save API key',exact:true}).click();
 await page.getByRole('button',{name:'Close settings',exact:true}).click();await expect(page.getByRole('dialog',{name:'Workspace settings',exact:true})).toBeVisible();
 await page.evaluate(()=>(window as any).__testReleaseFreeCryptoAPISaves());await expect(page.getByRole('dialog',{name:'Workspace settings',exact:true})).toHaveCount(0);
 const reopened=await settings(page);await page.evaluate(()=>(window as any).__testFreeCryptoAPIErrors({save:true}));await reopened.getByLabel('FreeCryptoAPI API key',{exact:true}).fill('explicit-failed-replacement');await reopened.getByRole('button',{name:'Save API key',exact:true}).click();
 await expect(reopened.getByRole('alert')).toContainText('Saved credentials were preserved.');expect(await page.evaluate(()=>window.go!.main!.App!.GetFreeCryptoAPISettings())).toEqual({configured:true});
 await expect(reopened.getByText('API key configured.',{exact:true})).toBeVisible();await expect(reopened).not.toContainText('explicit-failed-replacement');
});

test('FreeCryptoAPI is a persisted crypto USD chart source with no executable bid/ask or trading',async({page})=>{
 await openTestApp(page);await configure(page);const chart=page.getByTestId('chart-cell');
 await chart.getByRole('combobox',{name:'Exchange',exact:true}).selectOption('freecryptoapi');
 await expect(chart.getByRole('button',{name:'Select instrument',exact:true})).toContainText('BTC/USD');
 await expect(chart.getByText('Aggregated USD prices · No executable Bid/Ask or volume',{exact:true})).toBeVisible();await expect(chart.getByRole('button',{name:'Toggle volume',exact:true})).toBeDisabled();
 await chart.getByRole('button',{name:'Select instrument',exact:true}).click();await expect(chart.getByText(/Daily candles follow Europe\/Istanbul days/)).toBeVisible();await chart.getByRole('button',{name:'ETH/USD Spot',exact:true}).click();
 await expect(chart.getByRole('button',{name:'Select instrument',exact:true})).toContainText('ETH/USD');
 await chart.getByTestId('chart-canvas').click({button:'right',position:{x:350,y:180}});await expect(page.getByRole('menuitem',{name:/Buy at market/})).toHaveCount(0);
 await expect(page.getByRole('button',{name:'All changes saved',exact:true})).toBeVisible();await reloadTestApp(page);
 await expect(page.getByTestId('chart-cell').getByRole('combobox',{name:'Exchange',exact:true})).toHaveValue('freecryptoapi');
 expect((await page.evaluate(()=>(window as any).__testWorkspace())).tabs[0].charts[0]).toMatchObject({exchange:'freecryptoapi',market:'spot',instrument:'ETH'});
});

test('FreeCryptoAPI preserves tiny reference prices in OHLC and the native price axis without an invented cent tick',async({page})=>{
 await openTestApp(page);await configure(page);const chart=page.getByTestId('chart-cell');await chart.getByRole('combobox',{name:'Exchange',exact:true}).selectOption('freecryptoapi');
 await expect(chart.getByRole('button',{name:'Select instrument',exact:true})).toContainText('BTC/USD');
 await page.evaluate(()=>{
  const original=CanvasRenderingContext2D.prototype.fillText;(window as any).__testFreeAxis=[];
  CanvasRenderingContext2D.prototype.fillText=function(text,x,y,maxWidth){if(text==='1.23456789e-11')(window as any).__testFreeAxis.push(text);if(maxWidth===undefined)original.call(this,text,x,y);else original.call(this,text,x,y,maxWidth);};
  const subscription=(window as any).__testSubscriptions()[0],end=(window as any).__testChartGaps()[0].latestTime,price=1.23456789e-11;
  (window as any).__testPublish({...subscription,revision:subscription.revision+1,kind:'bars',bars:Array.from({length:100},(_,index)=>({time:end-(99-index)*3600,open:price,high:price,low:price,close:price,volume:'',volumeUnavailable:true,closed:index!==99,quality:'authoritative',sourceRevision:2}))});
 });
 await expect(chart.getByLabel('OHLCV',{exact:true}).locator('span').filter({hasText:/^C\s/}).locator('b')).toHaveText('0.0000000000123456789');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testFreeAxis.length)).toBeGreaterThan(0);
 await expect(chart.getByLabel('OHLCV',{exact:true})).not.toContainText('V 0');
});

test('FreeCryptoAPI downloads, combined selections, prefixed file enrichment and Analysis stay source-isolated',async({page})=>{
 await openTestApp(page);await configure(page);
 await page.evaluate(()=>(window as any).__testSetEnrichmentFiles([{id:'free-file',dataSource:'freecryptoapi',name:'freecryptoapi_btc-d1-2026-01-01-2026-02-01.csv',symbol:'freecryptoapi-btc',timeframe:'d1',fields:['timestamp','open','high','low','close','sma_3'],bytes:2048},{id:'duka-file',name:'eurusd-d1.csv',symbol:'eurusd',timeframe:'d1',fields:['timestamp','open','high','low','close'],bytes:1024}]));
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Downloader',exact:true}).click();
 await page.getByLabel('Download data source',{exact:true}).selectOption('freecryptoapi');await expect(page.getByLabel('Selected symbol count',{exact:true})).toHaveText('2 / 2 selected');
 await expect(page.getByLabel('Download timeframe',{exact:true}).locator('option')).toContainText(['m1','m5','m15','h1','h4','d1','w1']);
 await page.getByRole('button',{name:'Download 2 symbols',exact:true}).click();expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toMatchObject({dataSource:'freecryptoapi',symbols:['freecryptoapi-btc','freecryptoapi-eth']});
 await page.getByRole('button',{name:'Cancel downloads',exact:true}).click();await page.getByLabel('Download data source',{exact:true}).selectOption('all');await page.getByRole('checkbox',{name:'Select all symbols',exact:true}).check();
 await expect(page.getByLabel('Selected data sources',{exact:true})).toContainText('FreeCryptoAPI: 2 selected');await page.getByRole('button',{name:'Download 9 symbols',exact:true}).click();
 expect((await page.evaluate(()=>(window as any).__testScreenerRequest())).sourceSelections.map((item:any)=>item.dataSource)).toEqual(['dukascopy','hyperliquid','freecryptoapi']);await page.getByRole('button',{name:'Cancel downloads',exact:true}).click();
 await page.getByRole('tab',{name:'Enrichment',exact:true}).click();await page.getByLabel('Enrichment data source',{exact:true}).selectOption('freecryptoapi');
 await expect(page.locator('.enrichment-files tbody tr')).toHaveCount(1);await expect(page.locator('.enrichment-files')).toContainText('freecryptoapi_btc-d1');await expect(page.locator('.enrichment-files')).not.toContainText('eurusd-d1');
 await page.getByRole('tab',{name:'Analysis',exact:true}).click();await page.getByLabel('Analysis data source',{exact:true}).selectOption('freecryptoapi');
 await expect(page.getByLabel('Condition 1 left field',{exact:true}).locator('option[value="sma_3"]')).toHaveCount(1);
 await page.getByLabel('Condition 1 left field',{exact:true}).selectOption('sma_3');await page.getByRole('button',{name:'Save as new',exact:true}).click();const save=page.getByRole('dialog',{name:'Save condition',exact:true});await save.getByLabel('Condition name',{exact:true}).fill('Free crypto rule');await save.getByRole('button',{name:'Save condition',exact:true}).click();await expect(save).toHaveCount(0);
 expect((await page.evaluate(()=>(window as any).__testSavedAnalysisConditions()))[0].request.dataSource).toBe('freecryptoapi');
 await reloadTestApp(page);await page.getByRole('tab',{name:'Screener',exact:true}).click();await expect(page.getByLabel('Analysis data source',{exact:true})).toHaveValue('freecryptoapi');
});

test('FreeCryptoAPI defaults to all assets and ranks, selects and downloads only the chosen market-cap scope',async({page})=>{
 await openTestApp(page);await configure(page);
 const expectedRanking=await page.evaluate(()=>{
  const api=window.go!.main!.App!,getCatalog=api.GetScreenerCatalogForSource;
  const instruments=Array.from({length:110},(_,index)=>{
   const number=String(index+1).padStart(3,'0');
   return {id:`freecryptoapi-asset${number}`,nativeId:`ASSET${number}`,market:'spot',name:`Asset ${number}`,earliestDate:''};
  });
  const ranked=instruments.map(instrument=>instrument.id).reverse(),limits:number[]=[];
  api.GetScreenerCatalogForSource=async source=>source==='freecryptoapi'?{...await getCatalog(source),groups:[{name:'Cryptocurrencies',instruments}]}:getCatalog(source);
  api.GetFreeCryptoAPIMarketRanks=async limit=>{limits.push(limit);return ranked.slice(0,limit);};
  (window as any).__testRankLimits=()=>[...limits];
  (window as any).__testSetScreener({downloadedSymbols:['freecryptoapi-asset001','freecryptoapi-asset108']});
  return ranked;
 });
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Downloader',exact:true}).click();
 const dukaCrypto=page.getByRole('region',{name:'Dukascopy instruments',exact:true}).locator('details').filter({has:page.getByText('Cryptocurrencies',{exact:true})});
 await dukaCrypto.locator('summary').click();await expect(dukaCrypto).not.toHaveAttribute('open','');
 const source=page.getByLabel('Download data source',{exact:true}),marketCap=page.getByRole('group',{name:'FreeCryptoAPI market cap',exact:true});
 const allAssets=marketCap.getByRole('button',{name:'All assets',exact:true});
 const top=(limit:number)=>marketCap.getByRole('button',{name:`Top ${limit}`,exact:true});
 const count=page.getByLabel('Selected symbol count',{exact:true});
 await expect(marketCap).toHaveCount(0);
 await source.selectOption('freecryptoapi');
 await expect(allAssets).toBeVisible();await expect(allAssets).toHaveAttribute('aria-pressed','true');
 for(const limit of [20,50,100])await expect(top(limit)).toBeVisible();
 await expect(marketCap).toHaveAccessibleDescription('Ranking requests use one FreeCryptoAPI credit per returned coin.');
 await expect(count).toHaveText('110 / 110 selected');
 await expect(page.getByRole('checkbox',{name:'ASSET001 — Asset 001',exact:true})).toBeVisible();
 expect(await page.evaluate(()=>(window as any).__testRankLimits())).toEqual([]);
 await top(20).click();await expect(count).toHaveText('20 / 20 selected');
 await expect(top(20)).toHaveAttribute('aria-pressed','true');
 await top(20).click();expect(await page.evaluate(()=>(window as any).__testRankLimits())).toEqual([20]);
 const free=page.getByRole('region',{name:'FreeCryptoAPI instruments',exact:true});
 await expect(free.locator('.screener-instrument').first()).toContainText('ASSET110');
 await expect(free.getByRole('checkbox',{name:'ASSET001 — Asset 001',exact:true})).toHaveCount(0);
 await free.getByRole('checkbox',{name:'Select all downloaded assets',exact:true}).check();
 await expect(count).toHaveText('1 / 20 selected');
 await allAssets.click();await expect(count).toHaveText('91 / 110 selected');
 await expect(free.getByRole('checkbox',{name:'ASSET001 — Asset 001',exact:true})).toBeChecked();
 await top(50).click();await expect(count).toHaveText('31 / 50 selected');
 await top(100).click();await expect(count).toHaveText('81 / 100 selected');
 await top(20).click();await expect(count).toHaveText('1 / 20 selected');
 await free.getByRole('checkbox',{name:'Select all ranked assets',exact:true}).check();
 await page.getByRole('button',{name:'Download 20 symbols',exact:true}).click();
 expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toMatchObject({dataSource:'freecryptoapi',symbols:expectedRanking.slice(0,20)});
 expect(await page.evaluate(()=>(window as any).__testRankLimits())).toEqual([20,50,100,20]);
 await page.getByRole('button',{name:'Cancel downloads',exact:true}).click();
 await source.selectOption('all');await expect(marketCap).toHaveCount(0);
 await expect(page.getByLabel('Selected data sources',{exact:true})).toContainText('FreeCryptoAPI: 110 selected');
});

test('FreeCryptoAPI market-cap failure and empty results cannot submit all saved assets',async({page})=>{
 await openTestApp(page);await configure(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!;let failTop50=true;
  api.GetFreeCryptoAPIMarketRanks=async limit=>{
   if(limit===100)return new Promise(resolve=>{(window as any).__testReleaseTop100=()=>resolve(['freecryptoapi-eth']);});
   if(limit===20)return ['freecryptoapi-unavailable'];
   if(failTop50){failTop50=false;throw Error('The explicit FreeCryptoAPI test plan does not include market-cap rankings.');}
   return ['freecryptoapi-btc'];
  };
 });
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Downloader',exact:true}).click();
 await page.getByLabel('Download data source',{exact:true}).selectOption('freecryptoapi');
 const marketCap=page.getByRole('group',{name:'FreeCryptoAPI market cap',exact:true}),count=page.getByLabel('Selected symbol count',{exact:true});
 const preset=(name:string)=>marketCap.getByRole('button',{name,exact:true});
 const downloadButton=page.getByRole('form',{name:'Download historical data',exact:true}).locator('button[type="submit"]');
 await expect(count).toHaveText('2 / 2 selected');
 await preset('Top 100').click();await expect(page.getByRole('status').filter({hasText:'Loading the FreeCryptoAPI Top 100 market-cap ranking'})).toBeVisible();
 await expect(downloadButton).toBeDisabled();
 await preset('Top 50').click();await expect(page.getByRole('alert')).toContainText('does not include market-cap rankings');
 await page.evaluate(()=>(window as any).__testReleaseTop100());
 await expect(count).toHaveText('0 / 0 selected');await expect(downloadButton).toBeDisabled();
 await page.getByRole('button',{name:'Retry market-cap ranking',exact:true}).click();await expect(count).toHaveText('1 / 1 selected');
 await expect(page.getByRole('checkbox',{name:'BTC — Bitcoin · BTC / USD',exact:true})).toBeChecked();
 await preset('Top 20').click();await expect(page.getByText('No supported FreeCryptoAPI assets matched the Top 20 ranking.',{exact:true})).toBeVisible();
 await expect(downloadButton).toBeDisabled();
 await preset('All assets').click();await expect(count).toHaveText('2 / 2 selected');await expect(downloadButton).toBeEnabled();
 expect(await page.evaluate(()=>(window as any).__testScreenerRequest())).toBeNull();
});
