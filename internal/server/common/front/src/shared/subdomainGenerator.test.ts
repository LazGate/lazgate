import { afterEach, expect, it, vi } from 'vitest';
import { generateSubdomain } from './subdomainGenerator';

afterEach(()=>vi.unstubAllGlobals());
function replies(...values: unknown[]) {
  const fetcher=vi.fn();
  for(const value of values)fetcher.mockResolvedValueOnce({ok:true,json:async()=>value});
  vi.stubGlobal('fetch',fetcher);return fetcher;
}
it('requests one common word without credentials or referrer',async()=>{
  const fetcher=replies(['Harbor']);expect(await generateSubdomain(1)).toBe('harbor');
  expect(fetcher).toHaveBeenCalledTimes(1);
  expect(fetcher).toHaveBeenCalledWith('https://random-word-api.herokuapp.com/word?number=1&diff=1',expect.objectContaining({credentials:'omit',referrerPolicy:'no-referrer',redirect:'error'}));
});
it('retries exactly once at ten characters and keeps the shorter word',async()=>{
  const fetcher=replies(['abcdefghij'],['abcdefghijkl']);expect(await generateSubdomain(1)).toBe('abcdefghij');expect(fetcher).toHaveBeenCalledTimes(2);
});
it('accepts a shorter retry',async()=>{
  replies(['abcdefghijk'],['maple']);expect(await generateSubdomain(1)).toBe('maple');
});
it('counts the hyphen in the two-word threshold',async()=>{
  const fetcher=replies(['a'.repeat(14),'b'.repeat(15)],['silver','comet']);expect(await generateSubdomain(2)).toBe('silver-comet');expect(fetcher).toHaveBeenCalledTimes(2);
});
it.each([['not valid'],['bad.label'],['<script>'],[],['one','two'],{word:'one'}])('rejects malformed response %j',async(value)=>{
  replies(value);await expect(generateSubdomain(1)).rejects.toThrow();
});
it('does not silently accept an HTTP error',async()=>{
  vi.stubGlobal('fetch',vi.fn(async()=>({ok:false})));await expect(generateSubdomain(1)).rejects.toThrow();
});
it('keeps a valid first choice if the optional retry fails',async()=>{
  replies(['abcdefghij'],null);expect(await generateSubdomain(1)).toBe('abcdefghij');
});
it('rejects names above the DNS limit after two attempts',async()=>{
  const fetcher=replies(['a'.repeat(40),'b'.repeat(40)],['c'.repeat(35),'d'.repeat(35)]);await expect(generateSubdomain(2)).rejects.toThrow();expect(fetcher).toHaveBeenCalledTimes(2);
});
it('honors cancellation even if fetch resolves after abort',async()=>{
  const controller=new AbortController();replies(['harbor']);controller.abort();await expect(generateSubdomain(1,controller.signal)).rejects.toThrow();
});
