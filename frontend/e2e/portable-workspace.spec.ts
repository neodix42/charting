import {test,expect,type Page} from '@playwright/test';
import {openTestApp} from './helpers/testApp';
import {firstWorkspace} from '../src/workspace/model';

const archivePassword='explicit-test-passphrase';
const settings=(page:Page)=>page.getByRole('dialog',{name:'Workspace settings',exact:true});
const exporting=(page:Page)=>page.getByRole('dialog',{name:'Export protected workspace',exact:true});
const importing=(page:Page)=>page.getByRole('dialog',{name:'Import workspace',exact:true});
const saved=(page:Page)=>page.evaluate(()=>(window as any).__testWorkspace());
async function openPortableSettings(page:Page){
 await page.getByRole('button',{name:'Open settings',exact:true}).click();
 await settings(page).getByRole('tab',{name:'Export',exact:true}).click();
}
async function passwordForExport(page:Page,password=archivePassword){
 await exporting(page).getByLabel('Archive password',{exact:true}).fill(password);
 await exporting(page).getByLabel('Confirm archive password',{exact:true}).fill(password);
}

test('protected export offers downloaded data, reports raw and ZIP sizes, validates passwords and clears them after export',async({page})=>{
 await openTestApp(page);await openPortableSettings(page);
 await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();const dialog=exporting(page);
 await expect(dialog).toContainText('all saved exchange/API credentials');
 const data=dialog.getByRole('checkbox',{name:'Export downloaded data',exact:true});
 await expect(data).not.toBeChecked();
 await expect(dialog.getByLabel('Approximate export sizes',{exact:true})).toContainText('12 MiB');
 await expect(dialog.getByTestId('portable-zip-size')).toHaveText('≈ 6 KiB');
 await data.check();await expect(dialog.getByTestId('portable-zip-size')).toHaveText('≈ 3 MiB');
 const password=dialog.getByLabel('Archive password',{exact:true}),confirmation=dialog.getByLabel('Confirm archive password',{exact:true}),submit=dialog.getByRole('button',{name:'Export ZIP…',exact:true});
 await expect(password).toHaveAttribute('type','password');await expect(confirmation).toHaveAttribute('type','password');
 await passwordForExport(page,'🔒🔒🔒🔒');await expect(submit).toBeDisabled();
 await password.fill(archivePassword);await confirmation.fill('does-not-match');
 await expect(dialog.getByRole('alert')).toHaveText('The passwords do not match.');await expect(submit).toBeDisabled();
 await confirmation.fill(archivePassword);await expect(submit).toBeEnabled();await submit.click();
 await expect(dialog).toHaveCount(0);await expect(page.getByRole('status').filter({hasText:'Workspace exported to /explicit-test/cryptodesk-workspace.zip'})).toBeVisible();
 expect(await page.evaluate(()=>(window as any).__testPortableExports())).toEqual([{includeData:true,passwordCharacters:archivePassword.length}]);
 expect(await page.evaluate(()=>JSON.stringify({session:{...sessionStorage},local:{...localStorage}}))).not.toContain(archivePassword);
 await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await expect(exporting(page).getByLabel('Archive password',{exact:true})).toHaveValue('');
 await expect(exporting(page).getByLabel('Confirm archive password',{exact:true})).toHaveValue('');
});

test('export waits for pending credential saves and current UI autosave before reading settings',async({page})=>{
 await openTestApp(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,configure=api.ConfigureTelegramBotSettings,exportFile=api.ExportPortableWorkspace;
  api.ConfigureTelegramBotSettings=(value,recipient)=>new Promise(resolve=>{(window as any).__releasePortableCredentialSave=async()=>resolve(await configure(value,recipient));});
  api.ExportPortableWorkspace=async(password,includeData)=>{
   (window as any).__portableSavedSnapshot={fontSize:(window as any).__testWorkspace().fontSize,credentialsSaved:(await api.GetTelegramBotSettings()).apiToken==='123:portable_saved_token'};
   return exportFile(password,includeData);
  };
 });
 await page.getByRole('button',{name:'Open settings',exact:true}).click();
 await settings(page).getByRole('tab',{name:'Telegram Bot',exact:true}).click();
 const token=settings(page).getByLabel('Telegram Bot API Token',{exact:true});await expect(token).toBeEnabled();await token.fill('123:portable_saved_token');
 await settings(page).getByRole('button',{name:'Save Telegram Bot settings',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof (window as any).__releasePortableCredentialSave)).toBe('function');
 await settings(page).getByRole('tab',{name:'Appearance',exact:true}).click();await settings(page).getByLabel('Font size',{exact:true}).selectOption('20');
 await settings(page).getByRole('tab',{name:'Export',exact:true}).click();await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await passwordForExport(page);await expect(exporting(page).getByRole('button',{name:'Export ZIP…',exact:true})).toBeDisabled();
 expect(await page.evaluate(()=>(window as any).__testPortableExports())).toEqual([]);
 await page.evaluate(()=>(window as any).__releasePortableCredentialSave());
 await expect(exporting(page).getByRole('button',{name:'Export ZIP…',exact:true})).toBeEnabled();
 await exporting(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__portableSavedSnapshot)).toEqual({fontSize:20,credentialsSaved:true});
});

test('import asks for the ZIP password, retries wrong passwords without changing the workspace, then stages a restart',async({page})=>{
 await openTestApp(page);await openPortableSettings(page);
 await settings(page).getByRole('button',{name:'Import workspace…',exact:true}).click();const dialog=importing(page),password=dialog.getByLabel('Archive password',{exact:true});
 await expect(dialog).toContainText('cryptodesk-workspace.zip');await expect(password).toHaveAttribute('type','password');await expect(password).toHaveAttribute('autocomplete','off');const before=await saved(page);
 await password.fill('wrong-password');await dialog.getByRole('button',{name:'Import and review…',exact:true}).click();
 await expect(dialog.getByRole('alert')).toHaveText('Incorrect password or damaged archive.');await expect(password).toHaveValue('');
 expect(await saved(page)).toEqual(before);
 await password.fill(archivePassword);await dialog.getByRole('button',{name:'Import and review…',exact:true}).click();
 const ready=page.getByRole('dialog',{name:'Workspace import ready',exact:true});
 await expect(ready.getByRole('status')).toContainText('Close and reopen CryptoDesk');await expect(ready.locator('input[type="password"]')).toHaveCount(0);
 expect(await saved(page)).toEqual(before);
 expect(await page.evaluate(()=>(window as any).__testPortableImports())).toHaveLength(2);
 await ready.getByRole('button',{name:'Done',exact:true}).click();
 await expect(settings(page)).toBeVisible();await settings(page).getByRole('button',{name:'Close settings',exact:true}).click();
 await expect(page.getByRole('status').filter({hasText:'Workspace import is ready. Close and reopen CryptoDesk'})).toBeVisible();
 expect(await page.evaluate(()=>JSON.stringify({session:{...sessionStorage},local:{...localStorage}}))).not.toContain(archivePassword);
});

test('export waits for a storage-folder Apply even after switching away from its settings page',async({page})=>{
 await openTestApp(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,configure=api.ConfigureCandleStorage,exportFile=api.ExportPortableWorkspace;
  api.ConfigureCandleStorage=(enabled,directory)=>new Promise(resolve=>{(window as any).__releasePortableFolderSave=async()=>resolve(await configure(enabled,directory));});
  api.ExportPortableWorkspace=async(password,includeData)=>{(window as any).__portableStorageSnapshot=await api.GetCandleStorage();return exportFile(password,includeData);};
 });
 await page.getByRole('button',{name:'Open settings',exact:true}).click();await settings(page).getByRole('tab',{name:'Storage',exact:true}).click();
 await settings(page).getByRole('checkbox',{name:'Keep an additional candle archive',exact:true}).check();
 await settings(page).getByLabel('Candle storage folder',{exact:true}).fill('/chosen/candle-folder');await settings(page).getByRole('button',{name:'Apply candle storage settings',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>typeof (window as any).__releasePortableFolderSave)).toBe('function');
 await settings(page).getByRole('tab',{name:'Export',exact:true}).click();await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await passwordForExport(page);await expect(exporting(page).getByRole('button',{name:'Export ZIP…',exact:true})).toBeDisabled();
 expect(await page.evaluate(()=>(window as any).__testPortableExports())).toEqual([]);
 await page.evaluate(()=>(window as any).__releasePortableFolderSave());await expect(exporting(page).getByRole('button',{name:'Export ZIP…',exact:true})).toBeEnabled();
 await exporting(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await expect.poll(()=>page.evaluate(()=>(window as any).__portableStorageSnapshot)).toMatchObject({enabled:true,directory:'/chosen/candle-folder'});
});

test('legacy JSON needs no password and cancelling the native import confirmation preserves the active workspace',async({page})=>{
 await openTestApp(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!;let calls=0;
  api.ChoosePortableWorkspaceImport=async()=>({token:'legacy-fixture',filename:'legacy-workspace.json',passwordRequired:false});
  api.ImportPortableWorkspace=async(token,password)=>{(window as any).__legacyImportRequest={token,password};calls++;return{imported:calls>1,restartRequired:calls>1};};
 });
 await openPortableSettings(page);
 await settings(page).getByRole('button',{name:'Import workspace…',exact:true}).click();const dialog=importing(page);
 await expect(dialog).toContainText('Legacy JSON restores the saved chart layout and appearance.');await expect(dialog.locator('input[type="password"]')).toHaveCount(0);const before=await saved(page);
 await dialog.getByRole('button',{name:'Import and review…',exact:true}).click();
 await expect(dialog.getByRole('status')).toHaveText('Import cancelled.');
 expect(await page.evaluate(()=>(window as any).__legacyImportRequest)).toEqual({token:'legacy-fixture',password:''});expect(await saved(page)).toEqual(before);
 await dialog.getByRole('button',{name:'Import and review…',exact:true}).click();
 await expect(page.getByRole('dialog',{name:'Workspace import ready',exact:true})).toContainText('Close and reopen CryptoDesk');
});

test('cancelled export forgets passwords, fences stale size estimates and restores keyboard focus',async({page})=>{
 await openTestApp(page);
 await page.evaluate(()=>{
  const api=window.go!.main!.App!,estimate=api.GetPortableWorkspaceEstimate;let calls=0;
  api.GetPortableWorkspaceEstimate=async includeData=>{
   if(!includeData)return estimate(false);
   calls++;
   if(calls===1)return new Promise(resolve=>{(window as any).__releaseOldPortableEstimate=()=>resolve({settingsBytes:123,dataBytes:999*1024*1024,estimatedZipBytes:888*1024*1024,fileCount:3});});
   return{settingsBytes:12*1024,dataBytes:20*1024*1024,estimatedZipBytes:4*1024*1024,fileCount:30};
  };
 });
 await openPortableSettings(page);await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await passwordForExport(page);await expect.poll(()=>page.evaluate(()=>typeof (window as any).__releaseOldPortableEstimate)).toBe('function');
 expect(await page.locator('.app-shell').evaluate(element=>element.inert)).toBe(true);
 await exporting(page).getByLabel('Confirm archive password',{exact:true}).press('Escape');
 await expect(exporting(page)).toHaveCount(0);await expect(settings(page).getByRole('button',{name:'Export ZIP…',exact:true})).toBeFocused();
 await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await expect(exporting(page).getByLabel('Archive password',{exact:true})).toHaveValue('');
 await expect(exporting(page).getByLabel('Approximate export sizes',{exact:true})).toContainText('20 MiB');
 await page.evaluate(()=>(window as any).__releaseOldPortableEstimate());
 await expect(exporting(page).getByLabel('Approximate export sizes',{exact:true})).not.toContainText('999 MiB');
 await exporting(page).getByRole('button',{name:'Cancel',exact:true}).click();
 expect(await page.evaluate(()=>(window as any).__testPortableExports())).toEqual([]);
});

test('unknown archive errors do not display passwords or credentials and failed export clears the password fields',async({page})=>{
 await openTestApp(page);
 await page.evaluate(()=>{window.go!.main!.App!.ExportPortableWorkspace=async password=>{throw Error(`disk operation failed with ${password} and private-api-credential`);};});
 await openPortableSettings(page);await settings(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();await passwordForExport(page);
 await exporting(page).getByRole('button',{name:'Export ZIP…',exact:true}).click();
 await expect(exporting(page).getByRole('alert')).toHaveText('Could not export workspace. Check the destination and saved data folders.');
 await expect(exporting(page).getByLabel('Archive password',{exact:true})).toHaveValue('');await expect(exporting(page).getByLabel('Confirm archive password',{exact:true})).toHaveValue('');
 await expect(page.locator('body')).not.toContainText(archivePassword);await expect(page.locator('body')).not.toContainText('private-api-credential');
});

test('cancelling an import releases its selected file and clears the password without importing',async({page})=>{
 await openTestApp(page);await openPortableSettings(page);await settings(page).getByRole('button',{name:'Import workspace…',exact:true}).click();
 await importing(page).getByLabel('Archive password',{exact:true}).fill(archivePassword);await importing(page).getByRole('button',{name:'Cancel',exact:true}).click();
 await expect(importing(page)).toHaveCount(0);await expect.poll(()=>page.evaluate(()=>(window as any).__testPortableCancelled().length)).toBe(1);
 expect(await page.evaluate(()=>(window as any).__testPortableImports())).toEqual([]);
 await expect(settings(page).getByRole('button',{name:'Import workspace…',exact:true})).toBeFocused();
 await settings(page).getByRole('button',{name:'Import workspace…',exact:true}).click();await expect(importing(page).getByLabel('Archive password',{exact:true})).toHaveValue('');
});

test('workspace recovery offers the same password-protected import flow',async({page})=>{
 const invalid={...firstWorkspace(),tabs:[]};
 await page.addInitScript(workspace=>sessionStorage.setItem('cryptodesk-explicit-test-workspace',JSON.stringify(workspace)),invalid);
 await openTestApp(page);await expect(page.getByText('Workspace recovery required',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Import workspace…',exact:true}).click();
 await importing(page).getByLabel('Archive password',{exact:true}).fill(archivePassword);await importing(page).getByRole('button',{name:'Import and review…',exact:true}).click();
 const ready=page.getByRole('dialog',{name:'Workspace import ready',exact:true});await expect(ready).toContainText('Close and reopen CryptoDesk');await ready.getByRole('button',{name:'Done',exact:true}).click();
 await expect(page.getByRole('status').filter({hasText:'Workspace import is ready.'})).toBeVisible();
});
