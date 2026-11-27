export async function generateSubdomain(words: 1 | 2, signal?: AbortSignal): Promise<string> {
  const threshold = words === 1 ? 10 : 30;
  async function request(): Promise<string> {
    const response = await fetch(`https://random-word-api.herokuapp.com/word?number=${words}&diff=1`, {
      signal: AbortSignal.any([AbortSignal.timeout(8000), ...(signal ? [signal] : [])]),
      credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'error', cache: 'no-store',
    });
    if (!response.ok) throw new Error('Word generation failed');
    const data: unknown = await response.json();
    if (!Array.isArray(data) || data.length !== words || !data.every(word => typeof word === 'string' && /^[a-z]+$/i.test(word) && word.length <= 63)) {
      throw new Error('Invalid word response');
    }
    return data.join('-').toLowerCase();
  }
  let result = await request();
  if (result.length >= threshold) {
    try {
      const alternative = await request();
      if (alternative.length < result.length) result = alternative;
    } catch (error) {
      // A failed optional retry should not discard an already valid name.
      if (signal?.aborted || result.length > 63) throw error;
    }
  }
  signal?.throwIfAborted();
  if (result.length > 63) throw new Error('Generated name is too long');
  return result;
}
