import type {FeedKey} from '../types';
import type {TradeScreenGalleryPage,TradeScreenGalleryQuery} from './tradeScreenGallery';
import {formatCurrencyAmount} from './currencyFormat';
export interface TradeScreen {id:string;tradeId:string;provider:string;environment:string;account:string;orderId:string;instrument:string;market:string;direction:string;tradeOpenDate:number;createdAt:number;fileName:string;mimeType:string;bytes:number;width:number;height:number;sha256:string}
export interface TradeScreenQuery {tradeId?:string;provider?:string;instrument?:string;orderId?:string;environment?:string;entryCondition?:string;from?:number;to?:number;offset?:number;limit?:number}
export interface TradeScreenPage {screens:TradeScreen[];total:number;offset:number;limit:number}
export interface TradeRecord {
 screens?:TradeScreen[];
 entryCondition?:string;
 requestedSize?:string;
 stopLossSource?:string;takeProfitSource?:string;
 exitPrice?:string;pipSize?:string;profitLossPips?:string;profitLossPipsUnit?:string;profitLossPipsTime?:number;profitLossPipsState?:string;profitLossPipsBasis?:string;profitLossPipsError?:string;
 profitPerPriceUnit?:string;valuationTime?:number;valuationError?:string;profitLoss?:string;profitLossCurrency?:string;profitLossTime?:number;profitLossState?:string;profitLossBasis?:string;profitLossError?:string;
 id:string;provider:'dukascopy'|'hyperliquid';environment:string;account:string;instrument:string;market:string;orderId:string;submittedAt:number;openDate:number;closeDate:number;size:string;remainingSize:string;direction:string;entryPrice:string;stopLoss:string;takeProfit:string;slAmount:string;tpAmount:string;currency:string;balanceAtOpen:string;balanceCurrency:string;balanceTime:number;balanceBasis?:string;marginUsed:string;marginCurrency:string;marginBasis?:string;status:string;canClose:boolean;closeReason:string;checkedAt:number;error?:string;
}
export interface TradeHistoryPage {rows:TradeRecord[];total:number;offset:number;limit:number;errors:string[]}
export interface TradeClosePreview {id:string;tradeId:string;provider:string;environment:string;account:string;instrument:string;orderId:string;quantity:string;expiresAt:number;warnings:string[]}
export interface TradeHistoryBackend {
 GetTradeScreenGallery?(query:TradeScreenGalleryQuery):Promise<TradeScreenGalleryPage>;
 RemoveTradeScreen?(tradeId:string,screenId:string):Promise<{removed:boolean;warning?:string}>;
 PasteTradeScreen?(tradeId:string):Promise<TradeScreen>;
 AddTradeScreenFile?(tradeId:string,path:string):Promise<TradeScreen>;
 AddTradeScreen(tradeId:string,fileName:string,dataURL:string):Promise<TradeScreen>;
 GetTradeScreen(tradeId:string,screenId:string):Promise<string>;
 QueryTradeScreens(query:TradeScreenQuery):Promise<TradeScreenPage>;
 SetTradeEntryCondition(id:string,value:string):Promise<string>;
 GetChartTrades(keys:FeedKey[]):Promise<TradeHistoryPage>;
 GetTradeHistory(offset:number,limit:number):Promise<TradeHistoryPage>;
 RefreshTradeHistory(ids:string[]):Promise<TradeRecord[]>;
 PreviewTradeClose(id:string):Promise<TradeClosePreview>;
 ConfirmTradeClose(id:string):Promise<TradeRecord>;
}
export function tradeNumber(raw:string|undefined,money=false):string {if(raw===undefined||raw==='')return '—';const n=Number(raw);if(!Number.isFinite(n))return '—';if(n!==0&&Math.abs(n)<.0001)return n.toPrecision(5);return n.toLocaleString('en-US',{minimumFractionDigits:money?2:0,maximumFractionDigits:money?2:12});}
export function tradeMoney(raw:string|undefined,currency:string){return formatCurrencyAmount(raw,currency)??'—';}
export function tradeDate(value:number,timezone:string){if(!Number.isFinite(value)||value<=0)return '—';return new Intl.DateTimeFormat('en-GB',{timeZone:timezone==='system'?undefined:timezone,year:'numeric',month:'short',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit'}).format(new Date(value));}

/** checkedAt is the last successful identity/status check, not the latest attempt. */
export function tradeVerification(row:TradeRecord,now=Date.now(),refreshFailure=''){
 const terminal=row.status==='closed'&&row.closeDate>0||['filled','cancelled','rejected'].includes(row.status);
 const checked=Number.isSafeInteger(row.checkedAt)&&row.checkedAt>0&&row.checkedAt<=8640000000000000&&row.checkedAt<=now+5000;
 const check=checked?`Last successful exchange check: ${new Date(row.checkedAt).toISOString().slice(0,19).replace('T',' ')} UTC.`:'No successful exchange check recorded.';
 if(terminal)return{unverified:false,label:'',title:check};
 const failure=row.error||refreshFailure,fresh=checked&&now-row.checkedAt<=30000;
 if(!failure&&fresh)return{unverified:false,label:'',title:check};
 return{unverified:true,label:failure||!checked?'Unverified':'Last verified',title:`${failure?`Exchange verification failed: ${failure}.`:'Exchange verification is not current.'} ${check} Saved status and protection may differ from the broker.`};
}

export function tradeProtectionDisplay(row:TradeRecord,kind:'SL'|'TP',verification=tradeVerification(row)){
 const source=kind==='SL'?row.stopLossSource:row.takeProfitSource;
 const basis=source==='submitted'?'At submission':source==='recorded'?'Last recorded':'';
 const note=[basis,verification.unverified?verification.label:''].filter(Boolean).join(' · ');
 const title=source==='submitted'?`${kind} requested at submission; the final exchange level is unavailable`:source==='recorded'?`${kind} last recorded before closure; the closed order no longer reports a level`:source==='exchange'?`Broker-reported ${kind} price`:`Recorded ${kind} price`;
 return{note,title:`${title}. ${verification.title}`};
}

function profitLossObservation(row:TradeRecord,now:number){
 const closed=row.status==='closed'&&row.closeDate>0,raw=row.profitLoss;
 const state=closed?row.profitLossState==='closed':['open','closing'].includes(row.profitLossState??'');
 const fresh=closed||!!row.profitLossTime&&now-row.profitLossTime<=45000&&row.profitLossTime<=now+5000;
 const available=raw!==undefined&&raw!==''&&Number.isFinite(Number(raw))&&state&&fresh&&(closed||!row.error)&&!!row.profitLossCurrency?.trim()&&(closed||Number(row.remainingSize)>0);
 return {available,label:available?(closed?'Closed':'Current'):'',tone:available?(Number(raw)>0?'profit':Number(raw)<0?'loss':''):'',title:available?row.profitLossBasis||'Exchange-reported position profit/loss':row.profitLossError||(!fresh?'Waiting for fresh exchange profit/loss':'Profit/loss is not yet confirmed')};
}

export function tradeProfitLoss(row:TradeRecord,now=Date.now()){
 const {available,...display}=profitLossObservation(row,now);
 return {text:available?tradeMoney(row.profitLoss,row.profitLossCurrency!):'—',...display};
}

const decimalAmount=/^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/;
const profitPercentFormat=new Intl.NumberFormat('en-US',{minimumFractionDigits:2,maximumFractionDigits:2,signDisplay:'exceptZero'});

/** Return on the recorded opening balance, using the same confirmed current or
 * final monetary P/L as the adjacent column. No currency parity is assumed. */
export function tradeProfitPercent(row:TradeRecord,now=Date.now()){
 const {available,label,tone,title}=profitLossObservation(row,now);
 const unavailable=(reason:string)=>({text:'—',label:'',tone:'',title:reason});
 if(!available)return unavailable(title);
 const rawProfit=row.profitLoss!.trim(),rawBalance=row.balanceAtOpen?.trim();
 if(!decimalAmount.test(rawProfit))return unavailable('Profit/loss is invalid.');
 if(!rawBalance)return unavailable('Balance at open is unavailable.');
 if(!decimalAmount.test(rawBalance)||!Number.isFinite(Number(rawBalance)))return unavailable('Balance at open is invalid.');
 const balance=Number(rawBalance);
 if(balance<=0)return unavailable('Profit percentage requires a positive Balance at open.');
 const profitCurrency=row.profitLossCurrency!.trim().toUpperCase(),balanceCurrency=row.balanceCurrency?.trim().toUpperCase();
 if(!balanceCurrency)return unavailable('Balance at open currency is unavailable.');
 if(profitCurrency!==balanceCurrency)return unavailable(`Profit/Loss currency (${profitCurrency}) differs from Balance at open (${balanceCurrency}); no conversion rate is available.`);
 // Divide before multiplying to avoid overflowing otherwise valid large amounts.
 const profit=Number(rawProfit),percentage=profit/balance*100;
 if(!Number.isFinite(percentage)||percentage===0&&profit!==0)return unavailable('Profit percentage is outside the supported numeric range.');
 // Preserve a nonzero result that would otherwise round to a signed zero.
 const formatted=percentage!==0&&Math.abs(percentage)<.005?`${percentage>0?'+':''}${percentage.toPrecision(3)}`:profitPercentFormat.format(percentage);
 return {text:`${formatted}%`,label,tone,title:`Profit/Loss ÷ Balance at open × 100 (${rawProfit} ${profitCurrency} ÷ ${rawBalance} ${balanceCurrency} × 100). ${title}`};
}

export function tradePipsProfitLoss(row:TradeRecord,now=Date.now()){
 const closed=row.status==='closed'&&row.closeDate>0,raw=row.profitLossPips,unit=row.profitLossPipsUnit;
 const state=closed?row.profitLossPipsState==='closed':['open','closing'].includes(row.profitLossPipsState??'');
 const fresh=closed||!!row.profitLossPipsTime&&now-row.profitLossPipsTime<=45000&&row.profitLossPipsTime<=now+5000;
 const available=raw!==undefined&&raw!==''&&Number.isFinite(Number(raw))&&state&&fresh&&(closed||!row.error)&&(unit==='pips'||unit==='ticks')&&(closed||Number(row.remainingSize)>0);
 return {text:available?`${tradeNumber(raw)} ${unit}`:'—',label:available?(closed?'Closed':'Current'):'',tone:available?(Number(raw)>0?'profit':Number(raw)<0?'loss':''):'',title:available?row.profitLossPipsBasis||`Price profit/loss in ${unit}${row.pipSize?` (unit size ${row.pipSize})`:''}`:row.profitLossPipsError||(!fresh?'Waiting for fresh exchange pip/tick profit/loss':'Pip/tick profit/loss is not yet confirmed')};
}
