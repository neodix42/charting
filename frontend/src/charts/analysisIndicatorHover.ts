import type {IChartApi,ISeriesApi,MouseEventParams,Time} from 'lightweight-charts';

export interface AnalysisHoverTarget {field:string;series:ISeriesApi<'Line'>;pane:number}

/** Crosshair dots sit at the selected bar, rather than anywhere along a line.
 * Mouse points and price coordinates both use the active pane's local pixels. */
export function analysisIndicatorAtPointer(chart:IChartApi,event:MouseEventParams<Time>,targets:readonly AnalysisHoverTarget[]):string|null{
 const point=event.point,pane=event.paneIndex;
 if(!point||event.time===undefined||pane===undefined||!Number.isFinite(point.x)||!Number.isFinite(point.y))return null;
 const scale=chart.timeScale(),x=scale.timeToCoordinate(event.time),height=chart.panes()[pane]?.getHeight();
 if(x===null||!Number.isFinite(x)||height===undefined||point.x<0||point.x>scale.width()||point.y<0||point.y>height)return null;
 const preferred=event.hoveredInfo?.series??event.hoveredSeries;
 let closest:{target:AnalysisHoverTarget;distance:number}|undefined;
 for(const target of targets){
  if(target.pane!==pane)continue;
  const {series}=target,options=series.options(),datum=event.seriesData.get(series);
  if(!options.visible||!options.crosshairMarkerVisible||!datum||!('value' in datum)||typeof datum.value!=='number'||!Number.isFinite(datum.value))continue;
  const y=series.priceToCoordinate(datum.value);if(y===null||!Number.isFinite(y))continue;
  const radius=options.crosshairMarkerRadius+options.crosshairMarkerBorderWidth+1,distance=(point.x-x)**2+(point.y-y)**2;
  if(distance>radius**2)continue;
  // At identical positions prefer the native hit, then the last drawn dot.
  if(!closest||distance<closest.distance||distance===closest.distance&&(series===preferred||closest.target.series!==preferred))closest={target,distance};
 }
 return closest?.target.field??null;
}
