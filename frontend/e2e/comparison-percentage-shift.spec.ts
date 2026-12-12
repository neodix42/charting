import {test,expect} from '@playwright/test';
import {openTestApp} from './helpers/testApp';

test('Percentage Daily Shift shows monthly momentum and close in the same cell and releases charts',async({page})=>{
 await openTestApp(page);
 await page.getByRole('tab',{name:'Comparison',exact:true}).click();
 const panel=page.locator('#comparison-panel');
 await expect(panel.getByRole('tab',{name:'Daily change',exact:true})).toHaveAttribute('aria-selected','true');
 await panel.getByRole('tab',{name:'Percentage Daily Shift',exact:true}).click();
 const shift=panel.getByRole('tabpanel',{name:'Percentage Daily Shift'});
 await expect(shift).toBeVisible();
 await expect(panel.locator('#comparison-daily-panel')).toBeHidden();
 const table=shift.getByRole('table',{name:'Monthly momentum and signal closing prices'});
 await expect(table).toBeVisible();
 await expect(table.locator('thead th')).toHaveCount(13);
 const near=table.locator('tbody tr').filter({has:page.getByText('NEAR',{exact:true})});
 await expect(near).toHaveCount(1);
 await expect(near.locator('td').first().locator('strong')).toHaveText('+53.80%');
 await expect(near.locator('td').first().locator('small')).toHaveText('2.961 USDC');
 await expect(near.locator('td').nth(1)).toContainText('—');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonChartResources())).toEqual({charts:0,observers:0,listeners:0});
 await shift.getByLabel('Percentage shift lookback').selectOption('30');
 await expect(near.locator('td').first().locator('strong')).toHaveText('+30.00%');
 await panel.getByRole('tab',{name:'Daily change',exact:true}).click();
 await expect(panel.locator('#comparison-daily-panel')).toBeVisible();
 await expect(shift).toHaveCount(0);
});
