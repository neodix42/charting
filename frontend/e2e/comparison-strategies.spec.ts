import {test,expect,type Page} from '@playwright/test';
import {openTestApp,reloadTestApp} from './helpers/testApp';

const strategies=(page:Page)=>page.locator('#comparison-strategies-panel');
const month=(page:Page)=>strategies(page).getByRole('combobox',{name:'Strategies starting month',exact:true});
const year=(page:Page)=>strategies(page).getByRole('combobox',{name:'Strategies starting year',exact:true});
const enter=async(page:Page)=>{
 await page.getByRole('tab',{name:'Comparison',exact:true}).click();
 await page.getByRole('tab',{name:'Strategies',exact:true}).click();
 await expect(strategies(page)).toBeVisible();
};

test('selected month drives the backtest and survives section switches and restart',async({page})=>{
 await page.clock.setFixedTime(new Date('2026-07-14T12:00:00Z'));
 await openTestApp(page);await enter(page);
 await expect(month(page)).toHaveValue('01');await expect(year(page)).toHaveValue('2021');
 await year(page).selectOption('2024');await month(page).selectOption('06');
 await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonView().strategies?.startMonth)).toBe('2024-06');
 // Supply explicit offline source closes. The production simulator and UI choose
 // the review dates; the bridge never computes a strategy result.
 await page.evaluate(()=>{
  const day=86400,anchor=Date.UTC(2023,0,1)/1000,latest=Date.UTC(2026,6,13)/1000;
  const groups:Record<number,unknown[]>={};
  for(let year=2024;year<=2026;year++){
   const strategyCloses=[];
   for(let time=Date.UTC(year,0,1)/1000-92*day;time<=Math.min(Date.UTC(year+1,0,1)/1000-day,latest);time+=day)strategyCloses.push({time,close:100+(time-anchor)/day*.1});
   groups[year]=[{asset:{id:'coinbase|spot|BTC-USD',symbol:'BTC',name:'Bitcoin',exchange:'coinbase',market:'spot',nativeId:'BTC-USD',quoteAsset:'USD'},rank:1,error:'',points:[],strategyCloses}];
  }
  (window as any).__testComparisonStrategySeries(groups);
 });
 await strategies(page).getByRole('combobox',{name:'Strategy',exact:true}).selectOption('B');
 await strategies(page).getByRole('combobox',{name:'Strategies asset universe',exact:true}).selectOption('100');
 await strategies(page).getByRole('spinbutton',{name:'Strategies starting capital',exact:true}).fill('12345.67');
 await strategies(page).getByRole('combobox',{name:'Strategies portfolio mode',exact:true}).selectOption('reset');
 await strategies(page).getByRole('checkbox',{name:'Daily defensive exits (experimental)',exact:true}).check();
 await strategies(page).getByRole('button',{name:'Run backtest',exact:true}).click();
 const history=strategies(page).getByRole('heading',{name:'Historical performance — Strategy B',exact:true});
 await expect(history).toBeVisible();
 expect(await page.evaluate(()=>(window as any).__testComparisonPercentageRequests().map((request:any)=>({year:request.year,lookback:request.lookback,limit:request.limit})))).toEqual([{year:2024,lookback:90,limit:100},{year:2025,lookback:90,limit:100},{year:2026,lookback:90,limit:100}]);
 await expect(strategies(page)).toContainText('2024-06-01 to 2026-07-13 UTC');
 await strategies(page).getByText(/^Rotation and defensive exit history/).click();
 const first=strategies(page).getByRole('table',{name:'Strategy rotation log'}).locator('tbody tr').first();
 await expect(first.locator('td').nth(0)).toHaveText('2024-06-01');
 await expect(first.locator('td').nth(1)).toHaveText('2024-05-30');
 await expect(strategies(page).getByRole('table',{name:'Annual strategy performance'}).locator('tbody tr')).toHaveCount(3);

 await month(page).selectOption('09');await expect(history).toHaveCount(0);
 await strategies(page).getByRole('button',{name:'Run backtest',exact:true}).click();
 await expect(history).toBeVisible();await expect(strategies(page)).toContainText('2024-09-01 to 2026-07-13 UTC');
 await page.getByRole('tab',{name:'Daily change',exact:true}).click();
 await page.getByRole('tab',{name:'Strategies',exact:true}).click();
 await expect(month(page)).toHaveValue('09');await expect(year(page)).toHaveValue('2024');
 await reloadTestApp(page);await enter(page);
 await expect(month(page)).toHaveValue('09');await expect(year(page)).toHaveValue('2024');
 await expect(strategies(page).getByRole('combobox',{name:'Strategy',exact:true})).toHaveValue('B');
 await expect(strategies(page).getByRole('combobox',{name:'Strategies asset universe',exact:true})).toHaveValue('100');
 await expect(strategies(page).getByRole('spinbutton',{name:'Strategies starting capital',exact:true})).toHaveValue('12345.67');
 await expect(strategies(page).getByRole('combobox',{name:'Strategies portfolio mode',exact:true})).toHaveValue('reset');
 await expect(strategies(page).getByRole('checkbox',{name:'Daily defensive exits (experimental)',exact:true})).toBeChecked();
});

test('month controls respect the completed UTC boundary and surface save failures',async({page})=>{
 await page.clock.setFixedTime(new Date('2026-07-01T00:00:00Z'));
 await openTestApp(page);await enter(page);
 await month(page).selectOption('12');await year(page).selectOption('2026');
 await expect(month(page)).toHaveValue('06');
 for(const name of ['July','August','September','October','November','December'])await expect(month(page).getByRole('option',{name,exact:true})).toBeDisabled();
 await expect(year(page).getByRole('option',{name:'2027',exact:true})).toHaveCount(0);
 await expect(strategies(page).getByRole('button',{name:'Run backtest',exact:true})).toBeEnabled();
 await page.evaluate(()=>(window as any).__testComparisonErrors({save:'Disk is full'}));
 await month(page).selectOption('05');
 await expect(page.getByRole('alert')).toContainText('Could not save Comparison choices: Disk is full');
 await page.evaluate(()=>(window as any).__testComparisonErrors({}));
 await page.getByRole('button',{name:'Retry saving',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__testComparisonView().strategies?.startMonth)).toBe('2026-05');
 await expect(page.getByRole('alert')).toHaveCount(0);
});
