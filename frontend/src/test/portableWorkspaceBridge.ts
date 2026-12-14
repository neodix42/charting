import type {PortableWorkspaceBackend} from '../workspace/portableWorkspace';

/** Explicit UI fixtures only. Archive encryption and disk I/O are tested in Go. */
export function portableWorkspaceBridge():PortableWorkspaceBackend {
 let token='';
 const exports:Array<{includeData:boolean;passwordCharacters:number}>=[],imports:Array<{passwordCharacters:number}>=[],cancelled:string[]=[];
 Object.assign(window,{
  __testPortableExports:()=>structuredClone(exports),
  __testPortableImports:()=>structuredClone(imports),
  __testPortableCancelled:()=>[...cancelled],
 });
 return {
  async GetPortableWorkspaceEstimate(includeData){return{settingsBytes:12*1024,dataBytes:includeData?12*1024*1024:0,estimatedZipBytes:includeData?3*1024*1024:6*1024,fileCount:includeData?25:10};},
  async ExportPortableWorkspace(password,includeData){exports.push({includeData,passwordCharacters:[...password].length});return '/explicit-test/cryptodesk-workspace.zip';},
  async ChoosePortableWorkspaceImport(){token=crypto.randomUUID();return{token,filename:'cryptodesk-workspace.zip',passwordRequired:true};},
  async ImportPortableWorkspace(id,password){
   if(!token||id!==token)throw Error('Choose the workspace file again.');
   imports.push({passwordCharacters:[...password].length});
   if(password!=='explicit-test-passphrase')throw Error('Incorrect password or damaged archive.');
   token='';return{imported:true,restartRequired:true};
  },
  async CancelPortableWorkspaceImport(id){cancelled.push(id);if(token===id)token='';},
 };
}
