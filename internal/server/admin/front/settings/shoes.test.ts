import {describe,expect,it} from 'vitest';
import {amount,bytes,units} from './bytes';
import {shoesDraft,shoesPayload,shoesErrors} from './shoes';
import {reviewValues} from './configuration';
describe('Shoes',()=>{
  it('round-trips byte sizes without rounding',()=>{
    for(const n of [1200,1444,1452,16384,1048576,1073741824,Number.MAX_SAFE_INTEGER]){
      for(const {scale} of units)expect(bytes(amount(n,scale),scale)).toBe(n);
    }
    expect(bytes('1,5',1024)).toBe(1536);
    expect(bytes('.01',1024)).toBeNaN();
    expect(bytes('0.01',1024)).toBeNaN();
  });
  it('keeps auto, hidden fragments and unchanged password',()=>{
    const draft=shoesDraft();draft.endpoint_host='test.example.org';
    const original=shoesPayload(draft);
    expect(shoesErrors(draft)).toEqual({});
    expect(original.settings).toMatchObject({workers:0,endpoints:0,log_level:'error',datagram_tx_queue:1048576,datagram_rx_queue:262144});
    const d=shoesDraft({...original,acl_set:true,outbound_set:true,obfs_password_set:true});
    d.settings.salamander='';d.settings.acl_yaml='';d.settings.outbound_yaml='';
    expect(shoesErrors(d)).toEqual({});
    expect(shoesPayload(d).settings).not.toHaveProperty('acl_yaml');
    expect(shoesPayload(d).settings).not.toHaveProperty('outbound_yaml');
    d.fragments_loaded=true;
    expect(shoesPayload(d).settings.acl_yaml).toBe('');
    d.settings.salamander='Ю';
    expect(shoesErrors(d)).toHaveProperty(['settings.salamander']);
    d.settings.salamander='ЮЮ';
    expect(shoesErrors(d)).toEqual({});
    d.obfs_enabled=false;
    expect(shoesPayload(d).settings).not.toHaveProperty('salamander');
  });
  it('keeps routing secrets out of the installation summary',()=>{
    const s=shoesDraft();
    s.settings.salamander='canary-password';
    s.settings.acl_yaml='canary-acl';
    s.settings.outbound_yaml='canary-outbound';
    s.web_enabled=true;
    s.settings.masquerade.content='canary-content';
    expect(JSON.stringify(reviewValues('shoes',shoesPayload(s)))).not.toContain('canary');
  });
});
it('validates DNS transport fields before submitting either wizard',()=>{
  const d=shoesDraft();
  for(const entry of [{url:'system',ip_strategy:'ipv4_only'},{url:'system',attempts:2},
    {url:'udp://192.0.2.1',server_name:'dns.example.org'},{url:'tls://dns.example.org/path'},
    {url:'https://dns.example.org/dns-query?ignored'},{url:'tcp://192.0.2.1',native_cache_secs:60},
    {url:'tls://dns.example.org',bootstrap_url:'udp://dns.example.org'}]){
    d.dns_json=JSON.stringify([entry]);
    expect(shoesErrors(d)).toHaveProperty('dns_json');
  }
  d.dns_json=JSON.stringify([{url:'system',native_cache_secs:0},{url:'udp://[2001:db8::1]:53'},
    {url:'https://dns.example.org/dns-query',bootstrap_url:'system'},{url:'tls://192.0.2.1',server_name:'dns.example.org'}]);
  expect(shoesErrors(d)).not.toHaveProperty('dns_json');
});
it('checks shared and conflicting website listeners',()=>{
  const d=shoesDraft();
  d.web_enabled=true;
  const fields=(http:string,https:string,redirect=false)=>{
    d.settings.masquerade={mode:'manual',status:200,listen_http:http,listen_https:https,force_https:redirect};
    return Object.keys(shoesErrors(d)).filter(k=>k.startsWith('settings.masquerade.'));
  };
  expect(fields('192.0.2.41:80','[::]:443',true)).toEqual([]);
  expect(fields('127.0.0.1:8080','')).toEqual([]);
  for(const [a,b] of [['127.0.0.1:80',''],['','[::]:80'],['[::]:8443','0.0.0.0:8443'],['::1:80',''],['bad:80','']]){
    expect(fields(a!,b!)).not.toEqual([]);
  }
  expect(fields('[::]:80','',true)).not.toEqual([]);
});
