self.onmessage = async (event: MessageEvent<{ signature: string; difficulty: number }>) => {
  const { signature, difficulty } = event.data;
  if (!Number.isInteger(difficulty) || difficulty < 1 || difficulty > 28) { self.postMessage({ error: "Invalid verification difficulty" }); return }
  try {
    const encoder = new TextEncoder(), bytes = Math.floor(difficulty / 8), rest = difficulty % 8;
    for (let nonce = 0; ; nonce++) {
      const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', encoder.encode(`${signature}:${nonce}`)));
      if (hash.slice(0, bytes).every(value => value === 0) && (!rest || (hash[bytes]! & (0xff << (8 - rest))) === 0)) { self.postMessage({ nonce: String(nonce) }); return }
    }
  } catch { self.postMessage({ error: "Could not complete verification" }) }
};
