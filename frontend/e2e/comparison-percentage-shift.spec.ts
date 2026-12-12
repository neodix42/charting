import {test,expect} from '@playwright/test';
import {openTestApp} from './helpers/testApp';

const rankedTab='Ranked montly change';
const lastCloseHeader='Last close 11 Dec 2026';

test('Ranked monthly change shows momentum and close in the same cell and releases charts',async({page})=>{
 await page.clock.setFixedTime(new Date('2026-12-12T12:00:00Z'));
 await openTestApp(page);
 await page.getByRole('tab',{name:'Comparison',exact:true}).click();
 const panel=page.locator('#comparison-panel');
 await expect(panel.getByRole('tab',{name:'Daily change',exact:true})).toHaveAttribute('aria-selected','true');
 await panel.getByRole('tab',{name:rankedTab,exact:true}).click();
 const shift=panel.getByRole('tabpanel',{name:rankedTab,exact:true});
 await expect(shift).toBeVisible();
 await expect(panel.locator('#comparison-daily-panel')).toBeHidden();
 const table=shift.getByRole('table',{name:'Monthly momentum and signal closing prices'});
 await expect(table).toBeVisible();
 await expect(table.locator('thead th')).toHaveCount(15);
 await expect(table.locator('thead th').first().getByRole('button',{name:'Rank',exact:true})).toBeVisible();
 const latestHeader=table.getByRole('columnheader').filter({has:page.getByRole('button',{name:lastCloseHeader,exact:true})});
 await expect(latestHeader).toContainText('90-day momentum');
 const count=shift.getByLabel('Percentage shift assets');
 await expect(count).toHaveValue('30');
 const near=table.locator('tbody tr').filter({has:page.getByText('NEAR',{exact:true})});
 await expect(near).toHaveCount(1);
 await expect(near.locator('td').first()).toHaveText('16');
 await expect(near.locator('td').nth(1).locator('strong')).toHaveText('+53.80%');
 await expect(near.locator('td').nth(1).locator('small')).toHaveText('2.961 USDC');
 await expect(near.locator('td').nth(2)).toContainText('—');
 const lastClose=near.locator('td').last(),latestMomentum=lastClose.locator('strong'),latestPrice=lastClose.locator('small');
 await expect(latestMomentum).toHaveText('+12.34%');
 await expect(latestPrice).toHaveText('3.125 USDC');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonChartResources())).toEqual({charts:0,observers:0,listeners:0});
 await shift.getByLabel('Percentage shift lookback').selectOption('30');
 await expect(near.locator('td').nth(1).locator('strong')).toHaveText('+30.00%');
 await expect(latestMomentum).toHaveText('+12.34%');
 await expect(latestPrice).toHaveText('3.125 USDC');
 const ranks=table.locator('tbody tr td:first-child');
 await expect(ranks).toHaveText(['16']);
 await count.selectOption('50');await expect(ranks).toHaveText(['16','40']);
 await count.selectOption('100');await expect(ranks).toHaveText(['16','40','85']);
 const refresh=shift.getByRole('button',{name:'Refresh momentum'});
 const geometry=await refresh.evaluate(button=>{
  const control=button.getBoundingClientRect(),toolbar=button.parentElement!.getBoundingClientRect(),selector=button.parentElement!.querySelector('select')!.getBoundingClientRect();
  return {width:control.width,rightInset:toolbar.right-control.right,bottomDiff:Math.abs(control.bottom-selector.bottom)};
 });
 expect(geometry.width).toBeLessThan(200);
 expect(geometry.rightInset).toBeLessThan(20);
 expect(geometry.bottomDiff).toBeLessThan(2);
 await panel.getByRole('tab',{name:'Daily change',exact:true}).click();
 await expect(panel.locator('#comparison-daily-panel')).toBeVisible();
 await expect(shift).toHaveCount(0);
});

test('Ranked monthly change highlights whole rows and sorts by rank, month and latest momentum',async({page})=>{
 await page.clock.setFixedTime(new Date('2026-12-12T12:00:00Z'));
 await openTestApp(page);
 await page.getByRole('tab',{name:'Comparison',exact:true}).click();
 const panel=page.locator('#comparison-panel');
 await panel.getByRole('tab',{name:rankedTab,exact:true}).click();
 const shift=panel.getByRole('tabpanel',{name:rankedTab,exact:true});
 const assets=shift.getByLabel('Percentage shift assets');
 await assets.selectOption('100');
 const table=shift.getByRole('table',{name:'Monthly momentum and signal closing prices'});
 const ranks=table.locator('tbody tr td:first-child');
 const rankHeader=table.getByRole('columnheader',{name:'Rank',exact:true});
 const rankButton=rankHeader.getByRole('button',{name:'Rank',exact:true});
 await expect(rankHeader).toHaveAttribute('aria-sort','ascending');
 await expect(ranks).toHaveText(['16','40','85']);

 const near=table.locator('tbody tr').filter({has:page.getByText('NEAR',{exact:true})});
 const rowColors=()=>near.locator(':scope > *').evaluateAll(cells=>cells.map(cell=>getComputedStyle(cell).backgroundColor));
 const plainColors=await rowColors();
 const unchangedCells=async()=>{
  const highlighted=await rowColors();
  return highlighted.filter((color,index)=>color===plainColors[index]).length;
 };
 expect(plainColors).toHaveLength(15);
 await near.getByText('NEAR',{exact:true}).hover();
 await expect.poll(unchangedCells).toBe(0);
 await assets.hover();
 await expect.poll(rowColors).toEqual(plainColors);

 const assertSort=async(label:string,descending:string[],ascending:string[])=>{
  const button=table.getByRole('button',{name:label,exact:true});
  const header=table.getByRole('columnheader').filter({has:page.getByRole('button',{name:label,exact:true})});
  await button.click();
  await expect(header).toHaveAttribute('aria-sort','descending');
  await expect(ranks).toHaveText(descending);
  await button.click();
  await expect(header).toHaveAttribute('aria-sort','ascending');
  await expect(ranks).toHaveText(ascending);
 };
 await assertSort('Jan',['16','40','85'],['40','16','85']);
 await rankButton.click();
 await expect(rankHeader).toHaveAttribute('aria-sort','ascending');
 await expect(ranks).toHaveText(['16','40','85']);
 await expect(table.getByRole('columnheader',{name:'Jan',exact:true})).not.toHaveAttribute('aria-sort','ascending');
 await rankButton.click();
 await expect(rankHeader).toHaveAttribute('aria-sort','descending');
 await expect(ranks).toHaveText(['85','40','16']);
 await assertSort(lastCloseHeader,['40','16','85'],['16','40','85']);
 await expect(rankHeader).not.toHaveAttribute('aria-sort','descending');
 const zenLatest=table.locator('tbody tr').filter({has:page.getByText('ZEN',{exact:true})}).locator('td').last();
 await expect(zenLatest.locator('strong')).toHaveText('—');
 await expect(zenLatest.locator('small')).toHaveText('7.5 USDT');
});
