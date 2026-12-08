import type {AnalysisCatalog,AnalysisChart,AnalysisFile,AnalysisInfo,AnalysisRequest,AnalysisResult,AnalysisResultFilter,SavedAnalysisCondition,SavedConditionAnalysis,ScreenerAnalysisBackend} from '../workspace/screenerAnalysis';
import type {ScreenerCatalog,ScreenerDataSource} from '../types';
import {analysisRequestIdentity,initialAnalysisView} from '../workspace/screenerAnalysis';
import {analysisChartResources} from '../components/ScreenerAnalysisChart';

/** Installed only by VITE_EXPLICIT_TEST_BRIDGE. No production data fallback. */
export function screenerAnalysisBridge(directory:()=>string,instrumentCatalog:()=>ScreenerCatalog):ScreenerAnalysisBackend{
 const viewKey='cryptodesk-explicit-test-analysis-view';
 let view:AnalysisRequest=JSON.parse(sessionStorage.getItem(viewKey)||'null')??initialAnalysisView();
 const savedKey='cryptodesk-explicit-test-saved-conditions';
 let savedConditions:SavedAnalysisCondition[]=JSON.parse(sessionStorage.getItem(savedKey)||'[]');
 let catalogOverride:Partial<AnalysisCatalog>={},request:AnalysisRequest|null=null,reads=0,savedReads=0,savedRevision=0,analyzedAt=0,chartDelay=0;
 const savedIdentity=()=>JSON.stringify(savedConditions.map(condition=>({...condition,request:analysisRequestIdentity(condition.request)})));
 let savedState=savedIdentity();
 const persistSaved=()=>{const next=savedIdentity();if(next!==savedState){savedState=next;savedRevision++;}sessionStorage.setItem(savedKey,JSON.stringify(savedConditions));};
 let errors:Partial<Record<'catalog'|'view'|'save'|'start'|'status'|'chart'|'savedList'|'savedWrite'|'savedUpdate'|'savedRename'|'savedDelete',string>>={};
 const saves:AnalysisRequest[]=[],chartRequests:Array<{resultID:string;occurrence:number;before:number;after:number}>=[];
 let info:AnalysisInfo={active:false,phase:'idle',total:0,completed:0,failed:0,currentFile:'',progress:0,rows:0,totalMatches:0,matchedFiles:0,results:[],offset:0,limit:50,totalResults:0};
 let charts:Record<string,AnalysisChart>={},saveGate:Promise<void>|undefined,releaseSave:(()=>void)|undefined;
 const metadata=(symbol:string)=>{for(const group of instrumentCatalog().groups){const item=group.instruments.find(item=>item.id===symbol.toLowerCase());if(item)return{description:item.name,category:group.name};}return{description:'Description unavailable',category:'Other'};};
 const files=()=>((window as unknown as {__testEnrichmentFiles?:()=>AnalysisFile[]}).__testEnrichmentFiles?.()??[]).map(file=>({...metadata(file.symbol),...file,...((file.dataSource==='hyperliquid'||file.dataSource==='freecryptoapi')&&!file.category?{category:file.dataSource==='freecryptoapi'?'Cryptocurrencies':'Hyperliquid'}:{})}));
 const catalog=(source:ScreenerDataSource='dukascopy'):AnalysisCatalog=>{
  const selected=(catalogOverride.files??files()).filter(file=>(file.dataSource??'dukascopy')===source);
  return{directory:directory(),...structuredClone(catalogOverride),dataSource:source,files:structuredClone(selected),fields:catalogOverride.fields??[...new Set(['price','close',...selected.flatMap(file=>file.fields.map(field=>field.toLowerCase()))])].filter(field=>field!=='timestamp'),timeframes:catalogOverride.timeframes??[...new Set(selected.map(file=>file.timeframe).filter(Boolean))],categories:catalogOverride.categories??[...new Set([...(source==='dukascopy'?instrumentCatalog().groups.map(group=>group.name):['Hyperliquid','Hyperliquid spot','Hyperliquid perpetual']),...selected.map(file=>file.category||'Other')])]};
 };
 const signalKey=(value:AnalysisRequest)=>analysisRequestIdentity(value,false);
 const evidence=(value:AnalysisRequest):SavedConditionAnalysis|undefined=>{
  if(!request||signalKey(request)!==signalKey(value)||info.phase!=='completed'||info.active||info.error||info.results.some(result=>!['completed','failed'].includes(result.status))||info.results.length>0&&info.results.every(result=>result.status==='failed'||!!result.error))return;
  const best=new Map<string,SavedConditionAnalysis['assets'][number]>();
  for(const result of info.results){
   if(result.status!=='completed'||result.error||result.matches<=0||!result.timeframe||result.timeframe==='tick')continue;
   const unavailable=!result.simulation||result.simulation.unavailable===result.matches;
   const row={symbol:result.symbol,timeframe:result.timeframe,fileName:result.name,matches:result.matches,takeProfitHits:unavailable?0:result.simulation!.takeProfitHits,profitablePercent:unavailable?0:100*result.simulation!.takeProfitHits/result.matches,...(unavailable?{profitabilityUnavailable:true}:{})},key=`${row.symbol}\0${row.timeframe}`,previous=best.get(key);
   if(!previous||previous.profitabilityUnavailable&&!row.profitabilityUnavailable||!!row.profitabilityUnavailable===!!previous.profitabilityUnavailable&&(row.profitablePercent>previous.profitablePercent||row.profitablePercent===previous.profitablePercent&&row.fileName<previous.fileName))best.set(key,row);
  }
  return{analyzedAt,...(info.failed?{failedFiles:info.failed}:{}),assets:[...best.values()].sort((left,right)=>left.symbol===right.symbol?left.timeframe<right.timeframe?-1:left.timeframe>right.timeframe?1:0:left.symbol<right.symbol?-1:1)};
 };
 const rememberEvidence=()=>{if(!request||info.active||info.phase!=='completed')return;savedConditions=savedConditions.map(condition=>{const analysis=evidence(condition.request);return analysis?{...condition,analysis}:condition;});persistSaved();};
 const page=(offset:number,limit:number,filter?:AnalysisResultFilter):AnalysisInfo=>{
  const groups=new Map<string,{matches:number;files:number}>();
  info.results.forEach(result=>{const key=result.symbol||result.name,current=groups.get(key)??{matches:0,files:0};current.matches+=result.matches;if(result.matches)current.files++;groups.set(key,current);});
  const threshold=filter?.profitabilityFilter??request?.profitabilityFilter??0;
  const results=info.results.map(result=>({...metadata(result.symbol),...result})).filter(result=>!filter||((filter.categories==null||filter.categories.includes(result.category))&&(filter.includeEmpty||result.matches>0||!!result.error||result.status==='failed'||result.status==='cancelled'))).filter(result=>threshold===0||!!result.error||result.status==='failed'||result.status==='cancelled'||(result.status==='completed'&&result.matches>0&&!!result.simulation&&result.simulation.unavailable!==result.matches&&Number.isFinite(result.simulation.profitablePercent)&&100*result.simulation.takeProfitHits/result.matches>=threshold));
  const direction=filter?.profitableSort||'desc';
  {
   const percentage=(result:AnalysisResult)=>result.matches&&result.simulation&&result.simulation.unavailable!==result.matches&&Number.isFinite(result.simulation.profitablePercent)?result.simulation.profitablePercent:null;
   results.sort((left,right)=>{const a=percentage(left),b=percentage(right);return a===null?b===null?0:1:b===null?-1:direction==='desc'?b-a:a-b;});
  }
  return structuredClone({...info,profitabilityFilter:threshold,offset,limit,totalResults:results.length,results:results.slice(offset,offset+limit).map(result=>({...result,assetMatches:groups.get(result.symbol||result.name)?.matches??0,assetFiles:groups.get(result.symbol||result.name)?.files??0}))});
 };
 const chart=(result:AnalysisResult,occurrence:number):AnalysisChart=>{
  const fixture=charts[`${result.id}:${occurrence}`];if(fixture)return structuredClone(fixture);
  const time=(result.firstTime??Date.UTC(2024,0,5))+occurrence*86400000,index=20+occurrence;
  const fields=['open','high','low','close','volume',...(catalog(request?.dataSource??'dukascopy').fields.filter(field=>!['open','high','low','close','price','volume'].includes(field.toLowerCase())))];
  return{resultId:result.id,name:result.name,symbol:result.symbol,timeframe:result.timeframe,occurrence,totalMatches:result.matches,matchTime:time,matchIndex:index,startIndex:index-8,fields,bars:Array.from({length:17},(_,i)=>({index:index-8+i,time:time+(i-8)*86400000,values:Object.fromEntries(fields.map(field=>[field,field==='open'?100+i:field==='high'?105+i:field==='low'?96+i:field==='close'?103+i:field==='volume'?1000+i:/histogram/.test(field)?(i-8)/10:50+i/2]))}))};
 };
 const api:ScreenerAnalysisBackend={
  async GetScreenerAnalysisCatalog(){return api.GetScreenerAnalysisCatalogForSource('dukascopy');},
  async GetScreenerAnalysisCatalogForSource(source){if(errors.catalog)throw Error(errors.catalog);return catalog(source);},
  async GetScreenerAnalysisView(){if(errors.view)throw Error(errors.view);return structuredClone(view);},
  async SaveScreenerAnalysisView(value){saves.push(structuredClone(value));if(saveGate)await saveGate;if(errors.save)throw Error(errors.save);view=structuredClone(value);sessionStorage.setItem(viewKey,JSON.stringify(view));return structuredClone(view);},
  async GetScreenerSavedConditions(){savedReads++;if(errors.savedList)throw Error(errors.savedList);return structuredClone(savedConditions);},
  async GetScreenerSavedConditionSummaries(){savedReads++;if(errors.savedList)throw Error(errors.savedList);return savedConditions.map(({id,name,request})=>({id,name,request:structuredClone(request)}));},
  async SaveScreenerAnalysisCondition(name,value){
   if(errors.savedWrite)throw Error(errors.savedWrite);
   name=name.trim();if(!name)throw Error('Enter a condition name.');
   if(savedConditions.some(item=>item.name.toLowerCase()===name.toLowerCase()))throw Error('A condition with this name already exists; choose another name.');
   const saved={id:crypto.randomUUID().replaceAll('-',''),name,request:structuredClone(value),analysis:evidence(value)};
   savedConditions.push(saved);persistSaved();return structuredClone(saved);
  },
  async UpdateScreenerAnalysisCondition(id,value){
   if(errors.savedUpdate)throw Error(errors.savedUpdate);
   const index=savedConditions.findIndex(item=>item.id===id);if(index<0)throw Error('Saved condition not found.');
   const previous=savedConditions[index],analysis=evidence(value)??(signalKey(previous.request)===signalKey(value)?previous.analysis:undefined),saved={...previous,request:structuredClone(value),analysis};
   savedConditions[index]=saved;persistSaved();return structuredClone(saved);
  },
  async DeleteScreenerAnalysisCondition(id){
   if(errors.savedDelete)throw Error(errors.savedDelete);
   if(!savedConditions.some(item=>item.id===id))throw Error('Saved condition not found.');
   savedConditions=savedConditions.filter(item=>item.id!==id);persistSaved();
  },
  async RenameScreenerAnalysisCondition(id,name){
   if(errors.savedRename)throw Error(errors.savedRename);
   name=name.trim();if(!name||[...name].length>100||/\p{Cc}/u.test(name))throw Error('Condition name must contain 1–100 characters without control characters.');
   const index=savedConditions.findIndex(item=>item.id===id);if(index<0)throw Error('Saved condition not found.');
   if(savedConditions.some(item=>item.id!==id&&item.name.toLowerCase()===name.toLowerCase()))throw Error('A condition with this name already exists; choose another name.');
   const renamed={...savedConditions[index],name};savedConditions[index]=renamed;
   persistSaved();return structuredClone(renamed);
  },
  async StartScreenerAnalysis(value){if(errors.start)throw Error(errors.start);request=structuredClone(value);analyzedAt=Date.now();info={...info,dataSource:value.dataSource??'dukascopy',tradeSimulation:structuredClone(value.tradeSimulation??null),active:true,error:'',phase:'indexing',total:files().filter(file=>(file.dataSource??'dukascopy')===(value.dataSource??'dukascopy')&&(value.categories==null||value.categories.includes(file.category))&&(!value.period||value.period==='all'||file.timeframe===value.period)).length,completed:0,failed:0,currentFile:'',progress:0,rows:0,totalMatches:0,matchedFiles:0,results:[],totalResults:0};return page(0,10);},
  async GetScreenerAnalysis(offset,limit){reads++;if(errors.status)throw Error(errors.status);return page(offset,limit);},
  async GetScreenerAnalysisFiltered(offset,limit,filter){reads++;if(errors.status)throw Error(errors.status);return page(offset,limit,filter);},
  async CancelScreenerAnalysis(){info={...info,active:false,phase:'cancelled',currentFile:''};return page(0,50);},
  async GetScreenerAnalysisChart(resultID,occurrence,before,after){
   chartRequests.push({resultID,occurrence,before,after});if(errors.chart)throw Error(errors.chart);
   const result=info.results.find(result=>result.id===resultID);if(!result||occurrence<0||occurrence>=result.matches)throw Error('Matching occurrence is unavailable.');
   const response=chart(result,occurrence),delay=chartDelay;if(delay)await new Promise(resolve=>setTimeout(resolve,delay));return response;
  },
 };
 Object.assign(window,{
  __testSetAnalysisCatalog:(value:Partial<AnalysisCatalog>)=>{catalogOverride=structuredClone(value);},
  __testSetAnalysisInfo:(value:Partial<AnalysisInfo>)=>{info={...info,...structuredClone(value)};rememberEvidence();},
  __testAnalysisInfo:()=>structuredClone(info),__testAnalysisRequest:()=>structuredClone(request),__testAnalysisReads:()=>reads,
  __testAnalysisView:()=>structuredClone(view),__testAnalysisSaves:()=>structuredClone(saves),
  __testSavedAnalysisConditions:()=>structuredClone(savedConditions),__testSavedAnalysisConditionsRevision:()=>savedRevision,__testSavedAnalysisConditionsReads:()=>savedReads,
  __testSetAnalysisView:(value:AnalysisRequest)=>{view=structuredClone(value);sessionStorage.setItem(viewKey,JSON.stringify(view));},
  __testAnalysisErrors:(value:typeof errors)=>{errors=structuredClone(value);},
  __testSetAnalysisCharts:(value:Record<string,AnalysisChart>)=>{charts=structuredClone(value);},
  __testAnalysisChartDelay:(value:number)=>{chartDelay=value;},__testAnalysisChartRequests:()=>structuredClone(chartRequests),
  __testAnalysisChartResources:()=>({...analysisChartResources}),
  __testHoldAnalysisSaves:()=>{saveGate=new Promise(resolve=>{releaseSave=resolve;});},
  __testReleaseAnalysisSaves:()=>{releaseSave?.();saveGate=undefined;},
 });
 return api;
}
