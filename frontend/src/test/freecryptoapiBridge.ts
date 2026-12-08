import type {Backend} from '../types';

/** Explicit offline browser fixture. No credential or provider call leaves the test page. */
export function freecryptoapiBridge(){
 const storage='cryptodesk-explicit-test-freecryptoapi';let key=sessionStorage.getItem(storage)??'',reads=0,writes=0,tests=0;
 let errors:{read?:boolean;save?:boolean;test?:boolean}={},gate:Promise<void>|null=null,release:(()=>void)|null=null;
 const api:Pick<Backend,'GetFreeCryptoAPISettings'|'ConfigureFreeCryptoAPI'|'TestFreeCryptoAPI'>={
  async GetFreeCryptoAPISettings(){reads++;if(errors.read)throw Error('Explicit settings read failure');return{configured:!!key};},
  async ConfigureFreeCryptoAPI(value){writes++;if(gate)await gate;if(errors.save)throw Error('Explicit settings save failure');key=value.trim();sessionStorage.setItem(storage,key);return{configured:!!key};},
  async TestFreeCryptoAPI(){tests++;if(errors.test||!key)throw Error('Explicit FreeCryptoAPI access failure');return{configured:true};},
 };
 Object.assign(window,{__testFreeCryptoAPICalls:()=>({reads,writes,tests}),__testFreeCryptoAPIErrors:(value:typeof errors)=>{errors={...value};},__testHoldFreeCryptoAPISaves:()=>{gate=new Promise<void>(resolve=>{release=resolve;});},__testReleaseFreeCryptoAPISaves:()=>{gate=null;release?.();release=null;}});
 return api;
}
