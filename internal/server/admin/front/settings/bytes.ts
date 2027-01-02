export const units=[{name:'GiB',scale:2**30},{name:'MiB',scale:2**20},{name:'KiB',scale:2**10}];
export function bytes(s:string,scale:number){
  if(!s)return undefined;
  if(!/^\d{1,16}([.,]\d{1,30})?$/.test(s))return NaN;
  const [whole,fraction='']=s.split(/[.,]/);
  const n=BigInt(whole!+fraction)*BigInt(scale),d=10n**BigInt(fraction.length);
  return n%d===0n&&n/d<=BigInt(Number.MAX_SAFE_INTEGER)?Number(n/d):NaN;
}
export function amount(n:number,scale:number){
  const value=BigInt(n),unit=BigInt(scale);
  let remainder=value%unit,result=String(value/unit);
  if(remainder)result+='.';
  while(remainder){remainder*=10n;result+=String(remainder/unit);remainder%=unit}
  return result;
}
