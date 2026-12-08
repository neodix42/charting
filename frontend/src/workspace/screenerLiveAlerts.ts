import {syntheticOnlyCategories} from './syntheticInstruments';
import type {SavedAnalysisCondition,SavedConditionProfitability} from './screenerAnalysis';
export interface LiveAlertConditionPeriod {conditionId:string;period:string}
export type LiveAlertDataSource='dukascopy'|'hyperliquid'|'freecryptoapi'|'binance'|'bybit';
export interface LiveAlertConditionSource {conditionId:string;source:LiveAlertDataSource}
export type LiveAlertPeriod='h1'|'d1'|'w1'|'all';
export interface LiveAlertAssetRef {market?:'spot'|'perpetual';symbol:string}
export interface LiveAlertAssetSelection {dataSource:LiveAlertDataSource;assets:LiveAlertAssetRef[]}
export interface LiveAlertDefinition {assetSelections?:LiveAlertAssetSelection[];id:string;name:string;conditionId:string;period:LiveAlertPeriod;dataSource:LiveAlertDataSource;enabled:boolean}
export interface LiveAlertsConfig {enabled:boolean;alerts?:LiveAlertDefinition[];conditionIds?:string[];conditionSources?:LiveAlertConditionSource[]}
export interface LiveAlertAsset {symbol:string;name:string;category:string;periods:string[]}
export interface LiveAlertOutcome {synthetic?:boolean;simulationBasis?:string;alertId?:string;alertName?:string;savedConditionId?:string;savedConditionName?:string;conditionId?:string;dataSource?:LiveAlertDataSource;market?:string;confirmedRecipients?:number;assetName:string;symbol:string;timeframe:string;time:number;conditionName:string;status:'sent'|'failed'|'claimed'|'uncertain';message?:string;profitability?:SavedConditionProfitability|null}
export interface LiveAlertTarget {symbol:string;name:string;category:string;period:string;profitability?:SavedConditionProfitability|null}
export interface LiveAlertConditionScope {alertId?:string;savedConditionId?:string;conditionId:string;period:string;dataSource?:LiveAlertDataSource;allAssets?:boolean;availableTargets?:LiveAlertTarget[];targets:LiveAlertTarget[];error:string}
export type LiveAlertProgressState='queued'|'running'|'completed'|'failed'|'cancelled'|'skipped';
export interface LiveAlertCheck {triggeredAt?:number;durationMs?:number;durationKnown?:boolean;assetsWarmingUp?:number;assetsSkipped?:number;assetsAlreadyProcessed?:number;assetsMissingCandle?:number;progress?:number;phase?:string;currentAsset?:string;progressState?:LiveAlertProgressState;progressMode?:'manual'|'scheduled';alertId?:string;savedConditionId?:string;conditionId:string;name:string;assetsScanned:number;lastChecked:number;nextCheck:number;sentAlerts:number;sentAlertsKnown?:boolean;lifetimeSentAlerts?:number;status:'never'|'running'|'completed'|'failed'|'cancelled';manual:boolean;error:string;timingHint?:string}
/** Follow the visible alert list even when a compact Stop response orders IDs. */
export function orderedLiveAlertChecks(entries:LiveAlertDefinition[],checks:LiveAlertCheck[]):LiveAlertCheck[]{
 const byID=new Map(checks.map(check=>[check.alertId??check.conditionId,check]));
 return entries.map(entry=>byID.get(entry.id)??{alertId:entry.id,savedConditionId:entry.conditionId,conditionId:entry.id,name:entry.name,assetsScanned:0,lastChecked:0,nextCheck:0,sentAlerts:0,status:'never',manual:false,error:''});
}
export function liveAlertCheckProgress(check:LiveAlertCheck):{state:string;phase:string;value:number|undefined}{
 const state=check.progressState??check.status,labels:Record<string,string>={never:'Not checked yet',queued:'Queued',running:'Running',completed:'Completed',failed:'Failed',cancelled:'Cancelled',skipped:'Skipped'};
 // Go omits zero-valued progress; a runtime state still proves that zero.
 const reported=check.progress??(check.progressState?0:undefined);
 const value=typeof reported==='number'&&Number.isFinite(reported)?Math.max(0,Math.min(100,reported)):state==='queued'?0:undefined;
 return{state,phase:check.phase||(state==='completed'&&check.error?'Completed with errors':state==='completed'&&check.assetsWarmingUp?'Completed; waiting for more history':labels[state])||state,value};
}

/** Latest-attempt counts remain separate from durable confirmed totals. */
export function liveAlertSentCount(check:LiveAlertCheck):{text:string;title:string}{
 const known=check.sentAlertsKnown===true||check.status==='never';
 return{text:known?check.sentAlerts.toLocaleString('en-US'):'—',title:known?'Signals confirmed by at least one recipient during this check. Resets to 0 when a new scan starts. A partial recipient batch counts once.':'The sent count was not recorded for this older check.'};
}

export function liveAlertAssetCounts(check:LiveAlertCheck):string {
 const missing=check.assetsMissingCandle??0,otherSkipped=Math.max(0,(check.assetsSkipped??0)-missing);
 const count=(value:number|undefined,label:string)=>value?`${value.toLocaleString('en-US')} ${value===1?'asset':'assets'} ${label}`:'';
 return[count(check.assetsAlreadyProcessed,'already checked'),count(missing,'with no candle for requested period'),count(otherSkipped,'skipped'),count(check.assetsWarmingUp,'waiting for more history')].filter(Boolean).join(' · ');
}

/** Backend elapsed time covers the whole attempt, rather than page-open time. */
export function liveAlertDuration(check:LiveAlertCheck):string {
 const elapsed=check.durationMs;
 if(!check.durationKnown||typeof elapsed!=='number'||!Number.isFinite(elapsed)||elapsed<0)return '—';
 if(elapsed>0&&elapsed<1000)return '<1s';
 const seconds=Math.floor(elapsed/1000),parts:string[]=[];
 if(seconds>=86400)parts.push(`${Math.floor(seconds/86400)}d`);
 if(seconds>=3600)parts.push(`${Math.floor(seconds/3600)%24}h`);
 if(seconds>=60)parts.push(`${Math.floor(seconds/60)%60}m`);
 parts.push(`${seconds%60}s`);
 return parts.join(' ');
}

/** Suppressed recipient failures affect presentation only, never persisted results. */
export function visibleLiveAlertCheck(check:LiveAlertCheck):LiveAlertCheck {
 const error=liveAlertErrorText(check.error),ignored=!!check.error?.trim()&&!error;
 if(ignored&&(check.status==='completed'||check.status==='failed')){
  const active=check.progressState==='running'||check.progressState==='queued';
  return {...check,error:'',status:'completed',...(!active?{progressState:check.progressState?'completed' as const:undefined,phase:'Completed'}:{})};
 }
 return {...check,error};
}

export function liveAlertOutcomePresentation(outcome:LiveAlertOutcome):{label:string;message:string;className:string} {
 const message=liveAlertErrorText(outcome.message),ignored=!!outcome.message?.trim()&&!message;
 const labels={sent:'Sent',failed:'Failed',claimed:'Delivery pending',uncertain:'Delivery uncertain — it may have arrived; no automatic retry'};
 if(ignored){
  const count=outcome.confirmedRecipients;
  return {label:typeof count==='number'&&count>0?`Delivered to ${count} ${count===1?'recipient':'recipients'}`:count===0?'No delivery confirmed':'Delivery recorded',message:'',className:''};
 }
 return {label:labels[outcome.status],message,className:outcome.status};
}
export interface LiveAlertsInfo {checks:LiveAlertCheck[];savedConditionsRevision:number;conditionScopes:LiveAlertConditionScope[];config:LiveAlertsConfig;running:boolean;lastRun:number;nextRun:number;sent:number;error?:string;status:string;assets:LiveAlertAsset[];progress:number;currentAsset:string;recent:LiveAlertOutcome[]}
/** Compact status carries no evidence/catalog metadata; retain the last full schedule. */
export function mergeLiveAlertsProgress(previous:LiveAlertsInfo|null,next:LiveAlertsInfo):LiveAlertsInfo {
 if(!previous)return next;
 const previousRows=new Map(previous.checks.map(row=>[row.alertId??row.conditionId,row]));
 return{...next,savedConditionsRevision:previous.savedConditionsRevision,conditionScopes:previous.conditionScopes,assets:previous.assets,
  checks:next.checks.map(row=>{
   const old=previousRows.get(row.alertId??row.conditionId);
   const enabled=next.config.enabled&&(next.config.alerts?.find(entry=>entry.id===(row.alertId??row.conditionId))?.enabled??true);
   return old?{...old,...row,...(row.progressState?{progress:row.progress??0}:{}),...(old.assetsSkipped!==undefined||row.assetsSkipped!==undefined?{assetsSkipped:row.assetsSkipped??0}:{}),...(old.assetsWarmingUp!==undefined||row.assetsWarmingUp!==undefined?{assetsWarmingUp:row.assetsWarmingUp??0}:{}),...(old.assetsAlreadyProcessed!==undefined||row.assetsAlreadyProcessed!==undefined?{assetsAlreadyProcessed:row.assetsAlreadyProcessed??0}:{}),...(old.assetsMissingCandle!==undefined||row.assetsMissingCandle!==undefined?{assetsMissingCandle:row.assetsMissingCandle??0}:{}),...(old.lifetimeSentAlerts!==undefined||row.lifetimeSentAlerts!==undefined?{lifetimeSentAlerts:row.lifetimeSentAlerts??0}:{}),nextCheck:enabled?(row.nextCheck||old.nextCheck):0,timingHint:row.timingHint??old.timingHint}:row;
  })};
}
/** A slow evidence read may refresh metadata, but cannot rewind newer live work. */
export function mergeLiveAlertsMetadata(latest:LiveAlertsInfo,metadata:LiveAlertsInfo):LiveAlertsInfo {
 const fullRows=new Map(metadata.checks.map(row=>[row.alertId??row.conditionId,row]));
 const merged=mergeLiveAlertsProgress(metadata,latest);
 return{...merged,checks:merged.checks.map(row=>{
  const full=fullRows.get(row.alertId??row.conditionId);
  const enabled=latest.config.enabled&&(latest.config.alerts?.find(entry=>entry.id===(row.alertId??row.conditionId))?.enabled??true);
  return full?{...row,nextCheck:enabled?full.nextCheck:0,timingHint:full.timingHint}:row;
 })};
}
export interface ScreenerLiveAlertsBackend {
 GetScreenerLiveAlerts():Promise<LiveAlertsInfo>;
 GetScreenerLiveAlertsProgress():Promise<LiveAlertsInfo>;
 ConfigureScreenerLiveAlerts(config:LiveAlertsConfig):Promise<LiveAlertsInfo>;
 CheckScreenerLiveAlerts():Promise<LiveAlertsInfo>;
 CheckScreenerLiveAlert(alertID:string):Promise<LiveAlertsInfo>;
}
export const liveAlertDataSources:ReadonlyArray<{source:LiveAlertDataSource;label:string}>=[{source:'dukascopy',label:'Dukascopy'},{source:'hyperliquid',label:'Hyperliquid'},{source:'freecryptoapi',label:'FreeCryptoAPI'}];
export function defaultLiveAlertSource(condition:SavedAnalysisCondition|undefined):LiveAlertDataSource{return condition?.request.dataSource==='hyperliquid'?'hyperliquid':condition?.request.dataSource==='freecryptoapi'?'freecryptoapi':'dukascopy';}
export function liveAlertConditionSource(config:LiveAlertsConfig,id:string):LiveAlertDataSource{return config.conditionSources?.find(row=>row.conditionId===id)?.source??'dukascopy';}
export function liveAlertSourceLabel(source:LiveAlertDataSource):string{return ({dukascopy:'Dukascopy',hyperliquid:'Hyperliquid',freecryptoapi:'FreeCryptoAPI',binance:'Binance',bybit:'Bybit'})[source]??source;}
export function withLiveAlertSource(config:LiveAlertsConfig,id:string,source:LiveAlertDataSource):LiveAlertsConfig {
 const conditionSources=(config.conditionSources??[]).filter(row=>row.conditionId!==id);
 if(source!=='dukascopy')conditionSources.push({conditionId:id,source});
 const {conditionSources:_,...base}=config;
 return conditionSources.length?{...base,conditionSources}:base;
}
export const initialLiveAlertsConfig=():LiveAlertsConfig=>({enabled:false,alerts:[]});
/** Legacy entries keep their identity and enabled state until an explicit edit. */
export function liveAlertDefinitions(config:LiveAlertsConfig,conditions:SavedAnalysisCondition[]):LiveAlertDefinition[]{
 if(config.alerts)return config.alerts.map(entry=>entry.dataSource?entry:{...entry,dataSource:defaultLiveAlertSource(conditions.find(condition=>condition.id===entry.conditionId))});
 return (config.conditionIds??[]).map(id=>{const saved=conditions.find(condition=>condition.id===id),period=saved?.request.period;return{id,name:saved?.name??'Unavailable saved condition',conditionId:id,period:period==='h1'||period==='d1'||period==='w1'?period:'all',dataSource:config.conditionSources?.find(row=>row.conditionId===id)?.source??defaultLiveAlertSource(saved),enabled:true};});
}
export const configWithLiveAlerts=(config:LiveAlertsConfig,alerts:LiveAlertDefinition[]):LiveAlertsConfig=>({enabled:config.enabled,alerts});
/** Follow copied condition names while retaining independently named alerts. */
export function renameConditionAlerts(config:LiveAlertsConfig,conditionId:string,previousName:string,name:string):LiveAlertsConfig{
 if(previousName===name||!config.alerts?.some(entry=>entry.conditionId===conditionId&&entry.name===previousName))return config;
 return{...config,alerts:config.alerts.map(entry=>entry.conditionId===conditionId&&entry.name===previousName?{...entry,name}:entry)};
}
export function defaultLiveAlertPeriod(condition:SavedAnalysisCondition|undefined):LiveAlertPeriod{const period=condition?.request.period;return syntheticOnlyCategories(condition?.request.categories)&&(condition?.request.dataSource??'dukascopy')==='dukascopy'?(period==='w1'?'w1':'d1'):period==='h1'||period==='d1'||period==='w1'?period:'h1';}
export function liveAlertPeriodLabel(period:string):string {
 switch(period){case 'w1':return 'Weekly (W1)';case 'd1':return 'Daily (D1)';case 'h1':return 'Hourly (H1)';case '':case 'all':return 'All analyzed periods (W1 / D1 / H1)';default:return period.toUpperCase();}
}
export function liveAlertBarClose(timestamp:number,period:string):number {
 const duration:Record<string,number>={w1:604800000,d1:86400000,h1:3600000};
 return timestamp+(duration[period]??0);
}

/** User edits retain the master state; loading settings never starts delivery. */
export class LiveAlertsConfigWriter {
 private pending?:LiveAlertsConfig;private flight?:Promise<void>;
 constructor(private persist:(config:LiveAlertsConfig)=>Promise<LiveAlertsInfo>,private onError:(error:unknown)=>void){}
 get busy(){return !!this.pending||!!this.flight;}
 edit(value:LiveAlertsConfig){this.pending=structuredClone(value);void this.flush().catch(this.onError);}
 async flush():Promise<void>{
  if(this.flight){await this.flight;if(this.pending)return this.flush();return;}
  const next=this.pending;if(!next)return;this.pending=undefined;
  this.flight=(async()=>{try{await this.persist(next);}catch(error){if(!this.pending)this.pending=next;throw error;}finally{this.flight=undefined;}})();
  await this.flight;if(this.pending)return this.flush();
 }
}

// Match only Telegram recipient-resolution delivery failures. A bounded prefix
// prevents a flattened legacy line from swallowing an earlier, different alert.
const ignoredRecipientFailure=/(?:Telegram alert for (?:(?!Telegram alert for |Telegram alert delivery:|Telegram operation failed|[0-9]+ of [0-9]+ recipients confirmed)[^\r\n])*?: )?(?:Telegram alert delivery: \d+ of \d+ recipients confirmed; no automatic resend: )?Telegram operation failed \(recipientNotFound\)(?:\. This bar will not be resent automatically; check Telegram before any manual action\.)?/g;
const ignoredLegacyRecipientFailure=/Telegram alert for (?:(?!Telegram alert for |Telegram alert delivery:|Telegram operation failed|[0-9]+ of [0-9]+ recipients confirmed)[^\r\n])*?: \d+ of \d+ recipients confirmed; no automatic resend \(recipientNotFound\)(?:\. This bar will not be resent automatically; check Telegram before any manual action\.)?/g;

/** Hide ignored delivery messages, including old joined checks, only in the UI. */
export function liveAlertErrorText(message:string|null|undefined):string {
 const pending='the newly closed bar is not yet available from the provider';
 message=(message??'').replace(ignoredRecipientFailure,'').replace(ignoredLegacyRecipientFailure,'');
 let text=[...new Set(message.split(/\r?\n/).map(line=>line.replace(/\s+/g,' ').trim()).filter(Boolean))].join('\n');
 while(text.includes(`${pending} ${pending}`))text=text.replaceAll(`${pending} ${pending}`,pending);
 return text;
}
