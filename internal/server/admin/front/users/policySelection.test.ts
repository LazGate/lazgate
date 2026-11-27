import { expect,it } from 'vitest';
import { effectivePolicies,normalizePolicySelection,noPolicy } from './policySelection';
it('keeps no-policy mutually exclusive and restores it after clearing',()=>{
 expect(normalizePolicySelection([noPolicy,'a'],[noPolicy])).toEqual(['a']);
 expect(normalizePolicySelection(['a',noPolicy],['a'])).toEqual([noPolicy]);
 expect(normalizePolicySelection([],['a'])).toEqual([noPolicy]);
});
it('unions nodes and uses the maximum limit, not the sum',()=>{
 const choices=[{id:'a',name:'A',allowed_node_ids:['1'],connection_limit:1},{id:'b',name:'B',allowed_node_ids:['2'],connection_limit:3},{id:'c',name:'C',allowed_node_ids:null,connection_limit:-1}];
 const policy=effectivePolicies(choices,['a','b']);expect([...policy.nodes]).toEqual(['1','2']);expect(policy.limit).toBe(3);
 expect(effectivePolicies(choices,['a','c']).limit).toBe(-1);
 expect(effectivePolicies(choices,[noPolicy]).limit).toBe(0);
});
