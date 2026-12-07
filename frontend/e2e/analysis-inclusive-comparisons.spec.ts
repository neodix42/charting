import {test,expect} from '@playwright/test';
import {openTestApp,reloadTestApp} from './helpers/testApp';
import {setAnalysisRightConstant} from './helpers/analysis';

test('inclusive comparisons are available directly and in temporal rules, and survive saved-condition reload and submission',async({page})=>{
 await openTestApp(page);
 await page.evaluate(()=>{
  (window as any).__testSetEnrichmentFiles([{id:'inclusive-file',name:'btcusd-d1-inclusive.csv',symbol:'btcusd',timeframe:'d1',fields:['timestamp','open','high','low','close'],bytes:2048}]);
  (window as any).__testSetAnalysisView({...((window as any).__testAnalysisView()),profitabilityFilter:0});
 });
 await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 const operator=(row:number)=>page.getByLabel(`Condition ${row} operator`,{exact:true});
 for(const [row,type,comparison] of [[1,'aboveOrEqual',''],[2,'belowOrEqual',''],[3,'occurredWithin','aboveOrEqual'],[4,'remainedFor','belowOrEqual']] as const){
  if(row>1)await page.getByRole('button',{name:'Add condition',exact:false}).click();
  await operator(row).selectOption(type);await setAnalysisRightConstant(page,row,'100');
  if(comparison){await page.getByLabel(`Condition ${row} comparison`,{exact:true}).selectOption(comparison);await page.getByLabel(`Condition ${row} bar window`,{exact:true}).fill('2');}
 }
 await expect(operator(1).locator('option[value="aboveOrEqual"]')).toHaveText('Is above or equal');
 await expect(operator(2).locator('option[value="belowOrEqual"]')).toHaveText('Is below or equal');
 await page.getByRole('button',{name:'Save as new',exact:true}).click();
 const save=page.getByRole('dialog',{name:'Save condition',exact:true});await save.getByLabel('Condition name',{exact:true}).fill('Inclusive thresholds');await save.getByRole('button',{name:'Save condition',exact:true}).click();await expect(save).toHaveCount(0);
 await operator(1).selectOption('above');await page.getByRole('button',{name:'Load condition Inclusive thresholds',exact:true}).click();
 await expect(operator(1)).toHaveValue('aboveOrEqual');await expect(operator(2)).toHaveValue('belowOrEqual');
 await reloadTestApp(page);await page.getByRole('tab',{name:'Screener',exact:true}).click();await page.getByRole('tab',{name:'Analysis',exact:true}).click();
 await expect(operator(1)).toHaveValue('aboveOrEqual');await expect(operator(2)).toHaveValue('belowOrEqual');
 await expect(page.getByLabel('Condition 3 comparison',{exact:true})).toHaveValue('aboveOrEqual');await expect(page.getByLabel('Condition 4 comparison',{exact:true})).toHaveValue('belowOrEqual');
 await page.getByRole('button',{name:'Apply conditions',exact:true}).click();
 expect((await page.evaluate(()=>(window as any).__testAnalysisRequest().conditions)).map((condition:any)=>({operator:condition.operator,comparison:condition.comparison,right:condition.right}))).toMatchObject([
  {operator:'aboveOrEqual',right:{kind:'number',value:100}},{operator:'belowOrEqual',right:{kind:'number',value:100}},
  {operator:'occurredWithin',comparison:'aboveOrEqual',right:{kind:'number',value:100}},{operator:'remainedFor',comparison:'belowOrEqual',right:{kind:'number',value:100}},
 ]);
});
