export interface PortableWorkspaceEstimate {
 settingsBytes:number;
 dataBytes:number;
 estimatedZipBytes:number;
 fileCount:number;
}
export interface PortableWorkspaceSelection {token:string;filename:string;passwordRequired:boolean}
export interface PortableWorkspaceImportResult {restartRequired:boolean;imported:boolean}
export interface PortableWorkspaceBackend {
 GetPortableWorkspaceEstimate(includeData:boolean):Promise<PortableWorkspaceEstimate>;
 ExportPortableWorkspace(password:string,includeData:boolean):Promise<string>;
 ChoosePortableWorkspaceImport():Promise<PortableWorkspaceSelection>;
 ImportPortableWorkspace(token:string,password:string):Promise<PortableWorkspaceImportResult>;
 CancelPortableWorkspaceImport(token:string):Promise<void>;
}

export const PORTABLE_PASSWORD_MIN_LENGTH=8;
export const PORTABLE_RESTART_MESSAGE='Workspace import is ready. Close and reopen CryptoDesk to apply the imported settings and data.';

export function portableBytes(bytes:number):string {
 if(!Number.isFinite(bytes)||bytes<0)return 'Unavailable';
 const unit=Math.min(4,Math.floor(Math.log(Math.max(1,bytes))/Math.log(1024)));
 return `${(bytes/1024**unit).toLocaleString('en-US',{maximumFractionDigits:unit?1:0})} ${['B','KiB','MiB','GiB','TiB'][unit]}`;
}

// Archive operations handle credentials. Only the facade's fixed, safe messages
// may reach the UI; unexpected transport/backend errors must not echo secrets.
const safeErrors=new Set([
 'Choose a password with at least 8 characters.',
 'Choose a filename ending in .zip.',
 'Incorrect password or damaged archive.',
 'Choose the workspace file again.',
 'A workspace import is already waiting for restart. Restart CryptoDesk before importing another workspace.',
 'Could not read the saved workspace. Save your changes and try again.',
 'Could not open the export file dialog. Try again.',
 'Could not open the import file dialog. Try again.',
 'Could not prepare the import. Try again.',
 'Could not confirm the workspace import. Try again.',
 'Could not estimate workspace size. Check that saved data folders are accessible.',
 'Could not export workspace. Check the destination and saved data folders.',
 'Could not import workspace. The file may be invalid, damaged, or too large.',
 'Could not save the pending import. Check available disk space and try again.',
]);
export function portableError(reason:unknown,fallback:string):string {
 const message=reason instanceof Error?reason.message:typeof reason==='string'?reason:'';
 return safeErrors.has(message)?message:fallback;
}
