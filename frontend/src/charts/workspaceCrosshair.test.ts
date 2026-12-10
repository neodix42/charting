import {describe,expect,it} from 'vitest';
import {containingCandleTime} from './workspaceCrosshair';

describe('workspace crosshair candle coverage',()=>{
 it('uses inclusive opens and exclusive ends without crossing a missing period',()=>{
  const bars=[{time:3600},{time:7200},{time:14400}];
  for(const [time,expected] of [[3599,null],[3600,3600],[7000,3600],[7200,7200],[10800,null],[13500,null],[14400,14400],[18000,null]] as const){
   expect(containingCandleTime(bars,time,3600)).toBe(expected);
  }
  expect(containingCandleTime([],7200,3600)).toBeNull();
 });
});
