import {test,expect,type Page} from '@playwright/test';
import {openTestApp,reloadTestApp} from './helpers/testApp';
import type {TradeRecord} from '../src/workspace/tradeHistory';

const now=Date.UTC(2026,11,2,12);
const panel=(page:Page)=>page.getByRole('tabpanel',{name:'Trade history',exact:true});
const row=(page:Page,instrument:string)=>panel(page).getByRole('row').filter({has:page.getByRole('cell',{name:instrument,exact:true})});
const percentage=(page:Page,instrument:string)=>row(page,instrument).locator('.trade-history-profit-percent');
const record=(index:number,instrument:string,overrides:Partial<TradeRecord>={}):TradeRecord=>({
 id:`hyperliquid:${index.toString(16).padStart(32,'0')}`,provider:'hyperliquid',environment:'testnet',account:'0x'+'1'.repeat(40),instrument,market:'perpetual',orderId:String(100+index),submittedAt:now-20000,openDate:now-10000,closeDate:0,size:'1',remainingSize:'1',direction:'long',entryPrice:'100',stopLoss:'90',takeProfit:'120',slAmount:'-10',tpAmount:'20',currency:'USDC',balanceAtOpen:'10000',balanceCurrency:'USDC',balanceTime:now-20000,balanceBasis:'Recorded submission-time balance',marginUsed:'100',marginCurrency:'USDC',status:'open',canClose:true,closeReason:'Verified fixture position',checkedAt:now,profitLoss:'250',profitLossCurrency:'USDC',profitLossState:'open',profitLossTime:now,profitLossBasis:'Confirmed exchange position P/L',...overrides,
});
async function seed(page:Page,rows:TradeRecord[]){await page.evaluate(rows=>(window as any).__testSetTradeHistory(rows),rows);}
async function enter(page:Page){
 await page.getByRole('tab',{name:'Trade history',exact:true}).click();await expect(panel(page)).toBeVisible();
 await expect(panel(page).getByText('Refreshing exchange statuses… Saved records remain visible.',{exact:true})).toHaveCount(0);
}
async function refresh(page:Page){
 await panel(page).getByRole('button',{name:'Refresh',exact:true}).click();
 await expect(panel(page).getByText('Refreshing exchange statuses… Saved records remain visible.',{exact:true})).toHaveCount(0);
}

test.beforeEach(async({page})=>{await page.clock.install({time:new Date(now)});});

test('Profit, % follows pip P/L and shows signed current and closed returns on the recorded opening balance',async({page},testInfo)=>{
 await openTestApp(page);await seed(page,[
  record(1,'CURRENT'),
  record(2,'CLOSING',{status:'closing',profitLossState:'closing',profitLoss:'-50'}),
  record(3,'CLOSED',{provider:'dukascopy',environment:'demo',account:'offline-account',status:'closed',remainingSize:'0',closeDate:now-1000,canClose:false,profitLoss:'300',profitLossCurrency:'EUR',balanceCurrency:'EUR',profitLossState:'closed',profitLossTime:now-86400000}),
  record(4,'ZERO',{profitLoss:'0'}),
 ]);await enter(page);
 const headers=await panel(page).getByRole('columnheader').allTextContents(),index=headers.indexOf('Profit, %');
 expect(index).toBeGreaterThan(0);expect(headers[index-1]).toBe('Profit/Loss, pips');expect(headers[index+1]).toBe('Balance at open');
 await expect(percentage(page,'CURRENT')).toHaveText('+2.50%Current');await expect(percentage(page,'CURRENT')).toHaveClass(/(^|\s)profit(\s|$)/);
 await expect(percentage(page,'CLOSING')).toHaveText('-0.50%Current');await expect(percentage(page,'CLOSING')).toHaveClass(/(^|\s)loss(\s|$)/);
 await expect(percentage(page,'CLOSED')).toHaveText('+3.00%Closed');await expect(percentage(page,'ZERO')).toHaveText('0.00%Current');
 await expect(percentage(page,'CURRENT')).toHaveAttribute('title',/250 USDC.*10000 USDC/);
 expect(await page.evaluate(()=>(window as any).__testTradeHistoryCloses())).toEqual([]);
 await percentage(page,'CURRENT').scrollIntoViewIfNeeded();await panel(page).screenshot({path:testInfo.outputPath('trade-profit-percent.png')});
});

test('percentage follows fresh P/L updates and a confirmed final result survives reload and aging',async({page})=>{
 await openTestApp(page);const initial=record(1,'LIVE',{balanceAtOpen:'1000',profitLoss:'125'});await seed(page,[initial]);await enter(page);
 await expect(percentage(page,'LIVE')).toHaveText('+12.50%Current');
 await seed(page,[{...initial,profitLoss:'-25'}]);await refresh(page);await expect(percentage(page,'LIVE')).toHaveText('-2.50%Current');
 await seed(page,[{...initial,status:'closed',remainingSize:'0',canClose:false,closeDate:now-1000,profitLoss:'75',profitLossState:'closed'}]);await refresh(page);
 await expect(percentage(page,'LIVE')).toHaveText('+7.50%Closed');await page.clock.fastForward(60000);await expect(percentage(page,'LIVE')).toHaveText('+7.50%Closed');
 await reloadTestApp(page);await enter(page);await expect(percentage(page,'LIVE')).toHaveText('+7.50%Closed');
 expect(await page.evaluate(()=>(window as any).__testTradeHistoryCloses())).toEqual([]);
});

test('stale or failed current P/L hides the percentage while confirmed closed percentages remain available',async({page})=>{
 await openTestApp(page);const current=record(1,'CURRENT',{balanceAtOpen:'1000',profitLoss:'125'}),closed=record(2,'CLOSED',{balanceAtOpen:'1000',status:'closed',remainingSize:'0',canClose:false,closeDate:now-1000,profitLoss:'-100',profitLossState:'closed'});
 await seed(page,[current,closed]);await enter(page);await expect(percentage(page,'CURRENT')).toHaveText('+12.50%Current');
 await page.clock.fastForward(46000);await expect(percentage(page,'CURRENT')).toHaveText('—');await expect(percentage(page,'CLOSED')).toHaveText('-10.00%Closed');
 const fresh=await page.evaluate(()=>Date.now());await seed(page,[{...current,profitLossTime:fresh,checkedAt:fresh},closed]);
 await page.evaluate(()=>{window.go!.main!.App!.RefreshTradeHistory=async()=>{throw Error('Fixture exchange status refresh unavailable');};});await refresh(page);
 await expect(panel(page).getByRole('alert')).toContainText('Fixture exchange status refresh unavailable');await expect(percentage(page,'CURRENT')).toHaveText('—');await expect(percentage(page,'CLOSED')).toHaveText('-10.00%Closed');
 await page.evaluate(()=>{window.go!.main!.App!.RefreshTradeHistory=async ids=>(window as any).__testTradeHistory().filter((item:TradeRecord)=>ids.includes(item.id));});await refresh(page);
 await expect(percentage(page,'CURRENT')).toHaveText('+12.50%Current');await expect(percentage(page,'CLOSED')).toHaveText('-10.00%Closed');
});

test('missing nonpositive or mismatched opening balances never produce an invented percentage',async({page})=>{
 await openTestApp(page);await seed(page,[
  record(1,'NO-BALANCE',{balanceAtOpen:''}),record(2,'ZERO-BALANCE',{balanceAtOpen:'0'}),record(3,'NEGATIVE-BALANCE',{balanceAtOpen:'-100'}),
  record(4,'MISMATCH',{balanceCurrency:'USD'}),record(5,'NO-CURRENCY',{balanceCurrency:''}),record(6,'NO-PNL',{profitLoss:undefined}),
  record(7,'TINY',{profitLoss:'0.004'}),
 ]);await enter(page);
 for(const instrument of ['NO-BALANCE','ZERO-BALANCE','NEGATIVE-BALANCE','MISMATCH','NO-CURRENCY','NO-PNL'])await expect(percentage(page,instrument)).toHaveText('—');
 await expect(percentage(page,'ZERO-BALANCE')).toHaveAttribute('title',/positive Balance at open/);await expect(percentage(page,'MISMATCH')).toHaveAttribute('title',/USDC.*USD.*no conversion rate/);
 await expect(percentage(page,'TINY')).toHaveText('+0.0000400%Current');
 expect(await page.evaluate(()=>(window as any).__testTradeHistoryCloses())).toEqual([]);
});
