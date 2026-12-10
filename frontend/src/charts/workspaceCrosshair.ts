import {createContext} from 'react';
import type {UTCTimestamp} from 'lightweight-charts';

export interface WorkspaceCrosshairPosition {
 time:UTCTimestamp;
 heightRatio:number;
}

/** Resolve a coarser candle only when it actually covers the shared instant. */
export function containingCandleTime(bars:readonly {time:number}[],time:number,interval:number):UTCTimestamp|null{
 let left=0,right=bars.length;
 while(left<right){
  const middle=(left+right)>>>1;
  if(bars[middle].time<=time)left=middle+1;
  else right=middle;
 }
 const bar=bars[left-1];
 return bar&&time<bar.time+interval?bar.time as UTCTimestamp:null;
}

type ApplyCrosshair=(position:WorkspaceCrosshairPosition|null)=>void;

/** One coordinator per mounted grid. Pointer motion does not rerender the grid. */
export class WorkspaceCrosshair {
 private readonly charts=new Map<string,ApplyCrosshair>();
 private current:(WorkspaceCrosshairPosition&{owner:string})|null=null;

 register(id:string,apply:ApplyCrosshair){
  this.charts.set(id,apply);
  this.refresh(id);
  return()=>{this.charts.delete(id);this.clear(id);};
 }

 move(owner:string,position:WorkspaceCrosshairPosition){
  if(this.current?.owner===owner&&this.current.time===position.time&&this.current.heightRatio===position.heightRatio)return;
  this.current={owner,...position};
  for(const [id,apply] of this.charts)if(id!==owner)apply(position);
 }

 clear(owner?:string){
  const current=this.current;
  if(!current||owner!==undefined&&current.owner!==owner)return;
  this.current=null;
  for(const [id,apply] of this.charts)if(id!==current.owner)apply(null);
 }

 refresh(id:string){
  if(this.current&&this.current.owner!==id)this.charts.get(id)?.(this.current);
 }

 owns(id:string){return this.current?.owner===id;}
}

export const WorkspaceCrosshairContext=createContext<WorkspaceCrosshair|null>(null);
