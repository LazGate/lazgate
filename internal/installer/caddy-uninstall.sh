#!/bin/sh
set -eu
LAZGATE_PROCEDURE_PATH=$0
export LAZGATE_PROCEDURE_PATH
exec python3 - 'caddy' "$@" 3<&0 <<'LAZGATE_UNINSTALL_PYTHON'
UFW_CHANGE_SOURCE = __import__('base64').b64decode('IiIiQ2hhbmdlIG9uZSBwbGFubmVkIFVGVyBydWxlIHdpdGhvdXQgcmVwbGFjaW5nIGZvcmVpZ24gcnVsZXMgb3IgcmVsb2FkaW5nLiIiIgppbXBvcnQgZmNudGwKaW1wb3J0IGhhc2hsaWIKaW1wb3J0IG9zCmltcG9ydCBydW5weQppbXBvcnQgc3RhdAppbXBvcnQgc2hsZXgKaW1wb3J0IHN1YnByb2Nlc3MKaW1wb3J0IHN5cwoKaW1wb3J0IHVmdy5iYWNrZW5kX2lwdGFibGVzCmltcG9ydCB1ZncuY29tbW9uCmltcG9ydCB1ZncudXRpbAoKCmRlZiBhc3NlcnRfc2NvcGVkX2RlbHRhKGJlZm9yZSwgYWZ0ZXIsIGV4cGVjdGVkLCBydWxlLCByZW1vdmUpOgogICAgIyBVRlcgcmVnZW5lcmF0ZXMgdGhlIGVudGlyZSBmaWxlIGZyb20gaXRzIENMSSB0dXBsZXMuIEV2ZW4gYW4KICAgICMgYXBwYXJlbnRseSBoYXJtbGVzcyBDTEkgYXBwZW5kIGNhbiBkaXNjYXJkIGhhbmQtd3JpdHRlbiBydWxlcy4KICAgIG9sZCA9IFtsaW5lIGZvciBsaW5lIGluIGJlZm9yZS5zcGxpdGxpbmVzKCkgaWYgbGluZS5zdHJpcCgpXQogICAgbmV3ID0gW2xpbmUgZm9yIGxpbmUgaW4gYWZ0ZXIuc3BsaXRsaW5lcygpIGlmIGxpbmUuc3RyaXAoKV0KICAgIGxhcmdlciwgc21hbGxlciA9IChvbGQsIG5ldykgaWYgcmVtb3ZlIGVsc2UgKG5ldywgb2xkKQogICAgbWFya2VyID0gJyBjb21tZW50PScgKyBydWxlLmNvbW1lbnQKICAgIGxvY2F0aW9ucyA9IFtpIGZvciBpLCBsaW5lIGluIGVudW1lcmF0ZShsYXJnZXIpCiAgICAgICAgICAgICAgICAgaWYgbGluZS5zdGFydHN3aXRoKCcjIyMgdHVwbGUgIyMjICcpIGFuZCBsaW5lLmVuZHN3aXRoKG1hcmtlcildCiAgICBpZiBsZW4obG9jYXRpb25zKSA9PSAxOgogICAgICAgIGluZGV4ID0gbG9jYXRpb25zWzBdCiAgICAgICAgaWYgKGluZGV4ICsgMSA8IGxlbihsYXJnZXIpIGFuZCBzaGxleC5zcGxpdChsYXJnZXJbaW5kZXggKyAxXSkgPT0gZXhwZWN0ZWQKICAgICAgICAgICAgICAgIGFuZCBsYXJnZXJbOmluZGV4XSArIGxhcmdlcltpbmRleCArIDI6XSA9PSBzbWFsbGVyKToKICAgICAgICAgICAgcmV0dXJuCiAgICByYWlzZSBSdW50aW1lRXJyb3IoJ1VGVyB3b3VsZCByZXdyaXRlIHVucmVsYXRlZCBwZXJzaXN0ZW50IGZpcmV3YWxsIGNvbmZpZ3VyYXRpb24nKQoKCmRlZiByZWFkX3J1bGVfZmlsZShwYXRoKToKICAgIHdpdGggb3MuZmRvcGVuKG9zLm9wZW4ocGF0aCwgb3MuT19SRE9OTFkgfCBvcy5PX05PRk9MTE9XKSwgJ3JiJykgYXMgcnVsZXM6CiAgICAgICAgaW5mbyA9IG9zLmZzdGF0KHJ1bGVzLmZpbGVubygpKQogICAgICAgIGlmIG5vdCBzdGF0LlNfSVNSRUcoaW5mby5zdF9tb2RlKSBvciBpbmZvLnN0X3VpZCAhPSAwIG9yIGluZm8uc3RfbW9kZSAmIDBvMDIyOgogICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ3Vuc2FmZSBVRlcgcnVsZXMgZmlsZScpCiAgICAgICAgcmV0dXJuIHJ1bGVzLnJlYWQoKQoKCmRlZiBjaGFuZ2UoKToKICAgIG9wZXJhdGlvbiwgZmFtaWx5LCBleHBlY3RlZF9kaWdlc3QsICphcmdzID0gc3lzLmFyZ3ZbMTpdCiAgICBpZiBvcGVyYXRpb24gbm90IGluICgnYXBwZW5kJywgJ3ZlcmlmeScsICd2ZXJpZnktYWJzZW50JywgJ3JlbW92ZScpIG9yIGZhbWlseSBub3QgaW4gKCc0JywgJzYnKSBvciBub3QgYXJnczoKICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ2ludmFsaWQgVUZXIHJ1bGUgY2hhbmdlIHJlcXVlc3QnKQogICAgaWYgb3MuZ2V0ZXVpZCgpICE9IDA6CiAgICAgICAgcmFpc2UgUnVudGltZUVycm9yKCdVRlcgcnVsZSBjaGFuZ2UgcmVxdWlyZXMgcm9vdCcpCgogICAgIyBNYXRjaCB0aGUgVUZXIENMSSdzIFBPU0lYIHJlY29yZCBsb2NrLiBmbG9jaygyKSB3b3VsZCBub3Qgc2VyaWFsaXplCiAgICAjIHdpdGggVUZXLiBBY3F1aXJlIGJlZm9yZSB0aGUgQ0xJIGNvbnN0cnVjdHMgaXRzIGJhY2tlbmQgYW5kIHJlYWRzIGZpbGVzLgogICAgd2l0aCBvcy5mZG9wZW4ob3Mub3BlbignL3J1bi91ZncubG9jaycsIG9zLk9fQ1JFQVQgfCBvcy5PX1JEV1IgfCBvcy5PX05PRk9MTE9XLCAwbzYwMCksICdyKycpIGFzIGxvY2s6CiAgICAgICAgaW5mbyA9IG9zLmZzdGF0KGxvY2suZmlsZW5vKCkpCiAgICAgICAgaWYgbm90IHN0YXQuU19JU1JFRyhpbmZvLnN0X21vZGUpIG9yIGluZm8uc3RfdWlkICE9IDAgb3IgaW5mby5zdF9tb2RlICYgMG8wMjI6CiAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcigndW5zYWZlIFVGVyBsb2NrJykKICAgICAgICBmY250bC5sb2NrZihsb2NrLCBmY250bC5MT0NLX0VYKQogICAgICAgIHBhdGggPSAnL2V0Yy91ZncvdXNlcjYucnVsZXMnIGlmIGZhbWlseSA9PSAnNicgZWxzZSAnL2V0Yy91ZncvdXNlci5ydWxlcycKICAgICAgICBkaWdlc3QgPSBoYXNobGliLnNoYTI1NihyZWFkX3J1bGVfZmlsZShwYXRoKSkuaGV4ZGlnZXN0KCkKICAgICAgICBpZiBkaWdlc3QgIT0gZXhwZWN0ZWRfZGlnZXN0OgogICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ1VGVyBwZXJtYW5lbnQgcnVsZXMgY2hhbmdlZCBzaW5jZSBwbGFubmluZycpCgogICAgICAgIGRlZiBpbmhlcml0ZWRfbG9jayhsb2NrZmlsZSwgZHJ5cnVuKToKICAgICAgICAgICAgaWYgbG9ja2ZpbGUgIT0gJy9ydW4vdWZ3LmxvY2snIG9yIGRyeXJ1bjoKICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcigndW5leHBlY3RlZCBVRlcgbG9jayBwYXJhbWV0ZXJzJykKICAgICAgICAgICAgcmV0dXJuIGxvY2sKCiAgICAgICAgIyBUaGUgQ0xJIHJ1bnMgaW4gdGhpcyBwcm9jZXNzLCB1bmRlciB0aGUgbG9jayBhbHJlYWR5IGFjcXVpcmVkLgogICAgICAgIHVmdy51dGlsLmNyZWF0ZV9sb2NrID0gaW5oZXJpdGVkX2xvY2sKICAgICAgICB1ZncudXRpbC5yZWxlYXNlX2xvY2sgPSBsYW1iZGEgX2xvY2s6IE5vbmUKICAgICAgICBiYWNrZW5kID0gdWZ3LmJhY2tlbmRfaXB0YWJsZXMuVUZXQmFja2VuZElwdGFibGVzCiAgICAgICAgc2V0X3J1bGUgPSBiYWNrZW5kLnNldF9ydWxlCiAgICAgICAgZXhlY3V0ZWQgPSBGYWxzZQoKICAgICAgICBkZWYgZ3VhcmRlZF9zZXRfcnVsZShzZWxmLCBydWxlLCBhbGxvd19yZWxvYWQ9VHJ1ZSk6CiAgICAgICAgICAgIG5vbmxvY2FsIGV4ZWN1dGVkCiAgICAgICAgICAgIGlmIGV4ZWN1dGVkIG9yIHNlbGYuZmlsZXNbJ3J1bGVzNicgaWYgcnVsZS52NiBlbHNlICdydWxlcyddICE9IHBhdGg6CiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ3VuZXhwZWN0ZWQgVUZXIHJ1bGVzIGZpbGUgb3IgcmVwZWF0ZWQgb3BlcmF0aW9uJykKICAgICAgICAgICAgZXhlY3V0ZWQgPSBUcnVlCiAgICAgICAgICAgIHJlbW92ZSA9IG9wZXJhdGlvbiA9PSAncmVtb3ZlJwogICAgICAgICAgICBlbmFibGVkID0gc2VsZi5pc19lbmFibGVkKCkKICAgICAgICAgICAgbW9kZSA9IG9zLmVudmlyb24uZ2V0KCdMQVpHQVRFX0VYUEVDVEVEX1VGV19NT0RFJywgJycpCiAgICAgICAgICAgIGlmIG1vZGUgYW5kIG1vZGUgIT0gKCdhY3RpdmUnIGlmIGVuYWJsZWQgZWxzZSAnaW5hY3RpdmUnKToKICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIG1vZGUgY2hhbmdlZCBzaW5jZSBwbGFubmluZycpCiAgICAgICAgICAgIGlmIGJvb2wocnVsZS52NikgIT0gKGZhbWlseSA9PSAnNicpOgogICAgICAgICAgICAgICAgcmFpc2UgUnVudGltZUVycm9yKCdVRlcgc3RhdGUgb3IgSVAgZmFtaWx5IGNoYW5nZWQnKQogICAgICAgICAgICBpZiBib29sKHJ1bGUucmVtb3ZlKSAhPSByZW1vdmUgb3IgcnVsZS5wb3NpdGlvbiAhPSAwIG9yIHJ1bGUuYWN0aW9uICE9ICdhbGxvdyc6CiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ3JlcXVlc3QgaXMgbm90IGEgc2NvcGVkIFVGVyBhbGxvdyBjaGFuZ2UnKQogICAgICAgICAgICBpZiBub3QgcnVsZS5nZXRfY29tbWVudCgpLnN0YXJ0c3dpdGgoJ2xhemdhdGUtJyk6CiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ21pc3NpbmcgVUZXIHJlc291cmNlIG1hcmtlcicpCiAgICAgICAgICAgIHJ1bGUubm9ybWFsaXplKCkKICAgICAgICAgICAgZGVmIG1hdGNoZXMoKToKICAgICAgICAgICAgICAgIGZvdW5kID0gW10KICAgICAgICAgICAgICAgIGZvciBleGlzdGluZyBpbiBzZWxmLnJ1bGVzNiBpZiBydWxlLnY2IGVsc2Ugc2VsZi5ydWxlczoKICAgICAgICAgICAgICAgICAgICBleGlzdGluZy5ub3JtYWxpemUoKQogICAgICAgICAgICAgICAgICAgIG1hdGNoID0gdWZ3LmNvbW1vbi5VRldSdWxlLm1hdGNoKGV4aXN0aW5nLCBydWxlKQogICAgICAgICAgICAgICAgICAgIGlmIG1hdGNoIDw9IDA6CiAgICAgICAgICAgICAgICAgICAgICAgIGZvdW5kLmFwcGVuZChtYXRjaCkKICAgICAgICAgICAgICAgIHJldHVybiBmb3VuZAoKICAgICAgICAgICAgZXhpc3RpbmcgPSBtYXRjaGVzKCkKICAgICAgICAgICAgaWYgZXhpc3Rpbmcgbm90IGluIChbXSwgWzBdKToKICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIHJ1bGUgaGFzIGV4dGVybmFsIG9yIHVuY2VydGFpbiBvd25lcnNoaXAnKQoKICAgICAgICAgICAgZXhlY3V0YWJsZSA9IHNlbGYuaXA2dGFibGVzIGlmIHJ1bGUudjYgZWxzZSBzZWxmLmlwdGFibGVzCiAgICAgICAgICAgIHByZWZpeCA9ICd1Znc2JyBpZiBydWxlLnY2IGVsc2UgJ3VmdycKICAgICAgICAgICAgc3VmZml4ID0gJ2ZvcndhcmQnIGlmIHJ1bGUuZm9yd2FyZCBlbHNlICdvdXRwdXQnIGlmIHJ1bGUuZGlyZWN0aW9uID09ICdvdXQnIGVsc2UgJ2lucHV0JwogICAgICAgICAgICBjaGFpbiA9IHByZWZpeCArICctdXNlci0nICsgc3VmZml4CiAgICAgICAgICAgICMgVGhlIHN0b2NrIGFwcGVuZCBjb2RlIHJlbW92ZXMgdW5xdWFsaWZpZWQgUkVUVVJOcyBmcm9tIHRoZQogICAgICAgICAgICAjIHRhcmdldCBjaGFpbi4gUHJlc2VydmUgc3VjaCBydWxlcyBieSByZWZ1c2luZyB0aGlzIGxheW91dC4KICAgICAgICAgICAgaWYgZW5hYmxlZDoKICAgICAgICAgICAgICAgIGNoYWluX3J1bGVzID0gc3VicHJvY2Vzcy5jaGVja19vdXRwdXQoW2V4ZWN1dGFibGUsICctdycsICc1JywgJy1TJywgY2hhaW5dLCB0ZXh0PVRydWUpCiAgICAgICAgICAgICAgICBpZiAnLUEgJyArIGNoYWluICsgJyAtaiBSRVRVUk4nIGluIGNoYWluX3J1bGVzLnNwbGl0bGluZXMoKToKICAgICAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ1VGVyB1c2VyIGNoYWluIGNvbnRhaW5zIGFuIGV4dGVybmFsIFJFVFVSTicpCiAgICAgICAgICAgIGVsc2U6CiAgICAgICAgICAgICAgICBydWxlcyA9IHN1YnByb2Nlc3MuY2hlY2tfb3V0cHV0KFtleGVjdXRhYmxlLCAnLXcnLCAnNScsICctUyddLCB0ZXh0PVRydWUpLnNwbGl0bGluZXMoKQogICAgICAgICAgICAgICAgaWYgJy1OICcgKyBjaGFpbiBpbiBydWxlczoKICAgICAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ1VGVyByZXBvcnRzIGRpc2FibGVkIGJ1dCBpdHMgbGl2ZSB1c2VyIGNoYWluIHJlbWFpbnMnKQoKICAgICAgICAgICAgcmVuZGVyZWQgPSBzZWxmLl9nZXRfcnVsZXNfZnJvbV9mb3JtYXR0ZWQoCiAgICAgICAgICAgICAgICAnLUEgJyArIGNoYWluICsgJyAnICsgcnVsZS5mb3JtYXRfcnVsZSgpICsgJ1xuJywgcHJlZml4LCBzdWZmaXgpCiAgICAgICAgICAgIGlmIGxlbihyZW5kZXJlZCkgIT0gMToKICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIHJ1bGUgZXhwYW5kcyBpbnRvIG11bHRpcGxlIHJ1bGVzJykKICAgICAgICAgICAgZXhwZWN0ZWQgPSBzaGxleC5zcGxpdChyZW5kZXJlZFswXSkKICAgICAgICAgICAgaWYgZXhwZWN0ZWRbOjJdICE9IFsnLUEnLCBjaGFpbl06CiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ3VuZXhwZWN0ZWQgVUZXIHJ1bGUgdGFyZ2V0JykKICAgICAgICAgICAgY2hlY2sgPSBbZXhlY3V0YWJsZSwgJy13JywgJzUnLCAnLUMnLCBjaGFpbiwgKmV4cGVjdGVkWzI6XV0KICAgICAgICAgICAgZGVmIGxpdmUoKToKICAgICAgICAgICAgICAgIHJjID0gc3VicHJvY2Vzcy5ydW4oY2hlY2ssIHN0ZG91dD1zdWJwcm9jZXNzLkRFVk5VTEwsIHN0ZGVycj1zdWJwcm9jZXNzLkRFVk5VTEwpLnJldHVybmNvZGUKICAgICAgICAgICAgICAgIGlmIHJjIG5vdCBpbiAoMCwgMSk6CiAgICAgICAgICAgICAgICAgICAgcmFpc2UgUnVudGltZUVycm9yKCdjYW5ub3QgdmVyaWZ5IGxpdmUgVUZXIHJ1bGUnKQogICAgICAgICAgICAgICAgcmV0dXJuIHJjID09IDAKCiAgICAgICAgICAgIGlmIGVuYWJsZWQgYW5kIGxpdmUoKSAhPSBib29sKGV4aXN0aW5nKToKICAgICAgICAgICAgICAgICMgVGhlIGxpZmVjeWNsZSBzYXZlZCBvd25lcnNoaXAgaW50ZW50IGJlZm9yZSBlbnRlcmluZyBoZXJlLgogICAgICAgICAgICAgICAgIyBSZWNvdmVyIHRoZSB3cml0ZS1maWxlL2tlcm5lbCBib3VuZGFyeSB1c2luZyBvbmx5IHRoYXQgZXhhY3QKICAgICAgICAgICAgICAgICMgbWFya2VkIHJ1bGU7IG5ldmVyIHJlbG9hZCBhIHNuYXBzaG90IG92ZXIgbGF0ZXIgY2hhbmdlcy4KICAgICAgICAgICAgICAgIGlmIG9wZXJhdGlvbiA9PSAnYXBwZW5kJyBhbmQgZXhpc3RpbmcgPT0gWzBdIGFuZCBub3Qgc2VsZi5fbmVlZF9yZWxvYWQocnVsZS52Nik6CiAgICAgICAgICAgICAgICAgICAgc3VicHJvY2Vzcy5jaGVja19jYWxsKFtleGVjdXRhYmxlLCAnLXcnLCAnNScsICpleHBlY3RlZF0pCiAgICAgICAgICAgICAgICAgICAgaWYgbm90IGxpdmUoKToKICAgICAgICAgICAgICAgICAgICAgICAgcmFpc2UgUnVudGltZUVycm9yKCdVRlcgcGVuZGluZyBydWxlIHdhcyBub3QgcmVzdG9yZWQgaW4gdGhlIGtlcm5lbCcpCiAgICAgICAgICAgICAgICAgICAgcmV0dXJuICdVRlcgcGVuZGluZyBsaXZlIGFwcGVuZCByZWNvdmVyZWQnCiAgICAgICAgICAgICAgICAjIFdpdGggbm8gcGVyc2lzdGVudCB0dXBsZSwgVUZXJ3MgbGl2ZSBydWxlIGNhcnJpZXMgbm8gdW5pcXVlCiAgICAgICAgICAgICAgICAjIG93bmVyc2hpcCBtYXJrZXIuIEFuIGVxdWl2YWxlbnQgcnVsZSBtYXkgbm93IGJlIGZvcmVpZ247CiAgICAgICAgICAgICAgICAjIHJldGFpbiBpdCBhbmQgdGhlIHBlbmRpbmcgaW50ZW50IGluc3RlYWQgb2YgZ3Vlc3NpbmcuCiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ1VGVyBwZXJtYW5lbnQgYW5kIGxpdmUgcnVsZSBwcmVzZW5jZSBkaWZmZXJzJykKICAgICAgICAgICAgaWYgb3BlcmF0aW9uIGluICgndmVyaWZ5JywgJ3ZlcmlmeS1hYnNlbnQnKToKICAgICAgICAgICAgICAgIGlmIGJvb2woZXhpc3RpbmcpICE9IChvcGVyYXRpb24gPT0gJ3ZlcmlmeScpOgogICAgICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIHJ1bGUgZG9lcyBub3QgaGF2ZSB0aGUgY29uZmlybWVkIHByZXNlbmNlJykKICAgICAgICAgICAgICAgIHJldHVybiAnVUZXIHJlc291cmNlIHZlcmlmaWVkJwogICAgICAgICAgICBpZiBib29sKGV4aXN0aW5nKSAhPSByZW1vdmU6CiAgICAgICAgICAgICAgICByZXR1cm4gJ1VGVyByZXNvdXJjZSBhbHJlYWR5IGluIHJlcXVlc3RlZCBzdGF0ZScKICAgICAgICAgICAgaWYgZW5hYmxlZCBhbmQgc2VsZi5fbmVlZF9yZWxvYWQocnVsZS52Nik6CiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ2NoYW5nZSByZXF1aXJlcyByZWxvYWRpbmcgVUZXJykKICAgICAgICAgICAgd3JpdGVfcnVsZXMgPSBzZWxmLl93cml0ZV9ydWxlcwoKICAgICAgICAgICAgZGVmIHdyaXRlX2FuZF92YWxpZGF0ZSh2Nik6CiAgICAgICAgICAgICAgICBpZiBib29sKHY2KSAhPSAoZmFtaWx5ID09ICc2Jyk6CiAgICAgICAgICAgICAgICAgICAgcmFpc2UgUnVudGltZUVycm9yKCdVRlcgY2hhbmdlZCB0aGUgdGFyZ2V0IHJ1bGVzIGZpbGUnKQogICAgICAgICAgICAgICAgYmVmb3JlID0gcmVhZF9ydWxlX2ZpbGUocGF0aCkKICAgICAgICAgICAgICAgIGlmIGhhc2hsaWIuc2hhMjU2KGJlZm9yZSkuaGV4ZGlnZXN0KCkgIT0gZXhwZWN0ZWRfZGlnZXN0OgogICAgICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIHBlcm1hbmVudCBydWxlcyBjaGFuZ2VkIGJlZm9yZSB3cml0ZScpCiAgICAgICAgICAgICAgICBwYXJ0cyA9IFtdCiAgICAgICAgICAgICAgICB3cml0ZXIgPSB1ZncudXRpbC53cml0ZV90b19maWxlCiAgICAgICAgICAgICAgICB0cnk6CiAgICAgICAgICAgICAgICAgICAgc2VsZi5kcnlydW4gPSBUcnVlCiAgICAgICAgICAgICAgICAgICAgdWZ3LnV0aWwud3JpdGVfdG9fZmlsZSA9IGxhbWJkYSBfZmQsIHRleHQ6IHBhcnRzLmFwcGVuZCh0ZXh0KQogICAgICAgICAgICAgICAgICAgIHdyaXRlX3J1bGVzKHY2KQogICAgICAgICAgICAgICAgZmluYWxseToKICAgICAgICAgICAgICAgICAgICBzZWxmLmRyeXJ1biA9IEZhbHNlCiAgICAgICAgICAgICAgICAgICAgdWZ3LnV0aWwud3JpdGVfdG9fZmlsZSA9IHdyaXRlcgogICAgICAgICAgICAgICAgYXNzZXJ0X3Njb3BlZF9kZWx0YShiZWZvcmUuZGVjb2RlKCksICcnLmpvaW4ocGFydHMpLCBleHBlY3RlZCwgcnVsZSwgcmVtb3ZlKQogICAgICAgICAgICAgICAgaWYgcmVhZF9ydWxlX2ZpbGUocGF0aCkgIT0gYmVmb3JlOgogICAgICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIHBlcm1hbmVudCBydWxlcyBjaGFuZ2VkIGR1cmluZyBwcmV2aWV3JykKICAgICAgICAgICAgICAgIHdyaXRlX3J1bGVzKHY2KQogICAgICAgICAgICAgICAgYXNzZXJ0X3Njb3BlZF9kZWx0YShiZWZvcmUuZGVjb2RlKCksIHJlYWRfcnVsZV9maWxlKHBhdGgpLmRlY29kZSgpLCBleHBlY3RlZCwgcnVsZSwgcmVtb3ZlKQoKICAgICAgICAgICAgZGVmIGNoZWNrZWRfd3JpdGUodjY9RmFsc2UpOgogICAgICAgICAgICAgICAgdHJ5OgogICAgICAgICAgICAgICAgICAgIHdyaXRlX2FuZF92YWxpZGF0ZSh2NikKICAgICAgICAgICAgICAgIGV4Y2VwdCBFeGNlcHRpb24gYXMgZXJyb3I6CiAgICAgICAgICAgICAgICAgICAgIyBVRlcgMC4zNi4yIHN3YWxsb3dzIGdlbmVyaWMgX3dyaXRlX3J1bGVzIGVycm9ycyBiZWZvcmUKICAgICAgICAgICAgICAgICAgICAjIHByb2NlZWRpbmcgdG8gdGhlIGxpdmUgcnVsZSBjaGFuZ2UuIFVGV0Vycm9yIHByb3BhZ2F0ZXMuCiAgICAgICAgICAgICAgICAgICAgcmFpc2UgdWZ3LmNvbW1vbi5VRldFcnJvcihzdHIoZXJyb3IpKSBmcm9tIGVycm9yCgogICAgICAgICAgICBzZWxmLl93cml0ZV9ydWxlcyA9IGNoZWNrZWRfd3JpdGUKICAgICAgICAgICAgb3V0cHV0ID0gc2V0X3J1bGUoc2VsZiwgcnVsZSwgYWxsb3dfcmVsb2FkPUZhbHNlKQogICAgICAgICAgICBpZiBlbmFibGVkIGFuZCBsaXZlKCkgPT0gcmVtb3ZlOgogICAgICAgICAgICAgICAgcmFpc2UgUnVudGltZUVycm9yKCdVRlcgY29tbWFuZCBkaWQgbm90IHByb2R1Y2UgdGhlIGV4cGVjdGVkIGxpdmUgcnVsZScpCiAgICAgICAgICAgIHNlbGYucnVsZXMgPSBbXQogICAgICAgICAgICBzZWxmLnJ1bGVzNiA9IFtdCiAgICAgICAgICAgIHNlbGYuX3JlYWRfcnVsZXMoKQogICAgICAgICAgICBpZiBtYXRjaGVzKCkgIT0gKFtdIGlmIHJlbW92ZSBlbHNlIFswXSk6CiAgICAgICAgICAgICAgICByYWlzZSBSdW50aW1lRXJyb3IoJ1VGVyBjb21tYW5kIGRpZCBub3QgcHJvZHVjZSB0aGUgZXhwZWN0ZWQgcGVybWFuZW50IHJ1bGUnKQogICAgICAgICAgICBpZiByZW1vdmU6CiAgICAgICAgICAgICAgICBzY29wZSA9IGFyZ3NbOmFyZ3MuaW5kZXgoJ2NvbW1lbnQnKV0KICAgICAgICAgICAgICAgIHJlYXNvbiA9IG9zLmVudmlyb24uZ2V0KCdMQVpHQVRFX1VGV19SRU1PVkFMX1JFQVNPTicpCiAgICAgICAgICAgICAgICBwcmludChmIlJlbW92ZWQgVUZXIHJ1bGU6IElQdntmYW1pbHl9IHsnICcuam9pbihzY29wZSl9IiArIChmIiDigJQge3JlYXNvbn0iIGlmIHJlYXNvbiBlbHNlICcnKSwgZmx1c2g9VHJ1ZSkKICAgICAgICAgICAgICAgIHByaW50KCdVRlcgb3duZWQgcnVsZSByZW1vdmFsIHZlcmlmaWVkJywgZmx1c2g9VHJ1ZSkKICAgICAgICAgICAgcmV0dXJuIG91dHB1dAoKICAgICAgICBiYWNrZW5kLnNldF9ydWxlID0gZ3VhcmRlZF9zZXRfcnVsZQogICAgICAgIG9zLmVudmlyb24ucG9wKCdURVNUU1RBVEUnLCBOb25lKQogICAgICAgIHN5cy5hcmd2ID0gWycvdXNyL3NiaW4vdWZ3JywgKmFyZ3NdCiAgICAgICAgdHJ5OgogICAgICAgICAgICBydW5weS5ydW5fcGF0aCgnL3Vzci9zYmluL3VmdycsIHJ1bl9uYW1lPSdfX21haW5fXycpCiAgICAgICAgZXhjZXB0IFN5c3RlbUV4aXQgYXMgZXJyb3I6CiAgICAgICAgICAgIGlmIGVycm9yLmNvZGUgbm90IGluICgwLCBOb25lKToKICAgICAgICAgICAgICAgIHJhaXNlCiAgICAgICAgICAgIGlmIG5vdCBleGVjdXRlZDoKICAgICAgICAgICAgICAgIHJhaXNlIFJ1bnRpbWVFcnJvcignVUZXIGRpZCBub3QgZXhlY3V0ZSB0aGUgc2VsZWN0ZWQgcnVsZSBvcGVyYXRpb24nKSBmcm9tIGVycm9yCgoKaWYgX19uYW1lX18gPT0gJ19fbWFpbl9fJzoKICAgIGNoYW5nZSgpCg==').decode()
UFW_STOCK_HOOKS_SOURCE = __import__('base64').b64decode('c2V0IC1ldQpzdGF0ZT0kKHN5c3RlbWN0bCBzaG93IGZpcmV3YWxsZC5zZXJ2aWNlIC1wIEFjdGl2ZVN0YXRlIC0tdmFsdWUpCmNhc2UgIiRzdGF0ZSIgaW4KIGluYWN0aXZlfGZhaWxlZCkgOzsKICopIHByaW50ZiAnJXNcbicgJ1VGVyBhcHBlbmQgdW5hdmFpbGFibGU6IGZpcmV3YWxsZCBpcyBhY3RpdmUgb3IgdHJhbnNpdGlvbmluZycgPiYyOyBleGl0IDEgOzsKZXNhYwptYW5hZ2U9JChhd2sgLUY9ICcvXltbOnNwYWNlOl1dKk1BTkFHRV9CVUlMVElOU1tbOnNwYWNlOl1dKj0vIHtnc3ViKC9bWzpzcGFjZTpdXS8sICIiLCAkMik7cHJpbnQgJDJ9JyAvZXRjL2RlZmF1bHQvdWZ3KQpjYXNlICIkbWFuYWdlIiBpbiBubykgOzsgKikKIHByaW50ZiAnJXNcbicgJ1VGVyBpbnRlZ3JhdGlvbiByZXF1aXJlcyBNQU5BR0VfQlVJTFRJTlM9bm8gdG8gcHJlc2VydmUgVlBOIGFuZCBjYXNjYWRlIGhvb2tzJyA+JjIKIGV4aXQgMSA7Owplc2FjCnBhY2thZ2VkPSQoZHBrZy1xdWVyeSAtVyAtZj0nJHtDb25mZmlsZXN9JyB1ZncpCmZvciBmaWxlIGluIGJlZm9yZS5pbml0IGFmdGVyLmluaXQgYmVmb3JlLnJ1bGVzIGFmdGVyLnJ1bGVzIGJlZm9yZTYucnVsZXMgYWZ0ZXI2LnJ1bGVzOyBkbwogcGF0aD0iL2V0Yy91ZncvJGZpbGUiCiBpZiAhIHRlc3QgLWUgIiRwYXRoIiAmJiAhIHRlc3QgLUwgIiRwYXRoIjsgdGhlbgogIGNhc2UgIiRmaWxlIiBpbiAqLmluaXQpIGNvbnRpbnVlIDs7IGVzYWMKIGZpCiBpZiAhIHRlc3QgLUwgIiRwYXRoIjsgdGhlbgogIGlmIGNtcCAtcyAiL3Vzci9zaGFyZS91ZncvaXB0YWJsZXMvJGZpbGUiICIkcGF0aCIgfHwgY21wIC1zICIvdXNyL3NoYXJlL3Vmdy8kZmlsZSIgIiRwYXRoIjsgdGhlbgogICBjb250aW51ZQogIGZpCiBmaQogZXhwZWN0ZWQ9JChwcmludGYgJyVzXG4nICIkcGFja2FnZWQiIHwgYXdrIC12IGZpbGU9IiRwYXRoIiAnJDEgPT0gZmlsZSAmJiBORiA9PSAyIHtwcmludCAkMn0nKQogaWYgdGVzdCAtbiAiJGV4cGVjdGVkIiAmJiAhIHRlc3QgLUwgIiRwYXRoIjsgdGhlbgogIGFjdHVhbD0kKG1kNXN1bSAiJHBhdGgiKQogIGlmIHRlc3QgIiR7YWN0dWFsJSUgKn0iID0gIiRleHBlY3RlZCI7IHRoZW4gY29udGludWU7IGZpCiBmaQogcHJpbnRmICclc1xuJyAiVUZXIGFwcGVuZCB1bmF2YWlsYWJsZTogJHBhdGggZGlmZmVycyBmcm9tIHRoZSBwYWNrYWdlZCBmaWx0ZXIgaG9va3MiID4mMjsgZXhpdCAxCmRvbmUKaWYgISBjb21tYW5kIC12IG5mdCA+L2Rldi9udWxsOyB0aGVuCiBiYWNrZW5kPSQoaXB0YWJsZXMgLS12ZXJzaW9uKQogY2FzZSAiJGJhY2tlbmQiIGluICpuZl90YWJsZXMqKQogIHByaW50ZiAnJXNcbicgJ1VGVyBpbnRlZ3JhdGlvbiByZXF1aXJlcyB0aGUgbmZ0IGNvbW1hbmQgdG8gaW5zcGVjdCBuZXRmaWx0ZXIgaG9va3MnID4mMgogIGV4aXQgMSA7OwogZXNhYwplbHNlCiBuZnRfcnVsZXM9JChuZnQgLWogLXQgbGlzdCBydWxlc2V0KQogcHJpbnRmICclc1xuJyAiJG5mdF9ydWxlcyIgfCBweXRob24zIC1jICcKaW1wb3J0IGpzb24KaW1wb3J0IHN5cwoKcHJpb3JpdGllcyA9IHsKICAgICJmaWx0ZXIiOiB7ImlucHV0IjogMCwgImZvcndhcmQiOiAwLCAib3V0cHV0IjogMH0sCiAgICAibmF0IjogeyJwcmVyb3V0aW5nIjogLTEwMCwgImlucHV0IjogMTAwLCAib3V0cHV0IjogLTEwMCwgInBvc3Ryb3V0aW5nIjogMTAwfSwKICAgICJtYW5nbGUiOiBkaWN0LmZyb21rZXlzKCgicHJlcm91dGluZyIsICJpbnB1dCIsICJmb3J3YXJkIiwgIm91dHB1dCIsICJwb3N0cm91dGluZyIpLCAtMTUwKSwKICAgICJyYXciOiBkaWN0LmZyb21rZXlzKCgicHJlcm91dGluZyIsICJvdXRwdXQiKSwgLTMwMCksCiAgICAic2VjdXJpdHkiOiBkaWN0LmZyb21rZXlzKCgiaW5wdXQiLCAiZm9yd2FyZCIsICJvdXRwdXQiKSwgNTApLAp9CmZvciBpdGVtIGluIGpzb24ubG9hZChzeXMuc3RkaW4pWyJuZnRhYmxlcyJdOgogICAgdGFibGUgPSBpdGVtLmdldCgidGFibGUiKQogICAgaWYgdGFibGUgaXMgbm90IE5vbmU6CiAgICAgICAgaWYgdGFibGUuZ2V0KCJmYW1pbHkiKSBub3QgaW4gKCJpcCIsICJpcDYiKSBvciB0YWJsZS5nZXQoIm5hbWUiKSBub3QgaW4gcHJpb3JpdGllcyBvciB0YWJsZS5nZXQoImZsYWdzIik6CiAgICAgICAgICAgIHN5cy5leGl0KCJVRlcgYXBwZW5kIHVuYXZhaWxhYmxlOiBub25zdGFuZGFyZCBuZnRhYmxlcyB0YWJsZSAiICsgc3RyKHRhYmxlKSkKICAgIGNoYWluID0gaXRlbS5nZXQoImNoYWluIikKICAgIGlmIGNoYWluIGlzIE5vbmUgb3IgImhvb2siIG5vdCBpbiBjaGFpbjoKICAgICAgICBjb250aW51ZQogICAgdGFibGUgPSBjaGFpbi5nZXQoInRhYmxlIikKICAgIGhvb2sgPSBjaGFpblsiaG9vayJdCiAgICBraW5kID0gIm5hdCIgaWYgdGFibGUgPT0gIm5hdCIgZWxzZSAicm91dGUiIGlmIHRhYmxlID09ICJtYW5nbGUiIGFuZCBob29rID09ICJvdXRwdXQiIGVsc2UgImZpbHRlciIKICAgIHByaW9yaXR5ID0gcHJpb3JpdGllcy5nZXQodGFibGUsIHt9KS5nZXQoaG9vaykKICAgICMgaXB0YWJsZXMgY3JlYXRlcyBmaXhlZCBiYXNlIGNoYWlucy4gQWRkaXRpb25hbCBob29rcyBjYW4gcnVuIGV2ZW4KICAgICMgd2hlbiB0aGV5IGFyZSBpbnZpc2libGUgdG8gdGhlIGlwdGFibGVzIGZpbHRlci1jaGFpbiB0cmF2ZXJzYWwuCiAgICBpZiAoY2hhaW4uZ2V0KCJmYW1pbHkiKSBub3QgaW4gKCJpcCIsICJpcDYiKSBvciBwcmlvcml0eSBpcyBOb25lCiAgICAgICAgICAgIG9yIGNoYWluLmdldCgibmFtZSIpICE9IGhvb2sudXBwZXIoKSBvciBjaGFpbi5nZXQoInR5cGUiKSAhPSBraW5kCiAgICAgICAgICAgIG9yIGNoYWluLmdldCgicHJpbyIpICE9IHByaW9yaXR5KToKICAgICAgICBzeXMuZXhpdCgiVUZXIGFwcGVuZCB1bmF2YWlsYWJsZTogbm9uc3RhbmRhcmQgbmZ0YWJsZXMgYmFzZSBjaGFpbiAiICsgc3RyKGNoYWluKSkKJwpmaQo=').decode()
TRANSPORT_OWNER_FILE = __import__('base64').b64decode('L2V0Yy9sYXpnYXRlLWNhc2NhZGUvLnRyYW5zcG9ydC1ydWxlcw==').decode()
MASQUE_RELEASE = __import__('base64').b64decode('djAuMS4xK21hc3F1ZS4wLjE1LjA=').decode()
MASQUE_RELEASE_DOWNLOAD = __import__('base64').b64decode('IyBUaGUgY2FsbGVyIHN1cHBsaWVzIGEgcHJpdmF0ZSBzdGFnaW5nIGRpcmVjdG9yeSBhbmQgdGhlIGltbXV0YWJsZSByZWxlYXNlIHRhZy4KY2FzZSAiJCh1bmFtZSAtbSkiIGluIHg4Nl82NCkgYXJjaD14ODZfNjQ7OyBhYXJjaDY0fGFybTY0KSBhcmNoPWFhcmNoNjQ7OyAqKSBleGl0IDIzOzsgZXNhYwpjZCAiJHRtcCIKbmFtZT1sYXotbWFzcXVlLXNlcnZlci0kbWFzcXVlX3JlbGVhc2UtbGludXgtJGFyY2gKYmFzZT1odHRwczovL2dpdGh1Yi5jb20vcm8tZ3JpL2xhei1tYXNxdWUtc2VydmVyL3JlbGVhc2VzL2Rvd25sb2FkLyRtYXNxdWVfcmVsZWFzZQpjdXJsIC0tcHJvdG8gJz1odHRwcycgLS1wcm90by1yZWRpciAnPWh0dHBzJyAtZnNTTCAtLXJldHJ5IDMgLS1jb25uZWN0LXRpbWVvdXQgMTUgLS1tYXgtdGltZSAzMDAgIiRiYXNlLyRuYW1lLnRhci5neiIgLW8gIiRuYW1lLnRhci5neiIKY3VybCAtLXByb3RvICc9aHR0cHMnIC0tcHJvdG8tcmVkaXIgJz1odHRwcycgLWZzU0wgLS1yZXRyeSAzIC0tY29ubmVjdC10aW1lb3V0IDE1IC0tbWF4LXRpbWUgNjAgIiRiYXNlLyRuYW1lLnRhci5nei5zaGEyNTYiIC1vIGNoZWNrc3VtCmV4cGVjdGVkPSQoYXdrICdOUj09MSB7cHJpbnQgJDF9JyBjaGVja3N1bSkKcHJpbnRmICclcycgIiRleHBlY3RlZCIgfCBncmVwIC1FcSAnXlthLWZBLUYwLTldezY0fSQnCnByaW50ZiAnJXMgICVzXG4nICIkZXhwZWN0ZWQiICIkbmFtZS50YXIuZ3oiIHwgc2hhMjU2c3VtIC1jIC0KdGFyIC14emYgIiRuYW1lLnRhci5neiIgIiRuYW1lL2Jpbi9sYXotbWFzcXVlLXNlcnZlciIgIiRuYW1lL2Jpbi9sYXotbWFzcXVlLXByb2JlIgpmb3IgYmluYXJ5IGluIGxhei1tYXNxdWUtc2VydmVyIGxhei1tYXNxdWUtcHJvYmU7IGRvCiB0ZXN0IC1mICIkbmFtZS9iaW4vJGJpbmFyeSIgJiYgdGVzdCAhIC1MICIkbmFtZS9iaW4vJGJpbmFyeSIgJiYgdGVzdCAteCAiJG5hbWUvYmluLyRiaW5hcnkiCiB0ZXN0ICIkKCIkbmFtZS9iaW4vJGJpbmFyeSIgLS12ZXJzaW9uKSIgPSAiJGJpbmFyeSAke21hc3F1ZV9yZWxlYXNlI3Z9Igpkb25lCnByaW50ZiAnJXNcbicgIiRuYW1lIiA+IGFyY2hpdmUtbmFtZQo=').decode()
CASCADE_SOURCE_DEPENDENCY = __import__('base64').b64decode('W1VuaXRdClJlcXVpcmVzPWxhemdhdGUtY2FzY2FkZS1yb3V0aW5nLnNlcnZpY2UKQWZ0ZXI9bGF6Z2F0ZS1jYXNjYWRlLXJvdXRpbmcuc2VydmljZQo=').decode()
CASCADE_RESTART_DROPIN_NAME = __import__('base64').b64decode('NjUtbGF6Z2F0ZS1jYXNjYWRlLXJlc3RhcnQuY29uZg==').decode()
CASCADE_ROUTING_RESTART = __import__('base64').b64decode('W1VuaXRdClBhcnRPZj1hd2ctcXVpY2tAbHotYXdnLW91dC5zZXJ2aWNlCg==').decode()
CASCADE_SOURCE_RESTART = __import__('base64').b64decode('W1VuaXRdClBhcnRPZj1sYXpnYXRlLWNhc2NhZGUtcm91dGluZy5zZXJ2aWNlCg==').decode()
MASQUE_CASCADE_DROPIN = __import__('base64').b64decode('L2V0Yy9zeXN0ZW1kL3N5c3RlbS9sYXotbWFzcXVlLnNlcnZpY2UuZC82MC1sYXpnYXRlLWNhc2NhZGUuY29uZg==').decode()
MASQUE_TRANSPORT_UNIT = __import__('base64').b64decode('W1VuaXRdClJlcXVpcmVzPWxhemdhdGUtY2FzY2FkZS1yb3V0aW5nLnNlcnZpY2UKQWZ0ZXI9bGF6Z2F0ZS1jYXNjYWRlLXJvdXRpbmcuc2VydmljZQpbU2VydmljZV0KRXhlY1N0YXJ0UHJlPSsvdXNyL2xvY2FsL2Jpbi9sYXpnYXRlLWNhc2NhZGUtdXRpbHMgdmVyaWZ5LXRyYW5zcG9ydApFeGVjU3RhcnQ9CkV4ZWNTdGFydD0vdXNyL2xvY2FsL2Jpbi9sYXotbWFzcXVlLXNlcnZlciAtLWNvbmZpZyAvZXRjL21hc3F1ZS9tYXNxdWUudG9tbCAtLXRyYW5zcG9ydC1zb2NrZXQtbWFyayAxMDczNzQxODI0Cg==').decode()
"""Host update steps for the jointly managed cascade and MASQUE transport."""
import contextlib
CASCADE_UTILS = '/usr/local/bin/lazgate-cascade-utils'
CASCADE_SNAPSHOT = '/etc/lazgate-cascade/conf.json'
MASQUE_BINARIES = ('/usr/local/bin/laz-masque-server', '/usr/local/bin/laz-masque-probe')
MASQUE_CONF = '/etc/masque/masque.toml'
MASQUE_UNIT = 'laz-masque.service'
ROUTING_UNIT = 'lazgate-cascade-routing.service'
MASQUE_LINK = '/etc/lazgate-cascade/masque0.conf'
MASQUE_TARGET = '/etc/lazgate-masque-agent/cascade-routing.json'


def transport_atomic(path, data, mode):
    safe(path)
    fd, pending = tempfile.mkstemp(prefix='.transport-', dir=os.path.dirname(path))
    try:
        os.fchmod(fd, mode)
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(pending, path)
        fd = os.open(os.path.dirname(path), os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if os.path.exists(pending):
            os.unlink(pending)


def transport_file(path):
    safe(path, False)
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('untrusted transport configuration or executable: ' + path)
    return pathlib.Path(path).read_bytes()


def transport_service_active(unit):
    _, code = run('systemctl', 'is-active', '--quiet', unit, allowed=(0, 3, 4), result=True, purpose=f'Check the service state - {unit}')
    return code == 0


@contextlib.contextmanager
def transport_release_host_lock():
    # The routing unit acquires the same lock when systemd starts it.
    fcntl.flock(7, fcntl.LOCK_UN)
    try:
        yield
    finally:
        fcntl.flock(7, fcntl.LOCK_EX)


def transport_masque_ready():
    run('systemctl', 'is-active', '--quiet', MASQUE_UNIT, purpose='Verify MASQUE startup')
    run('curl', '-fsS', '--max-time', '2', '--retry', '15', '--retry-delay', '1',
        '--retry-connrefused', '--retry-max-time', '25', '--output', '/dev/null',
        'http://127.0.0.1:9090/readyz', purpose='Check MASQUE readiness after update')


def transport_start_services(services):
    with transport_release_host_lock():
        for unit in services:
            run('systemctl', 'start', unit, purpose=f'Start the service - {unit}')
        if MASQUE_UNIT in services:
            transport_masque_ready()


def transport_stage_masque(directory):
    server = MASQUE_BINARIES[0]
    for binary in MASQUE_BINARIES:
        transport_file(binary)
    version = run(server, '--version', purpose='Read the MASQUE server version').strip()
    release = MASQUE_RELEASE.removeprefix('v')
    probe = run(MASQUE_BINARIES[1], '--version', purpose='Read the MASQUE probe version').strip()
    if version == 'laz-masque-server ' + release and probe == 'laz-masque-probe ' + release:
        path = server
        binaries = ()
    elif version in ('laz-masque-server 0.1.0+masque.0.15.0', 'laz-masque-server ' + release):
        staged = directory + '/download'
        private_directory(staged)
        run_script('download-masque.sh', 'set -eu\ntmp=$1\nmasque_release=$2\n' + MASQUE_RELEASE_DOWNLOAD,
                   '/bin/sh', staged, MASQUE_RELEASE, purpose='Download MASQUE server files')
        name = pathlib.Path(staged + '/archive-name').read_text().strip()
        if not re.fullmatch(r'laz-masque-server-v[0-9.+a-z-]+-linux-(x86_64|aarch64)', name):
            raise RuntimeError('invalid MASQUE archive directory')
        binaries = tuple(staged + '/' + name + '/bin/' + os.path.basename(binary) for binary in MASQUE_BINARIES)
        path = binaries[0]
    else:
        raise RuntimeError('installed MASQUE server is outside the managed upgrade contract')
    run(path, '--config', MASQUE_CONF, 'check-config', purpose='Validate the MASQUE configuration')
    return binaries



def cascade_restart_dropin(unit, install):
    directory = '/etc/systemd/system/' + unit + '.d'
    path = directory + '/' + CASCADE_RESTART_DROPIN_NAME
    expected = (CASCADE_ROUTING_RESTART if unit == ROUTING_UNIT else CASCADE_SOURCE_RESTART).encode()
    if present(path):
        if transport_file(path) != expected:
            raise RuntimeError('unrecognized cascade restart dependency: ' + path)
        if install:
            return False
        remove(path)
        if not os.listdir(directory):
            os.rmdir(directory)
        return True
    if not install:
        return False
    safe(directory)
    os.makedirs(directory, mode=0o755, exist_ok=True)
    transport_atomic(path, expected, 0o600)
    return True


def install_cascade_restart_dependencies(sources, units):
    changed = False
    for unit in (ROUTING_UNIT, *(units[src['name']] for src in sources)):
        changed = cascade_restart_dropin(unit, True) or changed
    if changed:
        run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')


def cascade_transport_migrate(component, verify_first=False):
    assets = os.environ.get('LAZGATE_UPDATE_ASSETS', '')
    if not assets.startswith(ROOT + '/updates/') or not assets.endswith('/assets'):
        raise RuntimeError('transport migration requires the host update executor')
    safe(assets, False)
    state = json.loads(transport_file(os.path.dirname(assets) + '/state.json'))
    if component == 'cascade':
        if not present(CASCADE_SNAPSHOT):
            return
        snapshot = json.loads(transport_file(CASCADE_SNAPSHOT))
        sources = snapshot.get('sources')
        if not sources:
            return
        units = {'amnezia': 'awg-quick@awg0.service', 'masque': MASQUE_UNIT}
        previous = state.get('services_before', {})
        services = [unit for unit in (ROUTING_UNIT, *(units.get(src['name']) for src in sources))
                    if previous.get(unit) == 'active']
        if verify_first:
            install_cascade_restart_dependencies(sources, units)
            try:
                run(CASCADE_UTILS, 'verify-transport', purpose='Verify the cascade transport')
                return
            except RuntimeError as error:
                print('Reconciling cascade MTU and MSS: ' + str(error), flush=True)
        try:
            run(CASCADE_UTILS, 'apply', CASCADE_SNAPSHOT, purpose='Apply the saved cascade configuration')
            run(CASCADE_UTILS, 'verify-transport', purpose='Verify transport after applying the configuration')
        except Exception as error:
            try:
                transport_start_services(services)
            except Exception as restore:
                raise RuntimeError('cascade transport migration failed and service restoration failed: ' + str(restore)) from error
            raise
        # The release executor restarts the previous dependents.
        return

    if present(MASQUE_LINK) or present(MASQUE_TARGET) or not present(MASQUE_CONF):
        return
    upgrade_standalone_masque(assets, state.get('services_before', {}))


def upgrade_standalone_masque(assets, previous_services):
    directory = assets + '/transport-masque'
    private_directory(directory)
    backup_path = directory + '/before.json'
    old = None
    if present(backup_path):
        old = json.loads(transport_file(backup_path))
        if tuple(row['path'] for row in old['files']) != MASQUE_BINARIES:
            raise RuntimeError('MASQUE migration resources changed between attempts')
        services = old['services']
    else:
        previous = previous_services.get(MASQUE_UNIT)
        services = [MASQUE_UNIT] if previous == 'active' or (
            previous is None and transport_service_active(MASQUE_UNIT)) else []

    try:
        owner = registry()['components'].get('masque', {})
        if owner.get('origin') != 'lazgate' or owner.get('phase') != 'installed':
            raise RuntimeError('cannot confirm ownership of the installed MASQUE server')
        stage = transport_stage_masque(directory)
        if not stage:
            transport_start_services(services)
            return
        if old is None:
            backup = {'services': services, 'files': []}
            for index, path in enumerate(MASQUE_BINARIES):
                atomic(directory + '/previous-' + str(index), transport_file(path))
                backup['files'].append(dict(path=path, mode=stat.S_IMODE(os.stat(path).st_mode)))
            atomic(backup_path, json.dumps(backup).encode())
            old = backup
        if transport_service_active(MASQUE_UNIT):
            run('systemctl', 'stop', MASQUE_UNIT, purpose='Stop MASQUE before migration')
        for source, destination in zip(stage, MASQUE_BINARIES):
            transport_atomic(destination, transport_file(source), 0o755)
        transport_start_services(services)
    except Exception as error:
        print('MASQUE migration failed; restoring previous configuration', flush=True)
        try:
            if old is not None:
                if transport_service_active(MASQUE_UNIT):
                    run('systemctl', 'stop', MASQUE_UNIT, purpose='Stop MASQUE before recovery')
                for index, row in enumerate(old['files']):
                    transport_atomic(row['path'], transport_file(directory + '/previous-' + str(index)), row['mode'])
            transport_start_services(services)
        except Exception as restore:
            raise RuntimeError('MASQUE migration failed and restoration failed: ' + str(restore)) from error
        print('Previous MASQUE configuration restored', flush=True)
        raise

"""Versioned LazGate host lifecycle procedure; no control-plane credentials."""
import contextlib
import base64
import fcntl
import glob
import hashlib
import ipaddress
import json
import os
import pathlib
import pwd
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import uuid
from datetime import datetime, timedelta, timezone

ROOT = '/var/lib/lazgate'
LOCK = '/run/lazgate-host.lock'
VERSION = '1.3.33'
CADDY_SITES = '/opt/lazgate/caddy-sites'
CLEANUP_ROOT = '/var/lib/lazgate-cleanup'
PROVISIONING_ROOT = '/var/lib/lazgate-provisioning'
OWNERS = PROVISIONING_ROOT + '/owners'
SYSTEMD_DIRS = ('/etc/systemd/system', '/run/systemd/system', '/usr/lib/systemd/system', '/lib/systemd/system')
NETWORK_INTEGRATION_DIRS = ('/etc/network/interfaces.d', '/etc/NetworkManager/system-connections', '/etc/modules-load.d')
PROFILES = {
    # Never remove the ACME account, orders, keys, or the identity owning them.
    'shoes': ('shoes', 'lazgate-shoes-agent', '/etc/shoes',
              ['/usr/local/bin/shoes'], [], None),
    'hysteria': ('hysteria-server', 'lazgate-hysteria-agent', '/etc/hysteria',
                 ['/usr/local/bin/hysteria'], ['/var/lib/hysteria', '/var/lib/lazgate-hysteria-files'], 'hysteria'),
    'amnezia': ('awg-quick@awg0', 'lazgate-amnezia-agent', '/etc/amnezia/amneziawg/awg0.conf',
                [], [], None),
    'masque': ('laz-masque', 'lazgate-masque-agent', '/etc/masque',
               ['/usr/local/bin/laz-masque-server', '/usr/local/bin/laz-masque-probe'],
               ['/var/lib/masque', '/usr/local/libexec/lazgate-masque-network'], 'masque'),
}
COMPONENTS = set(PROFILES) | {'cascade', 'caddy', 'amnezia-module', 'amnezia-tools'}


def safe(path, absent=True):
    """Reject symlinks in every ancestor, including dangling links."""
    for p in reversed(pathlib.Path(path).parents):
        if p.is_symlink():
            raise RuntimeError('symlink ancestor: ' + str(p))
    if os.path.islink(path):
        raise RuntimeError('symlink at managed path: ' + path)
    if not os.path.exists(path):
        if absent:
            return
        raise RuntimeError('missing managed path: ' + path)


def private_directory(path):
    safe(path)
    os.makedirs(path, mode=0o700, exist_ok=True)
    s = os.stat(path)
    if s.st_uid != 0 or not stat.S_ISDIR(s.st_mode) or s.st_mode & 0o077:
        raise RuntimeError('unsafe private directory: ' + path)


def atomic(path, content, mode=0o600):
    safe(path)
    parent = os.path.dirname(path)
    private_directory(parent)
    fd, pending = tempfile.mkstemp(prefix='.pending-', dir=parent)
    try:
        os.fchmod(fd, mode)
        with os.fdopen(fd, 'wb') as out:
            out.write(content)
            out.flush()
            os.fsync(out.fileno())
        os.replace(pending, path)
        d = os.open(parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(d)
        finally:
            os.close(d)
    finally:
        if os.path.exists(pending):
            os.unlink(pending)


def version_key(value):
    if not re.fullmatch(r'(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)', value):
        raise RuntimeError('invalid procedure version')
    return tuple(int(part) for part in value.split('.'))


def registry():
    path = ROOT + '/components.json'
    safe(path)
    if not os.path.exists(path):
        return {'schema': 1, 'components': {}}
    s = os.stat(path)
    if s.st_uid != 0 or stat.S_IMODE(s.st_mode) != 0o600:
        raise RuntimeError('unsafe component registry')
    with open(path) as src:
        r = json.load(src)
    if set(r) != {'schema', 'components'} or r['schema'] != 1 or not isinstance(r['components'], dict):
        raise RuntimeError('invalid registry schema')
    for component, item in r['components'].items():
        if component not in COMPONENTS or set(item) - {'origin', 'phase', 'versions', 'accounts', 'installation_id'} or not {'origin', 'phase', 'versions'}.issubset(item):
            raise RuntimeError('invalid component record')
        if item['origin'] not in ('lazgate', 'external', 'unknown') or item['phase'] not in ('installing', 'installed', 'cleaning'):
            raise RuntimeError('invalid component state')
        if 'installation_id' in item:
            if component not in PROFILES or str(uuid.UUID(item['installation_id'])) != item['installation_id']:
                raise RuntimeError('invalid installation provenance')
        for version, digest in item['versions'].items():
            version_key(version)
            if not re.fullmatch('[a-f0-9]{64}', digest):
                raise RuntimeError('invalid procedure checksum')
    return r


def save(r):
    atomic(ROOT + '/components.json', (json.dumps(r, sort_keys=True) + '\n').encode())


@contextlib.contextmanager
def locked(blocking=True):
    safe(LOCK)
    # /run/lock is system infrastructure; do not remove or chmod it.
    inherited = False
    try:
        inherited = os.path.samestat(os.fstat(7), os.stat(LOCK))
    except (OSError, ValueError):
        pass
    if inherited:
        fd = 7
    else:
        opened = os.open(LOCK, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
        # Observers never pass the lock to a child. FD 7 can already be
        # a pipe or another unrelated descriptor in the observing process.
        fd = opened
        if blocking and opened != 7:
            try:
                os.dup2(opened, 7)
            finally:
                os.close(opened)
            fd = 7
    try:
        s = os.fstat(fd)
        if s.st_uid != 0 or not stat.S_ISREG(s.st_mode) or s.st_mode & 0o077:
            raise RuntimeError('unsafe host lock')
        fcntl.flock(fd, fcntl.LOCK_EX | (0 if blocking else fcntl.LOCK_NB))
        yield
    finally:
        if not inherited:
            os.close(fd)



def run(*args, allowed=(0,), result=False, purpose=None, script=None):
    import shlex
    if purpose:
        print('LAZGATE_ACTION_NAME ' + purpose, flush=True)
    if script is not None:
        print('LAZGATE_ACTION_SCRIPT ' + json.dumps(script), flush=True)
    print('LAZGATE_ACTION_BEGIN ' + shlex.join(args), flush=True)
    try:
        process = subprocess.Popen(args, text=True, stdout=subprocess.PIPE,
                                   stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, pass_fds=(7,))
    except OSError as error:
        print('LAZGATE_ACTION_START_ERROR ' + json.dumps(str(error)), flush=True)
        raise
    chunks = []
    size = 0
    for line in process.stdout:
        size += len(line)
        if size > 4 * 1024 * 1024:
            process.terminate()
            process.wait()
            raise RuntimeError('command output exceeded capture limit')
        chunks.append(line)
        print(line, end='', flush=True)
    code = process.wait()
    if chunks and not chunks[-1].endswith('\n'):
        print(flush=True)
    print('LAZGATE_ACTION_EXIT %d %d' % (code, code in allowed), flush=True)
    if code not in allowed:
        raise RuntimeError('command failed (%d): %s' % (code, args[0]))
    text = ''.join(chunks)
    return (text, code) if result else text


def run_script(name, source, interpreter, *arguments, purpose, env=()):
    # Callers pass static program source. Secrets are never interpolated here.
    import shlex
    parent = os.environ.get('RUNTIME_DIRECTORY', '/run')
    with tempfile.TemporaryDirectory(prefix='lazgate-action-', dir=parent) as directory:
        path = pathlib.Path(directory, name)
        try:
            path.write_text(source)
        except OSError as error:
            raise RuntimeError('cannot write script %s: %s' % (path, error)) from error
        argv = [*env, interpreter, str(path), *arguments]
        display = '# ' + str(path) + '\n' + source + '\n# Exec\n' + shlex.join(argv)
        return run(*argv, purpose=purpose, script=display)


def present(path):
    return os.path.lexists(path)


def remove(path, links=False):
    print('root - filesystem: remove ' + path, flush=True)
    if not present(path):
        print('Already absent: ' + path, flush=True)
        return
    if links and os.path.islink(path):
        safe(os.path.dirname(path), False)
        os.unlink(path)
        return
    safe(path, False)
    if os.path.isdir(path):
        # shutil.rmtree uses fd-relative operations and does not follow links.
        if not shutil.rmtree.avoids_symlink_attacks:
            raise RuntimeError('safe recursive removal is unavailable')
        shutil.rmtree(path)
    else:
        os.unlink(path)
    if present(path):
        raise RuntimeError('resource remains: ' + path)
    print('Removed: ' + path, flush=True)


def stop(unit):
    state = run('systemctl', 'show', '-p', 'LoadState', '--value', unit, purpose=f'Check whether the service is installed - {unit}').strip()
    if state == 'not-found':
        print('Already absent: ' + unit, flush=True)
        return
    if state not in ('loaded', 'masked', 'error', 'bad-setting'):
        raise RuntimeError('unknown unit state: ' + unit)
    run('systemctl', 'stop', unit, purpose=f'Stop the service before removal - {unit}')
    active = run('systemctl', 'show', '-p', 'ActiveState', '--value', unit, purpose=f'Verify that the service stopped - {unit}').strip()
    if active not in ('inactive', 'failed'):
        raise RuntimeError('service still active: ' + unit)
    run('systemctl', 'disable', unit, purpose=f'Disable automatic service startup - {unit}')


def package_present(name):
    output, code = run('dpkg-query', '-W', '-f=${db:Status-Status}', name, allowed=(0, 1), result=True, purpose=f'Check whether the package is installed - {name}')
    if code == 1:
        return False
    return output not in ('not-installed', 'config-files', '')


def exists_before(component):
    if component in PROFILES:
        service, agent, config, binaries, data, user = PROFILES[component]
        return any(present(p) for p in [config, '/etc/' + agent, '/var/lib/' + agent,
            '/etc/systemd/system/' + service + '.service', '/usr/local/bin/' + agent] + binaries)
    if component == 'amnezia-module':
        if package_present('amneziawg-dkms') or present('/sys/module/amneziawg'):
            return True
        return bool(glob.glob('/usr/src/amneziawg-*') or glob.glob('/var/lib/dkms/amneziawg/*'))
    if component == 'amnezia-tools':
        return package_present('amneziawg-tools') or shutil.which('awg') is not None or shutil.which('awg-quick') is not None
    if component == 'cascade':
        return present('/usr/local/bin/lazgate-cascade-utils') or present('/etc/lazgate-cascade')
    return any(present(p) for p in ('/opt/lazgate/bin/caddy', '/opt/lazgate/Caddyfile', '/etc/caddy', '/usr/bin/caddy', '/usr/local/bin/caddy'))


def procedure_path(component, version):
    if component not in COMPONENTS:
        raise RuntimeError('unknown component')
    version_key(version)
    return ROOT + '/uninstallers/' + component + '/' + version + '.sh'


def prepare(component, script, installation=None):
    """Called under the host lock, before any installation resource changes."""
    r = registry()
    item = r['components'].get(component)
    if item is None:
        item = {'origin': 'external' if exists_before(component) else 'lazgate',
                'phase': 'installing', 'versions': {}}
    if installation:
        if component not in PROFILES or str(uuid.UUID(installation)) != installation:
            raise RuntimeError('invalid bootstrap installation identity')
        previous = item.get('installation_id')
        if previous is not None and previous != installation:
            raise RuntimeError('component belongs to another installation')
        if previous is None and component in r['components']:
            # Never backfill an unproven owner from a request. Legacy intent
            # requires the existing marker; only new intent can precede it.
            ownership(component, installation)
        item['installation_id'] = installation
    if item['phase'] == 'cleaning':
        raise RuntimeError('component cleanup is incomplete; finish it before installing')
    if 'accounts' not in item:
        import pwd
        names = []
        if component in PROFILES:
            names = [name for name in (PROFILES[component][1], PROFILES[component][5]) if name]
        if component == 'caddy':
            names = ['lazgate-caddy']
        item['accounts'] = {}
        for name in names:
            try:
                pwd.getpwnam(name)
                item['accounts'][name] = 'external'
            except KeyError:
                item['accounts'][name] = 'lazgate'
    digest = hashlib.sha256(script).hexdigest()
    if VERSION in item['versions'] and item['versions'][VERSION] != digest:
        raise RuntimeError('procedure changed without a version bump')
    private_directory(ROOT)
    private_directory(ROOT + '/uninstallers')
    private_directory(ROOT + '/uninstallers/' + component)
    path = procedure_path(component, VERSION)
    atomic(path, script, 0o700)
    item['versions'][VERSION] = digest
    r['components'][component] = item
    save(r)
    if installation:
        bootstrap_owner(component, item, installation)


def inventory_files(patterns):
    """Read-only inventory follows system aliases (e.g. /lib -> /usr/lib).

    Mutation paths still pass safe(); inspecting an alias grants no ownership.
    """
    found = []
    for pattern in patterns:
        # scandir failures must not be interpreted as an empty inventory.
        root = pattern.split('*')[0].rstrip('/')
        if not os.path.isdir(root):
            root = os.path.dirname(root)
        if present(root):
            with os.scandir(root) as entries:
                list(entries)
        found.extend(glob.glob(pattern))
    return found


def systemd_definitions(exclude=()):
    """Read unit/drop-in targets, including externally linked definitions.

    This is inspection only: following a link never grants removal ownership.
    Directory aliases are visited once, and any inspection error is propagated.
    """
    visited = set()

    def inspect(directory):
        try:
            info = os.stat(directory)
            if not stat.S_ISDIR(info.st_mode):
                raise RuntimeError('not a directory')
            identity = (info.st_dev, info.st_ino)
            if identity in visited:
                return
            visited.add(identity)
            with os.scandir(directory) as entries:
                items = sorted(entries, key=lambda entry: entry.name)
        except (OSError, RuntimeError) as error:
            raise RuntimeError('cannot inspect systemd directory: ' + directory + ': ' + str(error)) from error
        for entry in items:
            path = entry.path
            try:
                info = entry.stat(follow_symlinks=True)
                if stat.S_ISDIR(info.st_mode):
                    yield from inspect(path)
                elif entry.name.endswith(('.service', '.conf')) and entry.name not in exclude:
                    # A systemd mask is intentionally empty, not an unreadable definition.
                    if os.path.islink(path) and os.path.realpath(path) == '/dev/null':
                        continue
                    # O_NONBLOCK prevents a malformed FIFO/device from hanging the probe.
                    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK)
                    try:
                        if not stat.S_ISREG(os.fstat(fd).st_mode):
                            raise RuntimeError('definition is not a regular file')
                        with os.fdopen(fd, 'r', errors='strict') as source:
                            fd = None
                            text = source.read()
                    finally:
                        if fd is not None:
                            os.close(fd)
                    yield path, text
            except (OSError, UnicodeError, RuntimeError) as error:
                raise RuntimeError('cannot read systemd definition: ' + path + ': ' + str(error)) from error

    for base in SYSTEMD_DIRS:
        try:
            os.lstat(base)
        except FileNotFoundError:
            continue
        except OSError as error:
            raise RuntimeError('cannot inspect systemd directory: ' + base + ': ' + str(error)) from error
        yield from inspect(base)


def module_list_path(path):
    if path == '/etc/modules-load.d/modules.conf' and os.path.islink(path):
        safe('/etc/modules-load.d', False)
        if os.readlink(path) in ('../modules', '/etc/modules') and os.lstat(path).st_uid == 0:
            safe('/etc/modules', False)
            info = os.lstat('/etc/modules')
            if stat.S_ISREG(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o022:
                return '/etc/modules'
    safe(path)
    return path


def amnezia_consumers():
    paths = inventory_files(['/etc/amnezia/amneziawg/*.conf'])
    if paths:
        return 'remaining tunnel configuration'
    links = json.loads(run('ip', '-j', '-d', 'link', 'show', purpose='Find interfaces using the AmneziaWG module'))
    if any(link.get('linkinfo', {}).get('info_kind') == 'amneziawg' for link in links):
        return 'remaining tunnel interface'
    interfaces = run('awg', 'show', 'interfaces', purpose='Check for active AmneziaWG tunnels').strip() if shutil.which('awg') else ''
    if interfaces:
        return 'remaining Amnezia interface'
    for base in SYSTEMD_DIRS:
        units = inventory_files([base + '/awg-quick@*.service', base + '/*/awg-quick@*.service'])
        # The package template implements the tools; only instances consume them.
        if any(os.path.basename(unit) != 'awg-quick@.service' for unit in units):
            return 'remaining enabled or disabled tunnel unit'
    for agent in ('amnezia', 'masque'):
        if present('/etc/lazgate-' + agent + '-agent/cascade-routing.json'):
            return 'remaining cascade participant'
    if present('/etc/lazgate-cascade/conf.json'):
        return 'remaining cascade routing configuration'
    for path, text in systemd_definitions(exclude=('awg-quick@.service',)):
        if re.search(r'\b(awg|awg-quick|amneziawg)\b', text):
            return 'remaining service or drop-in references Amnezia'
    for base in NETWORK_INTEGRATION_DIRS:
        if not os.path.isdir(base):
            continue
        for filename in os.listdir(base):
            path = module_list_path(os.path.join(base, filename))
            if os.path.isfile(path) and re.search(r'\b(awg|awg-quick|amneziawg)\b', pathlib.Path(path).read_text()):
                return 'remaining network or module integration'
    return ''


def consumers(component):
    if component in ('amnezia-module', 'amnezia-tools'):
        return amnezia_consumers()
    if component == 'cascade':
        if any(present(p) for p in ('/etc/lazgate-cascade/awg0.conf', '/etc/lazgate-cascade/masque0.conf',
                '/etc/lazgate-amnezia-agent/cascade-routing.json', '/etc/lazgate-masque-agent/cascade-routing.json',
                '/etc/amnezia/amneziawg/lz-awg-out.conf')):
            return 'remaining cascade participant or tunnel'
        for dropin in ('/etc/systemd/system/awg-quick@awg0.service.d/60-lazgate-cascade.conf', MASQUE_CASCADE_DROPIN):
            if present(dropin):
                return 'remaining cascade service dependency'
        config = '/etc/lazgate-cascade/conf.json'
        if present(config):
            safe(config)
            if json.loads(pathlib.Path(config).read_text()).get('sources'):
                return 'remaining cascade routing sources'
        return ''
    if component == 'caddy':
        if inventory_files(['/opt/lazgate/caddy-sites/*.caddy']):
            return 'remaining Caddy site'
        expected = '{\n  servers {\n    protocols h1 h2\n  }\n}\nimport /opt/lazgate/caddy-sites/*.caddy\n'
        path = '/opt/lazgate/Caddyfile'
        if present(path):
            safe(path)
            if pathlib.Path(path).read_text() != expected:
                return 'unknown or nonempty Caddy root configuration'
        if present('/etc/systemd/system/lazgate-caddy.service.d'):
            return 'Caddy service overrides require review'
        sites = '/opt/lazgate/caddy-sites'
        if present(sites):
            safe(sites)
            if set(os.listdir(sites)) - {'.web-lock'}:
                return 'remaining or unrecognized Caddy integration'
        if present('/opt/lazgate/bin/laz'):
            return 'LazGate panel remains installed'
        return ''
    raise RuntimeError('no consumer probe for component')


def purge_package(name):
    if package_present(name):
        # No autoremove and no removal of framework/compiler/header packages.
        run('dpkg', '--purge', name, purpose=f'Purge the package and its configuration - {name}')
        if package_present(name):
            raise RuntimeError('package remains installed: ' + name)


def clean_cascade_network():
    import shlex
    commands = []
    def change(purpose, *args):
        commands.append((purpose, args))
    tables = {
        'mangle': ('LZC_IN', 'LZC_OUT', 'LZC_TUNNEL', 'LZC_S0', 'LZC_S1',
                   'LZC_MSS_OUT', 'LZC_MSS_FWD', 'LZC_MSS_IN'),
        'filter': ('LZC_GUARD_IN', 'LZC_GUARD_OUT'),
    }
    hooks = {'mangle': ('-A PREROUTING -j LZC_IN', '-A OUTPUT -j LZC_OUT',
                        '-A POSTROUTING -o lz-awg-out -j LZC_MSS_OUT',
                        '-A FORWARD -i lz-awg-out -j LZC_MSS_FWD',
                        '-A INPUT -i lz-awg-out -j LZC_MSS_IN'),
             'filter': ('-A FORWARD -j LZC_GUARD_IN', '-A OUTPUT -j LZC_GUARD_OUT')}
    routing = present(CASCADE_SNAPSHOT) or present(TRANSPORT_OWNER_FILE)
    for tool in ('iptables', 'ip6tables'):
        if not shutil.which(tool):
            if routing:
                raise RuntimeError('cannot inspect cascade firewall: ' + tool)
            continue
        for table, managed in tables.items():
            rules = run(tool, '-w', '10', '-t', table, '-S', purpose=f'Check references to cascade chains - {table}').splitlines()
            existing = [chain for chain in managed if '-N ' + chain in rules]
            routing = routing or (table == 'mangle' and bool(existing))
            for rule in rules:
                fields = shlex.split(rule)
                if '-j' not in fields:
                    continue
                target = fields[fields.index('-j') + 1]
                if target in managed and fields[1] not in managed and rule not in hooks[table]:
                    raise RuntimeError('foreign reference to cascade chain: ' + target)
            for hook in hooks[table]:
                for _ in range(rules.count(hook)):
                    change('Remove the cascade firewall hook', tool, '-w', '10', '-t', table, '-D', *shlex.split(hook)[1:])
            for chain in existing:
                change('Flush the managed cascade chain', tool, '-w', '10', '-t', table, '-F', chain)
            for chain in existing:
                change('Delete the empty cascade chain', tool, '-w', '10', '-t', table, '-X', chain)
        nat = run(tool, '-w', '10', '-t', 'nat', '-S', purpose='Find the cascade outbound NAT rule').splitlines()
        rule = '-A POSTROUTING -o lz-awg-out -m mark --mark 0x20000000/0x20000000 -j MASQUERADE'
        for _ in range(nat.count(rule)):
            change('Remove the cascade outbound NAT rule', tool, '-w', '10', '-t', 'nat', '-D', *shlex.split(rule)[1:])
    # The temporary filter guards can predate routing ownership. Remove those
    # independently and leave unclaimed policy rules and sets alone.
    if not routing:
        for purpose, args in commands:
            run(*args, purpose=purpose)
        return
    if shutil.which('ipset'):
        for name in run('ipset', 'list', '-name', purpose='Find cascade address sets').splitlines():
            if re.fullmatch(r'lzc_[46]_[01]_[0-9]+(?:_new)?', name):
                change('Destroy the cascade address set', 'ipset', 'destroy', name)
    if not shutil.which('ip'):
        if present('/etc/lazgate-cascade/conf.json') or present(TRANSPORT_OWNER_FILE):
            raise RuntimeError('cannot inspect cascade routes')
        for purpose, args in commands:
            run(*args, purpose=purpose)
        return
    for family in ('-4', '-6'):
        rules = json.loads(run('ip', family, '-j', 'rule', 'show', purpose='Verify cascade policy routing ownership'))
        for rule in rules:
            if str(rule.get('table')) != '51823':
                continue
            mark = rule.get('fwmark')
            mask = rule.get('fwmask')
            if rule.get('priority') != 10123 or str(mark) not in ('0x20000000', '536870912') or str(mask) not in ('0x20000000', '536870912'):
                raise RuntimeError('foreign policy rule references cascade table')
            change('Remove the cascade policy routing rule', 'ip', family, 'rule', 'del', 'priority', '10123', 'fwmark', '0x20000000/0x20000000', 'lookup', '51823')
        # Query all tables: this succeeds even when the managed table is absent.
        routes = json.loads(run('ip', family, '-j', 'route', 'show', 'table', 'all', purpose='Inspect routes in the cascade routing table'))
        for route in routes:
            if str(route.get('table')) != '51823':
                continue
            if route.get('dst') == 'default' and route.get('type') == 'unreachable' and route.get('metric') == 32760:
                change('Remove the cascade unreachable route', 'ip', family, 'route', 'del', 'unreachable', 'default', 'metric', '32760', 'table', '51823')
            elif route.get('dst') == 'default' and route.get('dev') == 'lz-awg-out' and route.get('metric') == 10:
                change('Remove the cascade outbound route', 'ip', family, 'route', 'del', 'default', 'dev', 'lz-awg-out', 'metric', '10', 'table', '51823')
            else:
                raise RuntimeError('foreign route in cascade table; preserved')

    if present(TRANSPORT_OWNER_FILE):
        safe(TRANSPORT_OWNER_FILE, False)
        safe(CASCADE_UTILS, False)
        run(CASCADE_UTILS, 'remove-transport', purpose='Remove the cascade transport')
    for purpose, args in commands:
        run(*args, purpose=purpose)


def cleanup_shared(component):
    if component == 'amnezia-module':
        status = run('dkms', 'status', '-m', 'amneziawg', purpose='Check for AmneziaWG DKMS modules') if shutil.which('dkms') else ''
        versions = set(re.findall(r'^amneziawg[/,]\s*([^,:\s]+)', status, re.M))
        if versions - {'1.0.0'}:
            raise RuntimeError('unknown DKMS version; module preserved')
        if present('/sys/module/amneziawg'):
            run('modprobe', '-r', 'amneziawg', purpose='Unload the AmneziaWG kernel module')
        purge_package('amneziawg-dkms')
        if shutil.which('dkms'):
            status = run('dkms', 'status', '-m', 'amneziawg', purpose='List installed AmneziaWG DKMS versions')
            for version in set(re.findall(r'^amneziawg[/,]\s*([^,:\s]+)', status, re.M)):
                if not re.fullmatch('[0-9A-Za-z.+~-]+', version):
                    raise RuntimeError('unknown DKMS version')
                run('dkms', 'remove', '-m', 'amneziawg', '-v', version, '--all', purpose=f'Remove the AmneziaWG module from DKMS - {version}')
        remove('/usr/src/amneziawg-1.0.0')
    elif component == 'amnezia-tools':
        purge_package('amneziawg-tools')
    elif component == 'caddy':
        stop('lazgate-caddy.service')
        clean_caddy_ufw()
        for p in ('/etc/systemd/system/lazgate-caddy.service', '/opt/lazgate/bin/caddy', '/opt/lazgate/Caddyfile'):
            remove(p)
        if registry()['components'][component].get('accounts', {}).get('lazgate-caddy') == 'lazgate':
            clean_account('lazgate-caddy', '/opt/lazgate/caddy')
        sites = '/opt/lazgate/caddy-sites'
        if present(sites) and not (set(os.listdir(sites)) - {'.web-lock'}):
            remove(sites)
        binaries = '/opt/lazgate/bin'
        if present(binaries) and not os.listdir(binaries):
            os.rmdir(binaries)
        root = '/opt/lazgate'
        marker = root + '/.lazgate-installation'
        if present(root) and set(os.listdir(root)) == {'.lazgate-installation'}:
            safe(marker)
            if pathlib.Path(marker).read_text().strip() == 'native-v1':
                remove(marker)
                os.rmdir(root)
    elif component == 'cascade':
        clean_cascade_network()
        for unit in ('lazgate-cascade-utils.timer', 'lazgate-cascade-utils.service', 'lazgate-cascade-routing.service'):
            stop(unit)
            remove('/etc/systemd/system/' + unit)
        for unit in (ROUTING_UNIT, 'awg-quick@awg0.service', MASQUE_UNIT):
            cascade_restart_dropin(unit, False)
        for p in ('/usr/local/bin/lazgate-cascade-utils', '/etc/lazgate-cascade', '/var/lib/lazgate-cascade'):
            remove(p)
    run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')


def clean_shared(r, errors):
    if any(c in PROFILES and v['phase'] == 'installing' for c, v in r['components'].items()):
        print('Preserved shared dependencies: an installation is unfinished', flush=True)
        return
    awg_reason = None
    awg_error = None
    for component in ('cascade', 'caddy', 'amnezia-module', 'amnezia-tools'):
        item = r['components'].get(component)
        if item is None:
            try:
                if exists_before(component):
                    # An existing AWG tunnel can use tools that LazGate never installed.
                    # Never adopt or collect them on behalf of another VPN.
                    if component in ('amnezia-module', 'amnezia-tools'):
                        reason = amnezia_consumers()
                        if reason:
                            print('Preserved unregistered %s: %s' % (component, reason), flush=True)
                            continue
                    errors.append('unknown provenance: ' + component)
                    print('Incomplete %s: provenance not recorded' % component, flush=True)
                else:
                    # Resume finalization after absence was committed. Do not
                    # discard the saved procedure if receipt cleanup fails.
                    clean_update_data(component)
                    remove(ROOT + '/uninstallers/' + component)
            except Exception as error:
                errors.append(str(error))
            continue
        try:
            if component in ('amnezia-module', 'amnezia-tools'):
                if awg_error is not None:
                    raise RuntimeError(awg_error)
                if awg_reason is None:
                    try:
                        awg_reason = consumers(component)
                    except Exception as error:
                        # Both components depend on the same inventory. Report a
                        # failed probe for each without repeating the inventory.
                        awg_error = str(error)
                        raise
                reason = awg_reason
            else:
                reason = consumers(component)
            if reason:
                print('Preserved %s: %s' % (component, reason), flush=True)
                continue
            if item['origin'] == 'external':
                print('Preserved %s: external component' % component, flush=True)
                continue
            if item['origin'] != 'lazgate':
                raise RuntimeError('unknown provenance: ' + component)
            update_cleanup_guard(component)
            item['phase'] = 'cleaning'
            save(r)
            invoke_saved(component, 'shared-resources')
            del r['components'][component]
            save(r)
            clean_update_data(component)
            remove(ROOT + '/uninstallers/' + component)
        except Exception as err:
            errors.append(str(err))
            print('Incomplete %s: %s' % (component, err), flush=True)


def detach_local(component, retire_firewall=True):
    if component == 'shoes':
        # The cascade is part of config.yaml, with no external transport.
        return
    if component == 'hysteria':
        # The source configuration is removed with the selected installation;
        # no API request is made to the exit node.
        remove('/etc/hysteria/lazgate-cascade-client.yaml')
        remove('/etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf')
        return
    interface = 'awg0' if component == 'amnezia' else 'masque0'
    service, agent = PROFILES[component][:2]
    target = '/etc/' + agent + '/cascade-routing.json'
    link = '/etc/lazgate-cascade/' + interface + '.conf'
    if present(link) and (not os.path.islink(link) or os.readlink(link) != target):
        raise RuntimeError('unrecognized cascade participant link')
    dropin = '/etc/systemd/system/' + service + '.service.d/60-lazgate-cascade.conf'
    if component == 'masque' and present(dropin):
        current = transport_file(dropin).decode()
        if current not in (CASCADE_SOURCE_DEPENDENCY, MASQUE_TRANSPORT_UNIT):
            raise RuntimeError('unrecognized MASQUE cascade service override')
        if current == MASQUE_TRANSPORT_UNIT and transport_service_active(MASQUE_UNIT):
            run('systemctl', 'stop', MASQUE_UNIT, purpose='Stop MASQUE before detaching the cascade')
    remove(link, links=True)
    remove(target)
    remove(dropin)
    cascade_restart_dropin(service + '.service', False)
    others = [p for p in ('/etc/lazgate-cascade/awg0.conf', '/etc/lazgate-cascade/masque0.conf', '/etc/lazgate-amnezia-agent/cascade-routing.json', '/etc/lazgate-masque-agent/cascade-routing.json') if present(p)]
    tunnel = present('/etc/amnezia/amneziawg/lz-awg-out.conf')
    if others:
        run(CASCADE_UTILS, 'update', purpose='Apply the updated cascade configuration')
    else:
        clean_cascade_network()
    if not others and tunnel:
        stop('awg-quick@lz-awg-out.service')
        links = json.loads(run('ip', '-j', 'link', 'show', purpose='Find the cascade outbound interface'))
        if any(link.get('ifname') == 'lz-awg-out' for link in links):
            run('awg-quick', 'down', '/etc/amnezia/amneziawg/lz-awg-out.conf', purpose='Disconnect the cascade outbound tunnel')
            links = json.loads(run('ip', '-j', 'link', 'show', purpose='Verify removal of the cascade outbound interface'))
            if any(link.get('ifname') == 'lz-awg-out' for link in links):
                raise RuntimeError('outgoing tunnel remains active')
        remove('/etc/amnezia/amneziawg/lz-awg-out.conf')
    if not others:
        remove(CASCADE_SNAPSHOT)
        cascade_restart_dropin(ROUTING_UNIT, False)
        for unit in ('lazgate-cascade-utils.timer', 'lazgate-cascade-utils.service', ROUTING_UNIT):
            stop(unit)
    run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')
    if retire_firewall:
        detach_firewall(component)


def detach_firewall(component):
    owner = registry()['components'].get(component, {})
    if owner.get('installation_id') and owner.get('origin') == 'lazgate':
        ufw_retire_routes(component, owner['installation_id'], (), egress='lz-awg-out')


def masque_legacy_scopes():
    import tomllib
    path = '/etc/masque/masque.toml'
    safe(path, False)
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('untrusted MASQUE configuration for firewall cleanup')
    with open(path, 'rb') as config:
        native = tomllib.load(config)
    listeners = set()
    for entry in native['listeners']:
        transport = {'http2': 'tcp', 'http3': 'udp'}[entry['transport']]
        port = int(entry['listen_addr'].rsplit(':', 1)[1])
        if not 1 <= port <= 65535:
            raise RuntimeError('invalid MASQUE listener in installed configuration')
        listeners.add((transport, str(port)))
    pools = {}
    proxy = native.get('ip_proxy', {})
    if proxy.get('enabled'):
        if proxy.get('tun_name') != 'masque0':
            raise RuntimeError('unrecognized MASQUE TUN ownership')
        families = (4,) if '::/0' in proxy.get('deny_targets', ()) else (4, 6)
        for family in families:
            pool = ipaddress.ip_network(proxy['ipv%d_pool' % family])
            if pool.version != family or pool.prefixlen == 0:
                raise RuntimeError('invalid MASQUE pool in installed configuration')
            pools[family] = str(pool)
    return listeners, pools


def masque_cleanup_plan():
    """Prove the actual chain members individually against the installed config."""
    import shlex
    tables = {}
    chains = {'filter': {'LZ_MASQUE_IN', 'LZ_MASQUE_FWD'}, 'nat': {'LZ_MASQUE_NAT'}}
    for family, tool in ((4, 'iptables'), (6, 'ip6tables')):
        if family == 6 and (not present('/proc/net/if_inet6') or not pathlib.Path('/proc/net/if_inet6').read_text().strip()):
            continue
        for table in ('filter', 'nat'):
            command = [tool, '-w', '10', '-t', table]
            lines = [shlex.split(line) for line in run(*command, '-S', purpose=f'Find MASQUE firewall chains - {table}').splitlines()]
            if any(len(line) == 2 and line[0] == '-N' and line[1] in chains[table] for line in lines):
                tables[family, table] = command, lines
    if not tables:
        return []
    owner = registry()['components'].get('masque', {})
    installation = owner.get('installation_id')
    if not installation:
        raise RuntimeError('cannot confirm ownership of MASQUE network resources')
    ufw_installation_owner('masque', installation, cleaning=True)
    listeners, pools = masque_legacy_scopes()
    result = []
    for family in (4, 6):
        inbound = [['-p', proto, '--dport', port, '-j', 'ACCEPT'] for proto, port in sorted(listeners)]
        forward, translate = [], []
        if family in pools:
            pool = pools[family]
            forward = [['-i', 'masque0', '-s', pool, '-j', 'ACCEPT'],
                       ['-o', 'masque0', '-d', pool, '-m', 'conntrack', '--ctstate', 'RELATED,ESTABLISHED', '-j', 'ACCEPT']]
            translate = [['-s', pool, '!', '-o', 'masque0', '-j', 'MASQUERADE']]
        scopes = [('filter', 'INPUT', 'LZ_MASQUE_IN', inbound),
                  ('filter', 'FORWARD', 'LZ_MASQUE_FWD', forward),
                  ('nat', 'POSTROUTING', 'LZ_MASQUE_NAT', translate)]
        for table, parent, chain, expected in scopes:
            if (family, table) not in tables:
                continue
            command, lines = tables[family, table]
            if ['-N', chain] not in lines:
                continue
            jump = ['-A', parent, '-j', chain]
            references = [line for line in lines if any(
                flag in ('-j', '--jump', '-g', '--goto') and target == chain
                for flag, target in zip(line, line[1:]))]
            if references not in ([], [jump]):
                raise RuntimeError('unproven reference to ' + chain)
            actual = [line for line in lines if line[:2] == ['-A', chain]]
            matched = []
            for rule in expected:
                _, code = run(*command, '-C', chain, *rule, allowed=(0, 1), result=True, purpose=f'Check for the managed firewall rule - {chain}')
                if code == 0:
                    matched.append(rule)
            if len(actual) != len(matched):
                raise RuntimeError('MASQUE firewall chain has unexpected members: ' + chain)
            # Guard foreign rules even if introduced between inventory and
            # application: deletion is exact, and -X refuses a nonempty chain.
            result.append((command, chain, references, matched))
    return result


def clean_masque_network():
    if not shutil.which('iptables') and not present('/usr/local/libexec/lazgate-masque-network'):
        print('Already absent: MASQUE network implementation', flush=True)
        return
    for command, chain, references, matched in masque_cleanup_plan():
        for reference in references:
            run(*command, '-D', *reference[1:], purpose=f'Remove the reference to the MASQUE chain - {chain}')
        for rule in matched:
            run(*command, '-D', chain, *rule, purpose=f'Remove the managed MASQUE rule - {chain}')
        run(*command, '-X', chain, purpose=f'Delete the empty MASQUE chain - {chain}')


def clean_certificate(component):
    if component not in ('hysteria', 'masque'):
        return
    prefix = 'lazgate-' + component
    paths = inventory_files(['/etc/letsencrypt/renewal/' + prefix + '-*.conf',
                             '/etc/letsencrypt/' + prefix + '-inactive/*.conf'])
    names = {os.path.basename(path)[:-5] for path in paths}
    for base in ('live', 'archive'):
        names.update(os.path.basename(path) for path in inventory_files(['/etc/letsencrypt/' + base + '/' + prefix + '-*']))
    for name in names:
        if not re.fullmatch(re.escape(prefix) + '-[a-f0-9]{64}', name):
            raise RuntimeError('unexpected certificate lineage')
        for base in ('live', 'archive'):
            remove('/etc/letsencrypt/' + base + '/' + name)
        remove('/etc/letsencrypt/renewal/' + name + '.conf')
        remove('/etc/letsencrypt/' + prefix + '-inactive/' + name + '.conf')
    for path in ('/etc/letsencrypt/renewal-hooks/deploy/' + prefix,
                 '/etc/letsencrypt/' + prefix + '-inactive',
                 '/etc/letsencrypt/' + prefix + '-hooks'):
        remove(path)


def clean_web(component):
    path = CADDY_SITES + '/' + component + '.caddy'
    backup = CADDY_SITES + '/.' + component + '-uninstall-backup'
    if not present(path) and not present(backup):
        return
    safe(path)
    safe(backup)
    source = path if present(path) else backup
    expected = '# LazGate route owner: ' + component
    text = pathlib.Path(source).read_text()
    if expected not in text.splitlines():
        raise RuntimeError('unrecognized Caddy fragment: ' + source)
    if present(path):
        if present(backup):
            raise RuntimeError('overlapping Caddy transaction; preserve both fragments')
        os.rename(path, backup)
    try:
        run('/opt/lazgate/bin/caddy', 'validate', '--config', '/opt/lazgate/Caddyfile', '--adapter', 'caddyfile', purpose='Validate the remaining Caddy configuration')
        state = run('systemctl', 'show', '-p', 'ActiveState', '--value', 'lazgate-caddy.service', purpose='Check whether Caddy is running').strip()
        if state == 'active':
            run('systemctl', 'reload', 'lazgate-caddy.service', purpose='Apply Caddy configuration after removing the site')
        elif state in ('inactive', 'failed'):
            print('Caddy is stopped; site removed without reload or start', flush=True)
        else:
            raise RuntimeError('Caddy state is not stable: ' + state)
    except Exception:
        os.rename(backup, path)
        raise
    remove(backup)


def account_unused(user):
    for path, text in systemd_definitions():
        if re.search(r'^\s*(User|Group)\s*=\s*' + re.escape(user) + r'\s*$', text, re.M):
            raise RuntimeError('account used by remaining systemd unit: ' + user + ': ' + path)


def process_identity(pid):
    fields = pathlib.Path('/proc', str(pid), 'stat').read_text(errors='replace').rsplit(')', 1)[1].split()
    return int(fields[1]), fields[19]  # parent and start time in clock ticks


def verify_management_processes(account):
    uid = account.pw_uid
    ancestors = json.loads(os.environ.get('LAZGATE_CLEANUP_ANCESTORS', '{}'))
    unit = 'user@%d.service' % uid
    props = run('systemctl', 'show', '-p', 'MainPID', '-p', 'ControlGroup', unit,
                purpose='Inspect the user manager PID and cgroup')
    manager = dict(line.split('=', 1) for line in props.splitlines() if '=' in line)
    main_pid = int(manager.get('MainPID', 0))
    group = manager.get('ControlGroup', '')
    for proc in pathlib.Path('/proc').iterdir():
        if not proc.name.isdecimal():
            continue
        try:
            status = (proc / 'status').read_text(errors='replace')
            if uid not in map(int, re.search(r'^Uid:\s*(.*)$', status, re.M)[1].split()):
                continue
            parent, started = process_identity(proc.name)
            if ancestors.get(proc.name) == started:
                continue
            name = (proc / 'comm').read_text(errors='replace').strip()
            groups = [(line.split(':', 2)[2]) for line in (proc / 'cgroup').read_text().splitlines()]
            # systemd delegates its subtree. Only init.scope belongs to the
            # manager itself; services below app.slice must never pass here.
            if group and any(g in (group, group + '/init.scope') for g in groups):
                exe = os.path.realpath(proc / 'exe')
                managers = ('/usr/lib/systemd/systemd', '/lib/systemd/systemd')
                helpers = managers + ('/usr/lib/systemd/systemd-executor', '/lib/systemd/systemd-executor')
                if int(proc.name) == main_pid and exe in managers:
                    continue
                if main_pid and parent == main_pid and name == '(sd-pam)' and exe in helpers:
                    continue
            raise RuntimeError('management account %s still runs PID %s (%s), cgroup %s' %
                               (account.pw_name, proc.name, name, ', '.join(groups)))
        except (FileNotFoundError, ProcessLookupError):
            if proc.exists():
                raise

    sessions = run('loginctl', 'list-sessions', '--no-legend', '--no-pager',
                   purpose='Check for other management sessions')
    for line in sessions.splitlines():
        columns = line.split()
        if len(columns) < 3 or columns[1] != str(uid):
            continue
        session = columns[0]
        leader = run('loginctl', 'show-session', session, '-p', 'Leader', '--value', purpose=f'Identify the session leader - {session}').strip()
        if leader == str(main_pid) and main_pid:
            continue
        if leader.isdecimal() and pathlib.Path('/proc', leader).exists():
            if ancestors.get(leader) == process_identity(leader)[1]:
                continue
            name = pathlib.Path('/proc', leader, 'comm').read_text(errors='replace').strip()
            raise RuntimeError('management account %s has another session %s: PID %s (%s)' %
                               (account.pw_name, session, leader, name))
        raise RuntimeError('cannot confirm owner of session %s for %s (Leader=%s)' %
                           (session, account.pw_name, leader))


def clean_account(user, home, management=False, receipt=None):
    import pwd
    import grp
    try:
        account = pwd.getpwnam(user)
    except KeyError:
        account = None
    if account is not None:
        if account.pw_dir != home:
            raise RuntimeError('account has an unexpected home: ' + user)
        # Force is restricted to the management login whose authenticated SSH
        # channel carries this result; never kill that channel with pkill.
        # A standalone root invocation has no panel operation. Use ordinary
        # userdel there, which refuses a busy login.
        if management and os.environ.get('LAZGATE_OPERATION_ID'):
            account_unused(user)
            if not receipt or not present(receipt + '/delivery.json'):
                raise RuntimeError('configure PublicBaseURL for cleanup receipt delivery before removing management access')
            send_receipt(receipt, 'probe')
            install_recovery_units(*receipt_units(receipt))
            verify_management_processes(account)
            run('userdel', '--force', user, purpose='Remove the management account')
        else:
            account_unused(user)
            run('userdel', user, purpose=f'Remove the service account - {user}')
    remove(home)
    try:
        grp.getgrnam(user)
    except KeyError:
        return
    run('groupdel', user, purpose=f'Remove the service group - {user}')


def ufw_route_scope(transport, family):
    if not transport.startswith('route/'):
        return None
    _, incoming, outgoing, network = transport.split('/', 3)
    if any(not re.fullmatch(r'[A-Za-z0-9._:][A-Za-z0-9._:-]{0,14}', name)
           for name in (incoming, outgoing)) or incoming == outgoing:
        raise RuntimeError('invalid UFW route interfaces')
    network = ipaddress.ip_network(network)
    if network.version != int(family) or not network.prefixlen:
        raise RuntimeError('invalid UFW source network')
    return incoming, outgoing, str(network)


def ufw_bind_scope(transport, family):
    if not transport.startswith('bind/'):
        return None
    _, protocol, address = transport.split('/', 2)
    network = ipaddress.ip_network(address)
    if (protocol not in ('tcp', 'udp') or network.version != int(family)
            or network.prefixlen != network.max_prefixlen or network.is_loopback):
        raise RuntimeError('invalid bound UFW listener scope')
    return protocol, str(network)



def ufw_record_path(installation, family, port=None, transport='udp'):
    if str(uuid.UUID(installation)) != installation or family not in ('4', '6'):
        raise RuntimeError('invalid UFW installation or family')
    if port is not None and (type(port) is not int or not 1 <= port <= 65535):
        raise RuntimeError('invalid UFW listener port')
    key = installation + '-' + family
    if port is not None:
        key += '-' + str(port)
    if transport == 'tcp' and port is not None:
        key += '-tcp'
    elif ufw_route_scope(transport, family):
        if port != 1:
            raise RuntimeError('invalid route rule identity')
        key += '-route-' + hashlib.sha256(transport.encode()).hexdigest()
    elif ufw_bind_scope(transport, family):
        if port is None:
            raise RuntimeError('invalid bound listener identity')
        key += '-bind-' + hashlib.sha256(transport.encode()).hexdigest()
    elif transport != 'udp':
        raise RuntimeError('invalid UFW listener transport')
    return ROOT + '/ufw/' + key + '.json'


def ufw_record(installation, family, port=None, transport='udp'):
    path = ufw_record_path(installation, family, port, transport)
    if transport == 'udp' and port is not None and not present(path):
        legacy = ufw_record(installation, family)
        if legacy and legacy['port'] == port:
            return legacy
        return None
    safe(path)
    if not present(path):
        return None
    directory = os.stat(os.path.dirname(path))
    if directory.st_uid != 0 or stat.S_IMODE(directory.st_mode) != 0o700:
        raise RuntimeError('unsafe UFW ownership directory')
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600:
        raise RuntimeError('unsafe UFW ownership record')
    value = json.loads(pathlib.Path(path).read_text())
    if (set(value) - {'transport', 'watchdog_version'} != {'installation', 'family', 'port', 'marker', 'phase'}
            or value.get('transport', 'udp') != transport
            or value['installation'] != installation or value['family'] != family
            or type(value['port']) is not int or not 1 <= value['port'] <= 65535
            or port is not None and value['port'] != port
            or str(uuid.UUID(value['marker'])) != value['marker']
            or value['phase'] not in ('pending', 'applied', 'confirmed', 'removing')):
        raise RuntimeError('invalid UFW ownership record')
    if 'watchdog_version' in value:
        version_key(value['watchdog_version'])
    return value


def ufw_owned_record_path(record):
    installation, family = record['installation'], record['family']
    transport = record.get('transport', 'udp')
    legacy = ufw_record(installation, family) if transport == 'udp' else None
    if legacy and legacy['port'] == record['port']:
        if legacy['marker'] != record['marker']:
            raise RuntimeError('UFW provenance changed')
        return ufw_record_path(installation, family)
    return ufw_record_path(installation, family, record['port'], transport)


def save_ufw_record(record):
    atomic(ufw_owned_record_path(record), (json.dumps(record, sort_keys=True) + '\n').encode())


def ufw_installation_owner(component, installation, cleaning=False):
    item = registry()['components'].get(component)
    if (component not in PROFILES or not item or item['origin'] != 'lazgate'
            or item.get('installation_id') != installation
            or item['phase'] == 'cleaning' and not cleaning):
        raise RuntimeError('UFW resource has no matching installation provenance')
    ownership(component, installation)


def ufw_change_listener(record, action, digest=None, mode='', reason=''):
    if not re.fullmatch('[a-f0-9]{64}', digest or '') and digest is not None:
        raise RuntimeError('invalid UFW rules fingerprint')
    family = record['family']
    if digest is None:
        path = '/etc/ufw/user.rules' if family == '4' else '/etc/ufw/user6.rules'
        safe(path, False)
        digest = hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest()
    network = '0.0.0.0/0' if family == '4' else '::/0'
    route = ufw_route_scope(record.get('transport', 'udp'), family)
    if route:
        incoming, outgoing, source = route
        args = ['route', 'allow', 'in', 'on', incoming, 'out', 'on', outgoing, 'from', source, 'to', network]
    else:
        transport, destination = ufw_bind_scope(record.get('transport', 'udp'), family) or (record.get('transport', 'udp'), network)
        args = ['allow', 'in', 'proto', transport, 'from', network, 'to', destination,
                'port', str(record['port'])]
    args += ['comment', 'lazgate-' + record['marker']]
    if action == 'remove':
        args.insert(1 if route else 0, 'delete')
    if mode not in ('', 'active', 'inactive'):
        raise RuntimeError('invalid expected UFW mode')
    output = run_script('apply-firewall.py', UFW_CHANGE_SOURCE, '/usr/bin/python3', action, family, digest, *args,
               purpose='Apply the UFW rule change', env=('env', 'LC_ALL=C', 'LAZGATE_EXPECTED_UFW_MODE=' + mode,
                                                         'LAZGATE_UFW_REMOVAL_REASON=' + reason))
    if action == 'remove' and 'UFW owned rule removal verified' in output.splitlines():
        if route:
            flow = dict(direction='routed', input_interface=incoming, output_interface=outgoing, source=source)
        else:
            flow = dict(direction='incoming', transport=transport, port=record['port'], destination=destination)
        flow['family'] = int(family)
        print('LAZGATE_UFW_REMOVED ' + json.dumps(dict(flow=flow, reason=reason)), flush=True)



def ufw_inspect_listener(component, installation, family, port, transport, established=False):
    ufw_installation_owner(component, installation)
    record = ufw_record(installation, family, port, transport)
    if record and established:
        if record['phase'] == 'confirmed':
            ufw_change_listener(record, 'verify')
        elif record['phase'] != 'removing':
            raise RuntimeError('existing UFW listener transaction is not confirmed')
    print('LAZGATE_UFW_RECORD ' + ('present' if record else 'absent'), flush=True)


def ufw_watchdog_units(component, record):
    unit = 'lazgate-ufw-' + record['marker']
    procedure = procedure_path(component, record['watchdog_version'])
    safe(procedure)
    argv = ['/bin/sh', procedure, 'ufw-rollback', record['installation'], record['family'],
            str(record['port']), record['marker'], record.get('transport', 'udp')]
    # Every argument is a validated identifier, integer or fixed absolute path.
    service = ('[Unit]\nDescription=LazGate scoped UFW recovery\nAfter=ufw.service\n'
               '[Service]\nType=oneshot\nExecStart=' + ' '.join(argv) + '\n')
    timer = ('[Unit]\nDescription=LazGate UFW confirmation deadline\n'
             '[Timer]\nOnActiveSec=120s\nAccuracySec=1s\nUnit=' + unit + '.service\n'
             '[Install]\nWantedBy=timers.target\n')
    directory = ROOT + '/ufw-watchdogs/' + record['marker']
    return unit, directory, {'service': service.encode(), 'timer': timer.encode()}


def ufw_arm_watchdog(component, record):
    if 'watchdog_version' not in record:
        # A previously delivered transient watchdog remains associated with its
        # old procedure until that transaction is reconciled.
        unit = 'lazgate-ufw-' + record['marker']
        active = run('systemctl', 'is-active', unit + '.timer', allowed=(0, 3, 4), purpose='Check the UFW rollback timer').strip()
        if active != 'active':
            run('systemd-run', '--quiet', '--property=Type=oneshot', '--unit=' + unit, '--on-active=120s',
                '/bin/sh', procedure_path(component, VERSION), 'ufw-rollback', record['installation'],
                record['family'], str(record['port']), record['marker'], record.get('transport', 'udp'), purpose='Schedule UFW rule rollback')
        return
    unit, directory, units = ufw_watchdog_units(component, record)
    safe(procedure_path(component, record['watchdog_version']), False)
    install_recovery_units(unit, directory, units)


def install_recovery_units(unit, directory, units):
    private_directory(os.path.dirname(directory))
    private_directory(directory)
    for suffix, content in units.items():
        path = directory + '/' + unit + '.' + suffix
        safe(path)
        if present(path):
            info = os.stat(path)
            if info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600 or pathlib.Path(path).read_bytes() != content:
                raise RuntimeError('recovery unit was externally modified: ' + path)
        else:
            atomic(path, content)
        link = '/etc/systemd/system/' + unit + '.' + suffix
        if present(link) and (not os.path.islink(link) or os.readlink(link) != path):
            raise RuntimeError('recovery unit has conflicting origin: ' + link)
    run('systemctl', 'link', directory + '/' + unit + '.service', purpose=f'Register the recovery service - {unit}')
    run('systemctl', 'enable', directory + '/' + unit + '.timer', purpose=f'Enable the recovery timer at boot - {unit}')
    run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')
    # start is idempotent and does not postpone an already running deadline.
    run('systemctl', 'start', unit + '.timer', purpose=f'Start the recovery timer - {unit}')
    run('systemctl', 'is-active', '--quiet', unit + '.timer', purpose=f'Verify that the recovery timer is active - {unit}')


def ufw_disarm_watchdog(component, record):
    if 'watchdog_version' not in record:
        return
    unit, directory, units = ufw_watchdog_units(component, record)
    remove_recovery_units(unit, directory, units)
    parent = ROOT + '/ufw-watchdogs'
    safe(parent)
    if present(parent) and not os.listdir(parent):
        os.rmdir(parent)


def remove_recovery_units(unit, directory, units):
    # Validate all artifacts before touching any of them. A running recovery
    # service must not stop itself while holding the common host lock.
    links = []
    files = []
    for suffix, content in units.items():
        path = directory + '/' + unit + '.' + suffix
        safe(path)
        if present(path):
            info = os.stat(path)
            if info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600 or pathlib.Path(path).read_bytes() != content:
                raise RuntimeError('recovery unit was externally modified: ' + path)
            files.append(path)
        candidates = ['/etc/systemd/system/' + unit + '.' + suffix]
        if suffix == 'timer':
            candidates.append('/etc/systemd/system/timers.target.wants/' + unit + '.timer')
        for link in candidates:
            safe(os.path.dirname(link))
            if present(link):
                if not os.path.islink(link) or os.readlink(link) != path:
                    raise RuntimeError('recovery unit has conflicting origin: ' + link)
                links.append(link)
    if links or files:
        run('systemctl', 'stop', unit + '.timer', purpose=f'Stop the recovery timer - {unit}')
        stamp = '/var/lib/systemd/timers/stamp-' + unit + '.timer'
        if unit.startswith('lazgate-settings-') and present(stamp):
            remove(stamp)
        for link in links:
            remove(link, links=True)
        for path in files:
            remove(path)
        if present(directory):
            safe(directory, False)
            os.rmdir(directory)
        run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')


def settings_files(component):
    return {
        'shoes': ('/etc/shoes/config.yaml', CADDY_SITES + '/shoes.caddy'),
        'hysteria': ('/etc/hysteria/config.yaml', CADDY_SITES + '/hysteria.caddy'),
        'amnezia': ('/etc/amnezia/amneziawg/awg0.conf', '/etc/amnezia/amneziawg/awg0.conf.geoip.json',
                    '/var/lib/lazgate-amnezia-agent/awg/awg0.conf'),
        'masque': ('/etc/masque/masque.toml', '/usr/local/libexec/lazgate-masque-network',
                   '/etc/masque/certs/server.crt', '/etc/masque/certs/server.key', CADDY_SITES + '/masque.caddy'),
    }[component]


def settings_file(path):
    safe(path)
    if not present(path):
        return None
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode):
        raise RuntimeError('invalid settings rollback file: ' + path)
    return dict(content=base64.b64encode(pathlib.Path(path).read_bytes()).decode(),
                uid=info.st_uid, gid=info.st_gid, mode=stat.S_IMODE(info.st_mode))


def restore_settings_file(path, original):
    safe(path)
    if original is None:
        remove(path)
        return
    directory = os.path.dirname(path)
    fd, pending = tempfile.mkstemp(prefix='.lazgate-rollback-', dir=directory)
    try:
        with os.fdopen(fd, 'wb') as out:
            os.fchown(out.fileno(), original['uid'], original['gid'])
            os.fchmod(out.fileno(), original['mode'])
            out.write(base64.b64decode(original['content'], validate=True))
            out.flush()
            os.fsync(out.fileno())
        os.replace(pending, path)
        fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if os.path.exists(pending):
            os.unlink(pending)


def settings_ufw_records(installation):
    directory = ROOT + '/ufw'
    safe(directory)
    result = {}
    if present(directory):
        for name in sorted(os.listdir(directory)):
            if not name.startswith(installation + '-'):
                continue
            path = directory + '/' + name
            item = settings_file(path)
            if item['uid'] != 0 or item['mode'] != 0o600:
                raise RuntimeError('unsafe UFW ownership record')
            value = json.loads(base64.b64decode(item['content']))
            record = ufw_record(installation, value['family'], value['port'], value.get('transport', 'udp'))
            if not record or ufw_owned_record_path(record) != path:
                raise RuntimeError('unexpected settings UFW ownership record')
            result[record['marker']] = record
    return result


def ufw_family_files(family):
    return ('/etc/ufw/user.rules', 'iptables', 'ufw-user-') if family == '4' else (
        '/etc/ufw/user6.rules', 'ip6tables', 'ufw6-user-')


def ufw_settings_snapshot(records):
    snapshot = {}
    for family in {'4', '6'}:
        path, tool, prefix = ufw_family_files(family)
        safe(path)
        if not present(path):
            continue
        current = settings_file(path)
        live = run(tool, '-w', '5', '-S', purpose='Check firewall rules before rollback').splitlines() if any(r['family'] == family for r in records.values()) else []
        snapshot[family] = dict(file=current, live=[rule for rule in live if rule.startswith('-A ' + prefix)])
    return snapshot


def scoped_insert(current, original, start, end, rows, end_marker=None):
    # Anchor insertion to surviving neighbours. Later additions and deletions
    # by UFW users remain in their current order.
    for line in original[end:]:
        if line.strip() and current.count(line) == 1 and original.count(line) == 1:
            position = current.index(line)
            if end_marker is not None and position and line.startswith('-A ') and current[position - 1].startswith('### tuple ### '):
                position -= 1
            return position, current[:position] + rows + current[position:]
    for line in reversed(original[:start]):
        if line.strip() and current.count(line) == 1 and original.count(line) == 1:
            position = current.index(line) + 1
            if end_marker is not None and position < len(current) and line.startswith('### tuple ### ') and current[position].startswith('-A '):
                position += 1
            return position, current[:position] + rows + current[position:]
    position = current.index(end_marker) if end_marker is not None else len(current)
    return position, current[:position] + rows + current[position:]


def simple_ufw_rule(args):
    fields = {}
    if len(args) % 2:
        return None
    for key, value in zip(args[::2], args[1::2]):
        if key == '-m' and value in ('tcp', 'udp'):
            continue
        if key not in ('-s', '-d', '-i', '-o', '-p', '--dport', '-j') or key in fields:
            return None
        if key in ('-s', '-d'):
            network = ipaddress.ip_network(value, strict=False)
            if network.prefixlen == 0:
                continue
            value = str(network)
        fields[key] = value
    return fields


def ufw_restore_settings_rule(record, snapshot):
    import shlex
    path, tool, prefix = ufw_family_files(record['family'])
    old = base64.b64decode(snapshot['file']['content']).decode().splitlines(keepends=True)
    tag = ' comment=' + ('lazgate-' + record['marker']).encode().hex()
    positions = [i for i, line in enumerate(old) if line.startswith('### tuple ### ') and line.rstrip('\n').endswith(tag)]
    if len(positions) != 1 or positions[0] + 1 >= len(old):
        raise RuntimeError('missing original scoped UFW tuple')
    index = positions[0]
    pair = old[index:index + 2]
    args = shlex.split(pair[1])
    if len(args) < 4 or args[0] != '-A' or args[1] not in {prefix + 'input', prefix + 'forward'}:
        raise RuntimeError('unexpected original UFW rule')
    chain = args[1]
    old_live = [line for line in snapshot['live'] if line.startswith('-A ' + chain + ' ')]
    saved_args = args[2:]
    expected = simple_ufw_rule(saved_args)
    if not expected or expected.get('-j') != 'ACCEPT':
        raise RuntimeError('invalid scoped UFW rollback permission')
    original = [line for line in old_live if simple_ufw_rule(shlex.split(line)[2:]) == expected]
    lock_path = '/run/ufw.lock'
    safe(lock_path)
    with os.fdopen(os.open(lock_path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600), 'r+') as lock:
        meta = os.fstat(lock.fileno())
        if not stat.S_ISREG(meta.st_mode) or meta.st_uid != 0 or meta.st_mode & 0o022:
            raise RuntimeError('unsafe UFW lock')
        fcntl.lockf(lock, fcntl.LOCK_EX)
        current_file = settings_file(path)
        current = base64.b64decode(current_file['content']).decode().splitlines(keepends=True)
        matches = [i for i, line in enumerate(current) if line.startswith('### tuple ### ') and line.rstrip('\n').endswith(tag)]
        if matches and (len(matches) != 1 or current[matches[0]:matches[0]+2] != pair):
            raise RuntimeError('UFW rollback tuple changed independently')
        if not matches and any(line.startswith('-A ' + chain + ' ') and
                               simple_ufw_rule(shlex.split(line)[2:]) == expected for line in current):
            raise RuntimeError('UFW rollback would overlap an independently added rule')
        enabled = run('env', 'LC_ALL=C', tool, '-w', '5', '-S', purpose='Check firewall rule order').splitlines()
        active = '-N ' + chain in enabled
        live = [line for line in enabled if line.startswith('-A ' + chain + ' ')]
        _, present_code = run(tool, '-w', '5', '-C', chain, *saved_args, allowed=(0, 1), result=True, purpose='Check for the saved firewall rule') if active else ('', 1)
        if not matches and present_code == 0:
            raise RuntimeError('cannot identify an independently added live UFW rule')
        if active and present_code != 0 and len(original) != 1:
            raise RuntimeError('cannot determine the original live UFW rule order')
        if not matches:
            _, updated = scoped_insert(current, old, index, index + 2, pair, 'COMMIT\n')
            desired = dict(current_file, content=base64.b64encode(''.join(updated).encode()).decode())
            restore_settings_file(path, desired)
        if active and present_code != 0:
            position = old_live.index(original[0])
            insert, _ = scoped_insert(live, old_live, position, position + 1, original)
            run(tool, '-w', '5', '-I', chain, str(insert + 1), *saved_args, purpose=f'Restore the firewall rule - {chain}')
    ufw_change_listener(record, 'verify')


def settings_state_path(component):
    return ROOT + '/ufw-settings/' + component + '.json'


def settings_recovery_units(component, state, procedure_component=None):
    operation = state['operation']
    unit = 'lazgate-settings-' + component + '-' + operation
    directory = ROOT + '/ufw-settings/' + unit
    procedure = procedure_path(procedure_component or component, state['version'])
    safe(procedure, False)
    if component == 'cascade':
        command = ' cascade-settings-rollback ' + operation
    else:
        command = ' settings-rollback ' + state['installation'] + ' ' + operation
    service = ('[Unit]\nDescription=LazGate VPN settings recovery\nAfter=ufw.service\n'
               '[Service]\nType=oneshot\nRestart=on-failure\nRestartSec=15s\nExecStart=/bin/sh '
               + procedure + command + '\n')
    timer = ('[Unit]\nDescription=LazGate VPN settings confirmation deadline\n'
             '[Timer]\nOnCalendar=' + state['deadline'] + '\nPersistent=true\nAccuracySec=1s\nUnit=' + unit
             + '.service\n[Install]\nWantedBy=timers.target\n')
    return unit, directory, {'service': service.encode(), 'timer': timer.encode()}


def settings_save(component, state):
    atomic(settings_state_path(component), (json.dumps(state, sort_keys=True) + '\n').encode())


def settings_load(component):
    value = settings_file(settings_state_path(component))
    if value is None:
        return None
    if value['uid'] != 0 or value['mode'] != 0o600:
        raise RuntimeError('unsafe VPN settings transaction')
    return json.loads(base64.b64decode(value['content']))


def settings_clock(offset=timedelta()):
    return (datetime.now(timezone.utc) + offset).strftime('%Y-%m-%d %H:%M:%S UTC')


def group_directory(operation):
    if str(uuid.UUID(operation)) != operation:
        raise RuntimeError('invalid settings group')
    return ROOT + '/settings-groups/' + operation


def group_json(path):
    safe(path)
    if not present(path):
        return None
    meta = os.stat(path)
    if not stat.S_ISREG(meta.st_mode) or meta.st_uid != 0 or stat.S_IMODE(meta.st_mode) != 0o600:
        raise RuntimeError('unsafe settings group receipt')
    return json.loads(pathlib.Path(path).read_bytes())


def settings_lifetime(component):
    # The Shoes agent can wait for HTTP-01 for 15 minutes during an edit.
    return timedelta(minutes=20 if component == 'shoes' else 7)


def group_authority(operation, action, component=None):
    directory = group_directory(operation)
    path = directory + '/decision.json'
    state = group_json(path)
    if state is None:
        if action != 'init':
            return 'absent'
        state = dict(decision='pending', deadline=settings_clock(settings_lifetime(component)))
        atomic(path, json.dumps(state).encode())
    if state['decision'] == 'pending':
        selected = 'abort' if settings_clock() >= state['deadline'] else action
        if selected in ('commit', 'abort'):
            state['decision'] = selected
            atomic(path, json.dumps(state).encode())
    return state['decision']


def group_read_decision(operation):
    directory = group_directory(operation)
    local = group_authority(operation, 'read')
    if local != 'absent':
        return local
    address = group_json(directory + '/authority.json')
    if address is None:
        raise RuntimeError('settings group authority is not configured')
    key = directory + '/read-key'
    hosts = directory + '/known-hosts'
    safe(key, False)
    safe(hosts, False)
    # This key can only read the decision for this operation. Do not retry
    # through the controller or infer an abort from a transport failure.
    result = subprocess.run(
        ['ssh', '-F', '/dev/null', '-n', '-T', '-i', key, '-p', str(address['port']),
         '-o', 'BatchMode=yes', '-o', 'IdentitiesOnly=yes', '-o', 'StrictHostKeyChecking=yes',
         '-o', 'GlobalKnownHostsFile=/dev/null', '-o', 'UserKnownHostsFile=' + hosts,
         '-o', 'HostKeyAlias=lazgate-settings-authority', '-o', 'ConnectTimeout=4',
         address['user'] + '@' + address['host']], timeout=10, capture_output=True, text=True, check=True)
    line = result.stdout.strip()
    if line not in ('LAZGATE_DECISION pending', 'LAZGATE_DECISION commit', 'LAZGATE_DECISION abort'):
        raise RuntimeError('invalid decision from settings group authority')
    return line.split()[1]


def group_peer_key(operation):
    directory = group_directory(operation)
    private_directory(directory)
    key = directory + '/read-key'
    public = key + '.pub'
    safe(key)
    safe(public)
    if not present(key):
        run('ssh-keygen', '-q', '-t', 'ed25519', '-N', '', '-C', '', '-f', key, purpose='Create the group decision reader key')
    # Derive the public key every time so a crash between the two files is
    # harmless and the controller never receives private material.
    return ' '.join(run('ssh-keygen', '-y', '-f', key, purpose='Read the group public key').split()[:2])


def group_endpoint(operation, host, port, user, public):
    host = str(ipaddress.ip_address(host))
    if not re.fullmatch(r'[a-z_][a-z0-9_-]*', user) or not 1 <= int(port) <= 65535:
        raise RuntimeError('invalid settings authority SSH endpoint')
    ssh_key = re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9@._+-]* [A-Za-z0-9+/]+={0,2}', public)
    if not ssh_key:
        raise RuntimeError('invalid pinned SSH authority host key')
    directory = group_directory(operation)
    desired = dict(host=host, port=int(port), user=user)
    config = directory + '/authority.json'
    hosts = directory + '/known-hosts'
    previous = group_json(config)
    canonical = ('lazgate-settings-authority ' + public + '\n').encode()
    safe(hosts)
    if previous is not None and (previous != desired or pathlib.Path(hosts).read_bytes() != canonical):
        raise RuntimeError('settings group authority changed within the attempt')
    if previous is None:
        atomic(hosts, canonical)
        atomic(config, json.dumps(desired).encode())


def group_authorization(component, operation, user, public=None):
    if component not in PROFILES or PROFILES[component][1] != user:
        raise RuntimeError('settings decision access requires the managed SSH account')
    if group_authority(operation, 'read') == 'absent':
        raise RuntimeError('settings group authority has not been initialized')
    account = pwd.getpwnam(user)
    path = account.pw_dir + '/.ssh/authorized_keys'
    original = settings_file(path)
    if original is None or original['uid'] != account.pw_uid or original['mode'] & 0o077:
        raise RuntimeError('unsafe settings authority authorized_keys')
    tag = ' lazgate-settings-group-' + operation
    before = base64.b64decode(original['content']).decode().splitlines(keepends=True)
    if public is None:
        after = [line for line in before if not (
            line.startswith('restrict,command="/usr/bin/sudo -n /bin/sh ') and
            ' settings-group-read ' + operation + '" ssh-ed25519 ' in line and line.rstrip('\r\n').endswith(tag))]
    else:
        if not re.fullmatch(r'ssh-ed25519 [A-Za-z0-9+/]+={0,2}', public):
            raise RuntimeError('invalid settings decision public key')
        procedure = procedure_path(component, VERSION)
        safe(procedure, False)
        line = ('restrict,command="/usr/bin/sudo -n /bin/sh ' + procedure + ' settings-group-read ' +
                operation + '" ' + public + tag)
        if any(saved.rstrip('\r\n') == line for saved in before):
            after = before
        else:
            separator = '\n' if before and not before[-1].endswith('\n') else ''
            after = [*before, separator + line + '\n']
    if after != before:
        content = base64.b64encode(''.join(after).encode()).decode()
        restore_settings_file(path, dict(original, content=content))


def settings_group_binding():
    operation = os.environ.get('LAZGATE_SETTINGS_GROUP')
    if operation:
        group_directory(operation)
    return operation


def settings_note_rule(component, record, action):
    operation = os.environ.get('LAZGATE_SETTINGS_OPERATION')
    if not operation:
        return
    state = settings_load(component)
    if (not state or state['phase'] != 'pending' or state['operation'] != operation
            or state['installation'] != record['installation'] or settings_clock() >= state['deadline']):
        raise RuntimeError('UFW settings operation is no longer pending')
    marker = record['marker']
    intent = dict(action=action, record=record)
    if state['changed'].get(marker) != intent:
        state['changed'][marker] = intent
        settings_save(component, state)


def clear_awg_partial_rules():
    import shlex
    for tool in ('iptables', 'ip6tables'):
        if tool == 'ip6tables' and not present('/proc/net/if_inet6'):
            continue
        for table, chains in (('filter', ('INPUT', 'FORWARD')), ('nat', ('POSTROUTING',))):
            for chain in chains:
                for line in run(tool, '-w', '5', '-t', table, '-S', chain, purpose=f'Find cascade firewall rules - {chain}').splitlines():
                    args = shlex.split(line)
                    if args[:2] != ['-A', chain] or '--comment' not in args:
                        continue
                    marker = args[args.index('--comment') + 1]
                    if marker == 'lazgate-awg' or marker == 'lazgate-awg-geoip' and chain == 'FORWARD' and '-i' in args and args[args.index('-i') + 1] == 'awg0':
                        run(tool, '-w', '5', '-t', table, '-D', *args[1:], purpose=f'Remove the cascade firewall rule - {table}')


def settings_transaction(component, action, installation, operation):
    if str(uuid.UUID(operation)) != operation:
        raise RuntimeError('invalid VPN settings operation')
    if component not in PROFILES:
        raise RuntimeError('invalid VPN settings component')
    ufw_installation_owner(component, installation, cleaning=action in ('rollback', 'abort'))
    state = settings_load(component)
    same = state and state['operation'] == operation and state['installation'] == installation
    if action in ('begin', 'begin-group', 'begin-rules'):
        group = settings_group_binding()
        firewall_only = action == 'begin-rules'
        if same:
            if group != state.get('group'):
                raise RuntimeError('VPN settings recovery group changed within the attempt')
            if state['phase'] == 'pending':
                expired = group_read_decision(group) == 'abort' if group else settings_clock() >= state['deadline']
                if expired:
                    return settings_transaction(component, 'rollback', installation, operation)
                install_recovery_units(*settings_recovery_units(component, state))
            return state['phase']
        if state and state['phase'] in ('pending', 'prepared', 'rolling-back'):
            raise RuntimeError('another VPN settings operation is awaiting recovery')
        if group and group_read_decision(group) != 'pending':
            return 'expired'
        if state:
            remove_recovery_units(*settings_recovery_units(component, state))
        files = {} if firewall_only else {path: settings_file(path) for path in settings_files(component)}
        if not firewall_only and files[settings_files(component)[0]] is None:
            raise RuntimeError('missing live VPN configuration')
        records = settings_ufw_records(installation)
        for record in records.values():
            if record['phase'] != 'confirmed':
                raise RuntimeError('a UFW rule is awaiting recovery')
            ufw_change_listener(record, 'verify')
        state = dict(phase='pending', installation=installation, operation=operation, version=VERSION, changed={},
                     firewall_only=firewall_only, retain=action != 'begin', group=group,
                     deadline=settings_clock(settings_lifetime(component)),
                     files=files, rules=ufw_settings_snapshot(records), records=records)
        settings_save(component, state)
        install_recovery_units(*settings_recovery_units(component, state))
        return 'pending'
    if not same:
        return 'absent'
    if action == 'status':
        return state['phase']
    group = state.get('group')
    can_abort = not group and action == 'abort' and state['phase'] == 'committed' and 'files' in state
    if state['phase'] in ('committed', 'rolled-back') and not can_abort:
        if action == 'forget' and 'files' in state:
            for name in ('files', 'records', 'rules', 'changed'):
                state.pop(name, None)
            settings_save(component, state)
        remove_recovery_units(*settings_recovery_units(component, state))
        return state['phase']
    if action == 'forget':
        return state['phase']
    if group and action in ('commit', 'rollback', 'abort'):
        decision = group_read_decision(group)
        if decision == 'pending':
            raise RuntimeError('settings group decision is pending')
        if decision == 'commit':
            if state['phase'] != 'prepared':
                raise RuntimeError('VPN settings were not prepared for the group decision')
            action = 'resolved-commit'
        else:
            action = 'rollback'
    if action == 'resolved-commit':
        phase = 'committed'
    elif action in ('check', 'vote', 'commit'):
        if action == 'vote' and not group:
            raise RuntimeError('VPN settings have no decision authority')
        if action in ('check', 'vote') and state['phase'] == 'prepared':
            return 'prepared'
        if state['phase'] != 'pending' or (group_read_decision(group) != 'pending' if group else settings_clock() >= state['deadline']):
            return 'expired'
        current = settings_ufw_records(installation)
        for marker, intent in state['changed'].items():
            record = current.get(marker)
            if intent['action'] == 'append':
                if not record or record['phase'] != 'confirmed':
                    raise RuntimeError('unconfirmed UFW rule at settings commit')
                ufw_change_listener(record, 'verify')
            else:
                if record:
                    raise RuntimeError('retired UFW rule still has an ownership record')
                ufw_change_listener(intent['record'], 'verify-absent')
        if action == 'check':
            return 'pending'
        phase = 'prepared' if action == 'vote' else 'committed'
    else:
        state['phase'] = 'rolling-back'
        settings_save(component, state)
        service, agent = PROFILES[component][:2]
        # Stop any unacknowledged apply, and take down the target VPN using
        # its current configuration before restoring the original boot files.
        if not state.get('files_restored') and not state.get('firewall_only'):
            run('systemctl', 'stop', agent, service, purpose='Stop services before restoring settings')
            if component == 'amnezia':
                clear_awg_partial_rules()
        current = settings_ufw_records(installation)
        for marker, record in current.items():
            if marker in state['changed'] and marker not in state['records']:
                ufw_remove_listener(component, installation, record['family'], port=record['port'],
                                    transport=record.get('transport', 'udp'), check_consumers=True, retain_consumed=True,
                                    reason='VPN settings rolled back')
        for marker, record in state['records'].items():
            if marker in state['changed'] and current.get(marker) != record:
                ufw_restore_settings_rule(record, state['rules'][record['family']])
                save_ufw_record(record)
        different = [file for file, original in state['files'].items() if settings_file(file) != original]
        caddy_backup = CADDY_SITES + '/.hysteria-settings-previous'
        if any(file.startswith(CADDY_SITES + '/') for file in different) or not state.get('firewall_only') and component == 'hysteria' and present(caddy_backup):
            state['reload_caddy'] = True
            settings_save(component, state)
        for file in different:
            restore_settings_file(file, state['files'][file])
        config = settings_files(component)[0]
        if not state.get('firewall_only') and component in ('hysteria', 'masque', 'shoes') and present(config + '.lazgate-settings-previous'):
            remove(config + '.lazgate-settings-previous')
        if not state.get('firewall_only') and component == 'hysteria' and present(caddy_backup):
            remove(caddy_backup)
        if not state.get('firewall_only'):
            state['files_restored'] = True
            settings_save(component, state)
            # A source unit can start the cascade routing unit, which also
            # acquires the common host lock.
            fcntl.flock(7, fcntl.LOCK_UN)
            try:
                run('systemctl', 'start', agent, service, purpose='Start services after restoring settings')
                for unit in (agent, service):
                    run('systemctl', 'is-active', '--quiet', unit, purpose=f'Verify service startup - {unit}')
            finally:
                fcntl.flock(7, fcntl.LOCK_EX)
            state = settings_load(component)
            if not state or state['operation'] != operation or state['phase'] == 'rolled-back':
                return 'rolled-back'
        if state.get('reload_caddy'):
            caddy = 'lazgate-caddy.service'
            active = run('systemctl', 'show', '-p', 'ActiveState', '--value', caddy, purpose='Check Caddy service state').strip()
            if active == 'active':
                run('systemctl', 'reload', caddy, purpose='Apply restored Caddy settings')
            elif active not in ('inactive', 'failed'):
                raise RuntimeError('managed Caddy state is not stable')
        phase = 'rolled-back'
    if phase != 'prepared' and (phase != 'committed' or not state.get('retain')):
        for name in ('files', 'records', 'rules', 'changed'):
            state.pop(name, None)
    state.pop('reload_caddy', None)
    state.pop('files_restored', None)
    state['phase'] = phase
    settings_save(component, state)
    if phase != 'prepared':
        remove_recovery_units(*settings_recovery_units(component, state))
    return phase


def cascade_settings_recovery(operation, action, procedure_component):
    if str(uuid.UUID(operation)) != operation:
        raise RuntimeError('invalid cascade recovery operation')
    backup = '/var/lib/lazgate-cascade/operations/' + operation
    safe(backup)
    if not present(backup):
        return 'absent'
    private_directory(backup)
    receipt = backup + '/settings.json'
    script = backup + '/settings-restore.sh'
    state = settings_file(receipt)
    if state is not None:
        if state['uid'] != 0 or state['mode'] != 0o600:
            raise RuntimeError('unsafe cascade recovery receipt')
        state = json.loads(base64.b64decode(state['content']))
    if action == 'arm':
        safe(backup + '/ready', False)
        with os.fdopen(os.dup(3), 'rb') as source:
            content = source.read(256 * 1024 + 1)
        if not content or len(content) > 256 * 1024:
            raise RuntimeError('invalid cascade settings recovery script')
        group = settings_group_binding()
        if state is None:
            if group and group_read_decision(group) != 'pending':
                return 'expired'
            atomic(script, content, 0o700)
            state = dict(phase='pending', installation=operation, operation=operation, version=VERSION, group=group,
                         deadline=settings_clock(settings_lifetime(procedure_component)))
            atomic(receipt, json.dumps(state).encode())
        else:
            if group != state.get('group'):
                raise RuntimeError('cascade settings recovery group changed within the attempt')
            safe(script, False)
            if pathlib.Path(script).read_bytes() != content:
                raise RuntimeError('cascade recovery script changed within one attempt')
    if state is None:
        return 'absent'
    unit, directory, units = settings_recovery_units('cascade', state, procedure_component)
    phase = state['phase']
    group = state.get('group')
    if phase in ('committed', 'rolled-back') and not (phase == 'committed' and action == 'abort' and not group):
        remove_recovery_units(unit, directory, units)
        return phase
    if group and action in ('commit', 'rollback', 'abort'):
        decision = group_read_decision(group)
        if decision == 'pending':
            raise RuntimeError('settings group decision is pending')
        if decision == 'commit':
            if phase != 'prepared':
                raise RuntimeError('cascade settings were not prepared for the group decision')
            action = 'resolved-commit'
        else:
            action = 'rollback'
    if action in ('arm', 'check', 'vote', 'commit', 'resolved-commit'):
        if action == 'vote' and not group:
            raise RuntimeError('cascade settings have no decision authority')
        if action in ('check', 'vote') and phase == 'prepared':
            return 'prepared'
        if action != 'resolved-commit' and (phase != 'pending'
                or (group_read_decision(group) != 'pending' if group else settings_clock() >= state['deadline'])):
            return 'expired'
        if action == 'arm':
            install_recovery_units(unit, directory, units)
        if action in ('arm', 'check'):
            return 'pending'
        phase = 'prepared' if action == 'vote' else 'committed'
    else:
        state['phase'] = 'rolling-back'
        atomic(receipt, json.dumps(state).encode())
        # The restore script can release the host lock before starting source
        # units. Keep concurrent timer and control-plane rollbacks serialized.
        with open(backup + '/settings-recovery.lock', 'a', opener=lambda path, flags: os.open(path, flags | os.O_NOFOLLOW, 0o600)) as recovery_lock:
            fcntl.flock(recovery_lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            safe(script, False)
            try:
                run('/bin/sh', script, purpose='Restore settings from backup')
            finally:
                fcntl.flock(7, fcntl.LOCK_EX)
        phase = 'rolled-back'
    state['phase'] = phase
    atomic(receipt, json.dumps(state).encode())
    if phase != 'prepared':
        remove_recovery_units(unit, directory, units)
    return phase


def managed_masque_listener(port, transport):
    marker = '/etc/masque/.lazgate-ufw-listeners'
    if not present(marker):
        return False
    safe(marker, False)
    info = os.stat(marker)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size:
        return False
    listeners, _ = masque_legacy_scopes()
    if (transport, str(port)) not in listeners:
        return False
    unit = 'laz-masque.service'
    expected = '/etc/systemd/system/' + unit
    if run('systemctl', 'show', '-p', 'FragmentPath', '--value', unit, purpose=f'Verify service unit ownership - {unit}').strip() != expected:
        return False
    safe(expected, False)
    if 'ExecStart=/usr/local/bin/laz-masque-server --config /etc/masque/masque.toml' not in pathlib.Path(expected).read_text().splitlines():
        return False
    pid = run('systemctl', 'show', '-p', 'MainPID', '--value', unit, purpose=f'Identify the service process - {unit}').strip()
    if not re.fullmatch(r'[1-9][0-9]*', pid):
        return False
    try:
        if os.readlink('/proc/' + pid + '/exe') != '/usr/local/bin/laz-masque-server':
            return False
    except FileNotFoundError:
        return False
    sockets = run('ss', '-H', '-lunp' if transport == 'udp' else '-ltnp', 'sport = :' + str(port), purpose=f'Verify the socket owner - {port}').strip()
    return bool(sockets) and all(set(re.findall(r'pid=([0-9]+)', line)) == {pid} for line in sockets.splitlines())


def managed_hysteria_sockets(port, binds=None, transport='tcp'):
    unit = 'hysteria-server.service'
    expected = '/etc/systemd/system/' + unit
    if run('systemctl', 'show', '-p', 'FragmentPath', '--value', unit, purpose=f'Verify service unit ownership - {unit}').strip() != expected:
        return False
    safe(expected, False)
    dropins = run('systemctl', 'show', '-p', 'DropInPaths', '--value', unit, purpose=f'Check for service overrides - {unit}').split()
    if dropins not in ([], [expected + '.d/60-lazgate-cascade.conf']):
        return False
    binary = '/usr/local/bin/hysteria'
    config = '/etc/hysteria/config.yaml'
    pid = run('systemctl', 'show', '-p', 'MainPID', '--value', unit, purpose=f'Identify the service process - {unit}').strip()
    if not re.fullmatch(r'[1-9][0-9]*', pid):
        return False
    try:
        if os.readlink('/proc/' + pid + '/exe') != binary:
            return False
        argv = pathlib.Path('/proc/' + pid + '/cmdline').read_bytes().rstrip(b'\0').decode().split('\0')
        expected_argv = [binary, 'server', '--config', config]
        cascade_argv = [binary, 'server', '-c', config, '--client-config', '/etc/hysteria/lazgate-cascade-client.yaml']
        if argv not in (expected_argv, cascade_argv):
            return False
    except (FileNotFoundError, UnicodeError):
        return False
    options = '-lunp' if transport == 'udp' else '-ltnpe' if binds is not None else '-ltnp'
    sockets = run('ss', '-H', options, 'sport = :' + str(port), purpose=f'Verify the socket owner - {port}').splitlines()
    if not sockets:
        return False
    actual = set()
    for line in sockets:
        if set(re.findall(r'pid=([0-9]+)', line)) != {pid}:
            return False
        if binds is not None:
            try:
                host = line.split()[3].rsplit(':', 1)[0].strip('[]')
                address = ipaddress.ip_address(host) if host != '*' else ipaddress.ip_address('::')
                if address == ipaddress.IPv6Address('::'):
                    v6only = re.search(r'\bv6only:([01])\b', line)
                    if not v6only:
                        return False
                    if v6only[1] == '0':
                        address = None
                if isinstance(address, ipaddress.IPv6Address) and address.ipv4_mapped:
                    address = address.ipv4_mapped
                actual.add(address)
            except (IndexError, ValueError):
                return False
    # A family-independent listener can fall back to a single-family socket
    # when only that family is available. The reverse equivalence is unsafe.
    return binds is None or actual == binds or (binds == {None} and actual in (
        {ipaddress.IPv4Address('0.0.0.0')}, {ipaddress.IPv6Address('::')}))



def ufw_retire_rebound_web(component, installation, family, port, transport, digest, mode, binds):
    scope = ufw_bind_scope(transport, family)
    if (component != 'hysteria' or (scope or (transport, None))[0] != 'tcp' or not binds
            or not re.fullmatch('[a-f0-9]{64}', digest) or mode not in ('active', 'inactive')):
        raise RuntimeError('invalid Hysteria web retirement')
    addresses = set()
    for bind in binds:
        if bind == '' and scope and len(binds) == 1:
            addresses.add(None)
            continue
        address = ipaddress.ip_address(bind)
        if isinstance(address, ipaddress.IPv6Address) and address.ipv4_mapped:
            address = address.ipv4_mapped
        if getattr(address, 'scope_id', None):
            raise RuntimeError('replacement Hysteria listener must have an unscoped address')
        if address.is_unspecified and scope is None and str(address.version) == family:
            raise RuntimeError('replacement Hysteria listener still needs this wildcard rule')
        addresses.add(address)
    if not ufw_record(installation, family, port, transport):
        return
    run_script('check-ufw-hooks.sh', UFW_STOCK_HOOKS_SOURCE, '/bin/sh', purpose='Check system UFW hooks')
    if not (managed_hysteria_sockets(port, addresses)
            or addresses == {None} and managed_hysteria_caddy_https(port)):
        raise RuntimeError('replacement Hysteria sockets could not be verified')
    ufw_remove_listener(component, installation, family, port=port, transport=transport,
                        check_consumers=True, ignore_socket=True, digest=digest, mode=mode)


def shoes_listener_inventory(installation):
    ufw_installation_owner('shoes', installation)
    flows = []
    for record in settings_ufw_records(installation).values():
        transport = record.get('transport', 'udp')
        protocol, destination = ufw_bind_scope(transport, record['family']) or (transport, None)
        if protocol not in ('tcp', 'udp') or record['phase'] != 'confirmed':
            raise RuntimeError('unexpected or unfinished Shoes listener rule')
        flow = dict(direction='incoming', family=int(record['family']), port=record['port'], transport=protocol)
        if destination:
            flow['destination'] = destination
        flows.append(flow)
    print('LAZGATE_SHOES_LISTENERS ' + json.dumps(flows), flush=True)


def managed_shoes_sockets(sockets):
    unit = 'shoes.service'
    expected = '/etc/systemd/system/' + unit
    if run('systemctl', 'show', '-p', 'FragmentPath', '--value', unit, purpose='Verify Shoes unit').strip() != expected:
        return False
    safe(expected, False)
    if run('systemctl', 'show', '-p', 'DropInPaths', '--value', unit, purpose='Check Shoes overrides').strip():
        return False
    pid = run('systemctl', 'show', '-p', 'MainPID', '--value', unit, purpose='Identify Shoes process').strip()
    if not re.fullmatch(r'[1-9][0-9]*', pid):
        return False
    binary = '/usr/local/bin/shoes'
    try:
        if os.readlink('/proc/' + pid + '/exe') != binary:
            return False
        argv = pathlib.Path('/proc', pid, 'cmdline').read_bytes().rstrip(b'\0').decode().split('\0')
        if argv != [binary, '--no-reload', '/etc/shoes/config.yaml']:
            return False
    except (FileNotFoundError, UnicodeError):
        return False
    return bool(sockets) and all(set(re.findall(r'pid=([0-9]+)', line)) == {pid} for line in sockets.splitlines())


def managed_settings_listener(component, port, transport, sockets):
    if component == 'shoes':
        return managed_shoes_sockets(sockets)
    if component == 'hysteria':
        return managed_hysteria_sockets(port, transport=transport)
    if component == 'masque':
        return managed_masque_listener(port, transport)
    if component != 'amnezia' or transport != 'udp':
        return False

    device, code = run('ip', '-j', '-d', 'link', 'show', 'dev', 'awg0', allowed=(0, 1), result=True, purpose='Check the awg0 interface type')
    if code:
        return False
    links = json.loads(device)
    if len(links) != 1 or links[0].get('linkinfo', {}).get('info_kind') != 'amneziawg':
        return False
    if run('awg', 'show', 'awg0', 'listen-port', purpose='Verify the awg0 listen port').strip() != str(port):
        return False
    # The kernel owns the AmneziaWG sockets. Accept at most one wildcard
    # socket per family, without a userspace owner.
    addresses = []
    for line in sockets.splitlines():
        fields = line.split()
        host = fields[3].rsplit(':', 1)[0].strip('[]') if len(fields) >= 5 else ''
        addresses.append(host)
        if 'users:' in line or host not in ('0.0.0.0', '::', '*'):
            return False
    return bool(addresses) and len(addresses) <= 2 and len(set(addresses)) == len(addresses)


def ufw_retire_switch_listener(component, installation, family, port, transport):
    if not ufw_record(installation, family, port, transport):
        return
    protocol, destination = ufw_bind_scope(transport, family) or (transport, None)
    if protocol not in ('tcp', 'udp'):
        raise RuntimeError('invalid UFW port switch scope')
    sockets = run('ss', '-H', '-lunp' if protocol == 'udp' else '-ltnp', 'sport = :' + str(port), purpose=f'Verify the socket owner - {port}').strip()
    if sockets and protocol == 'tcp' and port in (80, 443) and destination is None and managed_caddy_sockets(sockets):
        print('Retained UFW permission for shared Caddy', flush=True)
        return
    own = bool(sockets) and managed_settings_listener(component, port, protocol, sockets)
    if sockets and not own:
        raise RuntimeError('cannot confirm ownership of UFW %s/%d listener before switching ports' % (protocol, port))
    run_script('check-ufw-hooks.sh', UFW_STOCK_HOOKS_SOURCE, '/bin/sh', purpose='Check system UFW hooks')
    ufw_remove_listener(component, installation, family, port=port, transport=transport,
                        check_consumers=True, ignore_socket=own, retain_consumed=True, reason='VPN listener configuration changed')


def ufw_open_listener(component, installation, family, port, digest, transport='udp', mode='', web_scope=''):
    if web_scope == 'shared-caddy':
        if component != 'shoes' or port not in (80, 443) or transport != 'tcp':
            raise RuntimeError('invalid Shoes Caddy admission scope')
    elif web_scope not in ('', 'settings') and (component != 'hysteria' or web_scope not in ('shared-https', 'rebind')):
        raise RuntimeError('invalid Hysteria web admission scope')
    ufw_installation_owner(component, installation)
    record = ufw_record(installation, family, port, transport)
    if not record or record['phase'] == 'pending':
        run_script('check-ufw-hooks.sh', UFW_STOCK_HOOKS_SOURCE, '/bin/sh', purpose='Check system UFW hooks')
    if record:
        if record['phase'] == 'removing' and web_scope:
            # The rollback may need the port that an interrupted switch
            # was removing. Finish the recorded removal before replanning.
            ufw_remove_listener(component, installation, family, port=port, transport=transport,
                                digest=digest, mode=mode)
            raise RuntimeError('interrupted UFW port removal completed; recheck the rule plan')
        if record['port'] != port or record['phase'] == 'removing':
            raise RuntimeError('another UFW listener transaction must be completed first')
        if record['phase'] == 'confirmed':
            ufw_change_listener(record, 'verify', digest, mode)
            ufw_disarm_watchdog(component, record)
            return record['marker']
    else:
        if type(port) is not int or not 1 <= port <= 65535 or not re.fullmatch('[a-f0-9]{64}', digest):
            raise RuntimeError('invalid UFW listener plan')
        protocol, destination = ufw_bind_scope(transport, family) or (transport, None)
        if (web_scope not in ('', 'settings') and protocol != 'tcp'
                or web_scope == 'shared-https' and (port != 443 or destination is not None)):
            raise RuntimeError('invalid Hysteria web listener')
        shared_web = (protocol == 'tcp' and destination is None
                      and (web_scope in ('shared-https', 'shared-caddy') or managed_caddy_port(component, port)))
        route = ufw_route_scope(transport, family)
        if route and route[0] != {'amnezia': 'awg0', 'masque': 'masque0'}.get(component):
            raise RuntimeError('UFW route source does not belong to this component')
        consumer = '' if route else remaining_ufw_listener_consumer(component, port, protocol, shared_web=shared_web, installing=True)
        replace_hysteria = web_scope in ('rebind', 'shared-https')
        if consumer == 'active listener' and (
                replace_hysteria and managed_hysteria_sockets(port)
                or web_scope == 'rebind' and managed_hysteria_caddy_https(port)
                or component == 'masque' and managed_masque_listener(port, protocol)
                or web_scope == 'settings' and managed_settings_listener(
                    component, port, protocol,
                    run('ss', '-H', '-lunp' if protocol == 'udp' else '-ltnp', 'sport = :' + str(port), purpose=f'Verify the socket owner - {port}').strip())):
            consumer = remaining_ufw_listener_consumer(component, port, protocol, installing=True, ignore_socket=True)
        if consumer:
            raise RuntimeError('UFW %s/%d has another consumer: %s' % (transport, port, consumer))
        record = dict(installation=installation, family=family, port=port,
                      marker=str(uuid.uuid4()), phase='pending', transport=transport, watchdog_version=VERSION)
        settings_note_rule(component, record, 'append')
        save_ufw_record(record)
    settings_note_rule(component, record, 'append')
    ufw_arm_watchdog(component, record)
    action = 'verify' if record['phase'] == 'applied' else 'append'
    ufw_change_listener(record, action, digest, mode)
    record['phase'] = 'applied'
    save_ufw_record(record)
    return record['marker']


def ufw_confirm_listener(component, installation, family, marker, port=None, transport='udp'):
    ufw_installation_owner(component, installation)
    record = ufw_record(installation, family, port, transport)
    if not record or record['phase'] not in ('applied', 'confirmed'):
        raise RuntimeError('UFW listener transaction has not been applied')
    if record['marker'] != marker:
        raise RuntimeError('UFW confirmation belongs to an expired attempt')
    ufw_change_listener(record, 'verify')
    record['phase'] = 'confirmed'
    save_ufw_record(record)
    ufw_disarm_watchdog(component, record)


def ufw_remove_listener(component, installation, family, rollback_marker=None, port=None, check_consumers=False,
                        transport='udp', retain_consumed=False, ignore_socket=False, digest=None, mode='', reason='VPN listener no longer required'):
    record = ufw_record(installation, family, port, transport)
    if record is None:
        return
    if rollback_marker and record['marker'] != rollback_marker:
        return
    if rollback_marker and record['phase'] == 'confirmed':
        ufw_installation_owner(component, installation, cleaning=True)
        ufw_disarm_watchdog(component, record)
        return
    ufw_installation_owner(component, installation, cleaning=True)
    if check_consumers and not ufw_route_scope(transport, family):
        protocol, destination = ufw_bind_scope(transport, family) or (transport, None)
        shared_web = (protocol == 'tcp' and destination is None and record['port'] in (80, 443)
                      and not inventory_files([CADDY_SITES + '/*.caddy']))
        consumer = remaining_ufw_listener_consumer(component, record['port'], protocol, shared_web=shared_web,
                                                   destination=destination, ignore_socket=ignore_socket)
        if consumer and retain_consumed:
            print('Retained UFW permission for ' + consumer, flush=True)
            return
        if consumer:
            raise RuntimeError('UFW %s/%d still has a consumer: %s' % (transport, record['port'], consumer))
    path = ufw_owned_record_path(record)
    settings_note_rule(component, record, 'remove')
    record['phase'] = 'removing'
    save_ufw_record(record)
    if rollback_marker:
        reason = 'Unconfirmed firewall change rolled back'
    ufw_change_listener(record, 'remove', digest, mode, reason)
    ufw_disarm_watchdog(component, record)
    remove(path)


def managed_acme_fragment(component):
    if component not in ('hysteria', 'masque', 'shoes'):
        return False
    path = CADDY_SITES + '/' + component + '.caddy'
    if not present(path):
        return False
    safe(path, False)
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('unsafe managed HTTP-01 fragment: ' + path)
    text = pathlib.Path(path).read_text()
    return ('# LazGate route owner: ' + component in text.splitlines()
            and re.search(r'^http://[a-z0-9.-]+ \{$', text, re.M)
            and 'handle /.well-known/acme-challenge/* {' in text)


def managed_caddy_port(component, port):
    if port == 80:
        return managed_acme_fragment(component)
    if port != 443 or component not in ('hysteria', 'shoes'):
        return False
    path = CADDY_SITES + '/' + component + '.caddy'
    if not present(path):
        return False
    safe(path, False)
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('unsafe Hysteria Caddy fragment')
    text = pathlib.Path(path).read_text()
    return ('# LazGate route owner: ' + component in text.splitlines()
            and re.search(r'^https://[a-z0-9.-]+ \{$', text, re.M))



def managed_caddy_sockets(sockets):
    if not sockets:
        return True
    unit = 'lazgate-caddy.service'
    expected = '/etc/systemd/system/' + unit
    if run('systemctl', 'show', '-p', 'FragmentPath', '--value', unit, purpose=f'Verify service unit ownership - {unit}').strip() != expected:
        return False
    if run('systemctl', 'show', '-p', 'DropInPaths', '--value', unit, purpose=f'Check for service overrides - {unit}').strip():
        return False
    pid = run('systemctl', 'show', '-p', 'MainPID', '--value', unit, purpose=f'Identify the service process - {unit}').strip()
    if not re.fullmatch(r'[1-9][0-9]*', pid):
        return False
    try:
        if os.readlink('/proc/' + pid + '/exe') != '/opt/lazgate/bin/caddy':
            return False
    except FileNotFoundError:
        return False
    return all(re.findall(r'pid=([0-9]+)', line) == [pid] for line in sockets.splitlines())


def managed_hysteria_caddy_https(port):
    if port != 443 or not managed_caddy_port('hysteria', port):
        return False
    sockets = run('ss', '-H', '-ltnp', 'sport = :443', purpose='Verify the HTTPS port owner').strip()
    return bool(sockets) and managed_caddy_sockets(sockets)


def remaining_ufw_listener_consumer(component, port, transport, shared_web=False, installing=False, destination=None, ignore_socket=False, masque_checked=False):
    sockets = run('ss', '-H', '-lunp' if transport == 'udp' else '-ltnp', 'sport = :' + str(port), purpose=f'Verify the socket owner - {port}').strip()
    if sockets and destination:
        expected = ipaddress.ip_network(destination).network_address
        overlapping = []
        for line in sockets.splitlines():
            fields = line.split()
            try:
                host = fields[3].rsplit(':', 1)[0].strip('[]')
                address = ipaddress.ip_address(host)
                if address.is_unspecified or address == expected:
                    overlapping.append(line)
            except (IndexError, ValueError):
                overlapping.append(line)
        sockets = '\n'.join(overlapping)
    if sockets and not ignore_socket and not (shared_web and managed_caddy_sockets(sockets)):
        return 'active listener'
    shoes = '/etc/shoes/config.yaml'
    if component != 'shoes' and present(shoes):
        safe(shoes, False)
        # Offline Shoes can still own the port. Any ambiguous data retains
        # the firewall rule, including when a foreign installation lacks YAML.
        try:
            import yaml
            entries = yaml.safe_load(pathlib.Path(shoes).read_text())
            if not isinstance(entries, list):
                raise ValueError()
            listeners = []
            for entry in entries:
                if 'address' in entry:
                    if entry.get('transport') != 'quic' or entry['protocol']['type'] != 'hysteria2':
                        raise ValueError()
                    listeners.append(('udp', entry['address']))
                    web = entry['protocol'].get('masquerade')
                    if web is not None:
                        mode = web.get('mode', 'auto')
                        if mode == 'auto':
                            listeners.extend([('tcp', ':80'), ('tcp', ':443')])
                        elif mode == 'manual':
                            listeners.extend(('tcp', web[k]) for k in ('listen_http', 'listen_https') if web.get(k))
                        elif mode != 'http3':
                            raise ValueError()
                elif 'certificate_source' in entry and entry.get('type') == 'acme':
                    challenge = entry['challenge']
                    if challenge.get('type') == 'http01':
                        listeners.extend(('tcp', a) for a in challenge['listen'])
                elif not set(entry).intersection({'global_settings','client_group','rule_group','dns_group'}):
                    raise ValueError()
            if not listeners:
                raise ValueError()
            for proto, bind in listeners:
                if not isinstance(bind,str) or ':' not in bind or not bind.rsplit(':',1)[1].isdigit():
                    raise ValueError()
                if proto == transport and int(bind.rsplit(':', 1)[1]) == port:
                    return 'configured Shoes listener'
        except Exception:
            return 'cannot determine Shoes listener ownership'
    awg = '/etc/amnezia/amneziawg/awg0.conf'
    if component != 'amnezia' and transport == 'udp' and present(awg):
        safe(awg, False)
        text = pathlib.Path(awg).read_text()
        interface = re.search(r'^\s*\[Interface\]\s*$([\s\S]*?)(?=^\s*\[|\Z)', text, re.M)
        if not interface:
            raise RuntimeError('cannot confirm AmneziaWG listener consumers')
        values = re.findall(r'^\s*ListenPort\s*=\s*(\d+)\s*$', interface[1], re.M | re.I)
        if str(port) in values:
            return 'configured AmneziaWG listener'
    masque = '/etc/masque/masque.toml'
    if component != 'masque' and not masque_checked and present(masque):
        import tomllib
        safe(masque, False)
        listeners = tomllib.loads(pathlib.Path(masque).read_text())['listeners']
        for listener in listeners:
            if listener['transport'] == ('http3' if transport == 'udp' else 'http2') and int(listener['listen_addr'].rsplit(':', 1)[1]) == port:
                return 'configured MASQUE listener'
    hysteria = '/etc/hysteria/config.yaml'
    if component != 'hysteria' and transport == 'udp' and present(hysteria):
        safe(hysteria, False)
        text = pathlib.Path(hysteria).read_text()
        listeners = re.findall(r'^listen:[ \t]*(.+?)[ \t]*$', text, re.M)
        if len(listeners) != 1:
            return 'unrecognized Hysteria listener configuration'
        endpoint = listeners[0].strip().strip('"').strip("'")
        try:
            configured = int(endpoint.rsplit(':', 1)[1])
        except (IndexError, ValueError):
            return 'unrecognized Hysteria listener configuration'
        if configured == port:
            return 'configured Hysteria listener'
    if transport == 'tcp' and port == 80:
        # Cleanup removes the selected profile's renewal configuration first.
        # Retain this permission while any actual HTTP authenticator could
        # still use it, including a foreign Certbot lineage.
        for renewal in inventory_files(['/etc/letsencrypt/renewal/*.conf']):
            safe(renewal, False)
            values = pathlib.Path(renewal).read_text()
            if installing and re.fullmatch(r'lazgate-' + component + r'-[a-f0-9]{64}\.conf', os.path.basename(renewal)):
                continue
            authenticator = re.search(r'^authenticator[ \t]*=[ \t]*([^\s#]+)', values, re.M)
            if not authenticator or authenticator[1] in ('standalone', 'webroot', 'nginx', 'apache'):
                return 'remaining HTTP certificate renewal: ' + os.path.basename(renewal)
    state = registry()['components']
    for other, config in (('amnezia', awg), ('masque', masque), ('hysteria', hysteria), ('shoes', shoes)):
        if other != component and state.get(other, {}).get('phase') == 'installing' and not present(config):
            return 'incomplete ' + other + ' installation'
    return ''


def transfer_ufw_web_listener(component, installation, family, port):
    # The current component's renewal lineages have already been removed.
    # A remaining LazGate lineage and its verified installation, rather than
    # a cached consumer count, identify a neighbour that still owns HTTP-01.
    record = ufw_record(installation, family, port, 'tcp')
    if not record or record['phase'] != 'confirmed':
        return False
    components = registry()['components']
    for other in ('hysteria', 'masque', 'shoes'):
        if other == component:
            continue
        pattern = '/etc/letsencrypt/renewal/lazgate-' + other + '-*.conf'
        lineages = inventory_files([pattern]) if port == 80 and other != 'shoes' else []
        needs_http = False
        for path in lineages:
            safe(path, False)
            if not re.fullmatch(r'lazgate-' + other + r'-[a-f0-9]{64}\.conf', os.path.basename(path)):
                raise RuntimeError('unrecognized HTTP-01 consumer lineage')
            text = pathlib.Path(path).read_text()
            if re.search(r'^authenticator[ \t]*=[ \t]*standalone[ \t]*$', text, re.M):
                needs_http = True
        if not needs_http and not managed_caddy_port(other, port):
            continue
        other_installation = components.get(other, {}).get('installation_id')
        if not other_installation:
            raise RuntimeError('remaining web installation has unknown provenance')
        ufw_installation_owner(component, installation, cleaning=True)
        ufw_installation_owner(other, other_installation)
        ufw_change_listener(record, 'verify')
        ufw_disarm_watchdog(component, record)
        destination = dict(record, installation=other_installation)
        destination.pop('watchdog_version', None)
        existing = ufw_record(other_installation, family, port, 'tcp')
        if existing and existing != destination:
            raise RuntimeError('conflicting web listener ownership records')
        if not existing:
            save_ufw_record(destination)
        remove(ufw_owned_record_path(record))
        print('Transferred TCP/%d permission to %s' % (port, other), flush=True)
        return True
    return False


def ufw_route_record_from_name(directory, installation, name):
    route = re.fullmatch(re.escape(installation) + r'-([46])-1-route-[a-f0-9]{64}\.json', name)
    if not route:
        return None
    path = directory + '/' + name
    safe(path, False)
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600:
        raise RuntimeError('unsafe UFW route record')
    transport = json.loads(pathlib.Path(path).read_text())['transport']
    if ufw_record_path(installation, route[1], 1, transport) != path:
        raise RuntimeError('UFW route identity differs from its stored path')
    return ufw_record(installation, route[1], 1, transport)


def ufw_route_inventory(component, installation):
    ufw_installation_owner(component, installation)
    directory = ROOT + '/ufw'
    safe(directory)
    records = []
    if present(directory):
        for name in sorted(os.listdir(directory)):
            record = ufw_route_record_from_name(directory, installation, name)
            if record:
                records.append(dict(scope=record['transport'], phase=record['phase']))
    print(json.dumps(records, sort_keys=True), flush=True)



def verify_ufw_egress(retain):
    expected = {}
    for scope in retain:
        if not scope.startswith('route/'):
            raise RuntimeError('invalid route reconciliation scope')
        family = ipaddress.ip_network(scope.split('/', 3)[3]).version
        incoming, outgoing, _ = ufw_route_scope(scope, str(family))
        interfaces = expected.setdefault((family, incoming), set())
        if outgoing != 'lz-awg-out':
            interfaces.add(outgoing)
    for (family, incoming), links in expected.items():
        native = json.loads(run('ip', '-' + str(family), '-j', 'route', 'show', 'table', 'main', 'default', purpose=f'Find the default route - {family}'))
        current = set()
        for route in native:
            if route.get('dev'):
                current.add(route['dev'])
            current.update(hop['dev'] for hop in route.get('nexthops', ()) if hop.get('dev'))
        current.difference_update((incoming, 'lo', 'lz-awg-out'))
        if current != links:
            raise RuntimeError('VPN direct egress changed before retiring old UFW rules')



def ufw_retire_routes(component, installation, retain, egress=None):
    ufw_installation_owner(component, installation, cleaning=True)
    directory = ROOT + '/ufw'
    safe(directory)
    if not present(directory):
        return
    for name in sorted(os.listdir(directory)):
        record = ufw_route_record_from_name(directory, installation, name)
        if not record or record['transport'] in retain:
            continue
        if egress and ufw_route_scope(record['transport'], record['family'])[1] != egress:
            continue
        ufw_remove_listener(component, installation, record['family'], port=1, transport=record['transport'],
                            reason='Cascade participant disconnected' if egress == 'lz-awg-out' else 'VPN transit route no longer required by ' + component)


def transfer_ufw_to_caddy(component, installation, family, port):
    panel = CADDY_SITES + '/lazgate.caddy'
    if not present(panel):
        return False
    safe(panel, False)
    info = os.stat(panel)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('unsafe active panel Caddy fragment')
    caddy = registry()['components'].get('caddy', {})
    if caddy.get('origin') != 'lazgate' or caddy.get('phase') == 'cleaning':
        raise RuntimeError('remaining Caddy panel has unknown provenance')
    record = ufw_record(installation, family, port, 'tcp')
    if not record or record['phase'] != 'confirmed':
        return False
    ufw_installation_owner(component, installation, cleaning=True)
    ufw_change_listener(record, 'verify')
    ufw_disarm_watchdog(component, record)
    path = ROOT + '/ufw-caddy/' + family + ('-443' if port == 443 else '') + '.json'
    safe(path)
    content = (json.dumps(record, sort_keys=True) + '\n').encode()
    if present(path):
        if pathlib.Path(path).read_bytes() != content:
            raise RuntimeError('conflicting Caddy UFW ownership record')
    else:
        atomic(path, content)
    remove(ufw_owned_record_path(record))
    return True


def clean_caddy_ufw():
    directory = ROOT + '/ufw-caddy'
    safe(directory)
    if not present(directory):
        return
    private_directory(directory)
    for name in sorted(os.listdir(directory)):
        key = re.fullmatch(r'([46])(?:-(443))?\.json', name)
        if not key:
            raise RuntimeError('unrecognized Caddy UFW provenance entry')
        port = int(key[2] or 80)
        path = directory + '/' + name
        safe(path, False)
        info = os.stat(path)
        if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600:
            raise RuntimeError('unsafe Caddy UFW provenance record')
        record = json.loads(pathlib.Path(path).read_text())
        if record['family'] != name[0] or record['transport'] != 'tcp' or record['port'] != port or record['phase'] != 'confirmed' or str(uuid.UUID(record['marker'])) != record['marker']:
            raise RuntimeError('invalid Caddy UFW provenance record')
        consumer = remaining_ufw_listener_consumer('caddy', port, 'tcp')
        if consumer:
            raise RuntimeError('Caddy TCP/%d permission still has a consumer: %s' % (port, consumer))
        ufw_change_listener(record, 'remove', reason='Last managed Caddy listener removed')
        remove(path)
    os.rmdir(directory)



def clean_managed_ufw(component):
    if component not in PROFILES or not present(ROOT + '/ufw'):
        return
    record = registry()['components'].get(component, {})
    installation = record.get('installation_id')
    if not installation:
        raise RuntimeError('cannot confirm ownership of UFW resources')
    ufw_retire_routes(component, installation, ())
    directory = ROOT + '/ufw'
    safe(directory, False)
    files = sorted(os.listdir(directory))
    for name in files:
        if not name.startswith(installation + '-'):
            continue
        bound = re.fullmatch(re.escape(installation) + r'-([46])-([1-9][0-9]{0,4})-bind-[a-f0-9]{64}\.json', name)
        if bound:
            path = directory + '/' + name
            safe(path, False)
            info = os.stat(path)
            if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600:
                raise RuntimeError('unsafe bound listener record')
            transport = json.loads(pathlib.Path(path).read_text())['transport']
            port = int(bound[2])
            if not ufw_bind_scope(transport, bound[1]) or ufw_record_path(installation, bound[1], port, transport) != path:
                raise RuntimeError('bound listener record does not match its stored path')
            ufw_remove_listener(component, installation, bound[1], port=port, transport=transport, check_consumers=True)
            continue
        match = re.fullmatch(re.escape(installation) + r'-([46])(?:-([1-9][0-9]{0,4})(-tcp)?)?\.json', name)
        if not match:
            raise RuntimeError('unrecognized UFW ownership record for installation')
        family, port, tcp = match.groups()
        if tcp and port in ('80', '443') and transfer_ufw_web_listener(component, installation, family, int(port)):
            continue
        if tcp and port in ('80', '443') and transfer_ufw_to_caddy(component, installation, family, int(port)):
            continue
        ufw_remove_listener(component, installation, family, port=int(port) if port else None, check_consumers=True, transport='tcp' if tcp else 'udp')


def clean_amnezia_ufw_nat():
    marker = '/etc/lazgate-amnezia-ufw'
    if not present(marker):
        return
    safe(marker, False)
    info = os.stat(marker)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o644 or info.st_size:
        raise RuntimeError('unrecognized AmneziaWG UFW marker')
    config = PROFILES['amnezia'][2]
    safe(config, False)
    contents = pathlib.Path(config).read_text()
    interface = re.search(r'^\s*\[Interface\]\s*$([\s\S]*?)(?=^\s*\[|\Z)', contents, re.M)
    if not interface:
        raise RuntimeError('cannot confirm AmneziaWG NAT source')
    addresses = re.findall(r'^\s*Address\s*=\s*(.+?)\s*$', interface[1], re.M)
    for item in addresses:
        for address in item.split(','):
            network = ipaddress.ip_network(address.strip(), strict=False)
            tool = 'ip6tables' if network.version == 6 else 'iptables'
            rule = ['POSTROUTING', '-s', str(network), '!', '-o', 'awg0', '-m', 'comment',
                    '--comment', 'lazgate-awg', '-j', 'MASQUERADE']
            dump = run(tool, '-w', '5', '-t', 'nat', '-S', 'POSTROUTING', purpose='Find the NAT rule for awg0')
            import shlex
            matches = [line for line in dump.splitlines() if shlex.split(line) == ['-A', *rule]]
            if len(matches) > 1:
                raise RuntimeError('multiple matching AmneziaWG NAT rules; ownership is uncertain')
            if matches:
                run(tool, '-w', '5', '-t', 'nat', '-D', *rule, purpose='Remove the NAT rule for awg0')
    remove(marker)



def clean_linux_settings(agent):
    folder = '/var/lib/lazgate/network/'
    plan = folder + 'active.json'
    if present(folder + 'pending.json'):
        raise RuntimeError('Network change pending')
    if not present(plan):
        return
    safe(plan, False)
    marker = '/var/lib/lazgate-provisioning/owners/' + agent
    safe(marker, False)
    if json.loads(pathlib.Path(plan).read_bytes()).get('owner') != pathlib.Path(marker).read_text().strip():
        print('Preserved network settings owned by another installation')
        return
    unit = '/etc/systemd/system/lazgate-network.service'
    paths = [unit, '/etc/sysctl.d/90-lazgate-network.conf', folder + 'network.py']
    for path in paths:
        if present(path):
            safe(path, False)
            if not pathlib.Path(path).read_bytes().startswith(b'# Managed by LazGate network settings\n'):
                raise RuntimeError('Preserved unrecognized network file')
    if present(unit):
        run('systemctl', 'disable', 'lazgate-network.service', purpose='Disable persistent network settings')
    for path in paths:
        remove(path)
    run('systemctl', 'daemon-reload', purpose='Reload unit files')
    remove(plan)
    print('Current network settings remain until reboot')


def protocol_resources(component):
    service, agent, config, binaries, data, user = PROFILES[component]
    errors = []
    path = settings_state_path(component)
    safe(path)
    if present(path):
        state = settings_load(component)
        settings_transaction(component, 'rollback', state['installation'], state['operation'])
        remove(path)
        parent = os.path.dirname(path)
        if not os.listdir(parent):
            os.rmdir(parent)
    if component == 'shoes':
        clean_linux_settings(agent)
    # Stop first. On a stop failure, do not delete live service resources.
    stop(service + '.service')
    stop(agent + '.service')
    detach_local(component)
    actions = [lambda: clean_web(component), lambda: clean_certificate(component)]
    if component == 'masque':
        actions.append(clean_masque_network)
    if component == 'amnezia':
        interfaces = run('ip', '-j', 'link', 'show', purpose='Check whether awg0 remains after tunnel removal')
        if any(link['ifname'] == 'awg0' for link in json.loads(interfaces)):
            run('awg-quick', 'down', '/etc/amnezia/amneziawg/awg0.conf', purpose='Disconnect tunnel awg0')
        actions.append(clean_amnezia_ufw_nat)
        actions.append(lambda: remove('/etc/sysctl.d/98-lazgate-awg-forwarding.conf'))
        actions.append(lambda: remove('/etc/sysctl.d/98-lazgate-awg-ipv6-ra.conf'))
    for action in actions:
        try:
            action()
        except Exception as error:
            errors.append(str(error))
    # Preserve configuration required to retry a failed dependent cleanup.
    if errors:
        raise RuntimeError('; '.join(errors))
    clean_managed_ufw(component)
    paths = [config, '/etc/' + agent, '/var/lib/' + agent, '/var/cache/' + agent,
             '/var/log/' + agent, '/usr/local/bin/' + agent,
             '/etc/systemd/system/' + agent + '.service'] + binaries + data
    if component == 'amnezia':
        # Snapshot installation owns this restore hook, not the whole drop-in directory.
        paths.append('/etc/systemd/system/awg-quick@awg0.service.d/lazgate.conf')
    else:
        paths.append('/etc/systemd/system/' + service + '.service')
    for path in paths:
        try:
            remove(path)
        except Exception as error:
            errors.append(str(error))
    run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')
    if not errors and user and registry()['components'][component].get('accounts', {}).get(user) == 'lazgate':
        try:
            clean_account(user, '/var/lib/' + user)
        except Exception as error:
            errors.append(str(error))
    if errors:
        raise RuntimeError('; '.join(errors))


def invoke_saved(component, action):
    r = registry()
    item = r['components'].get(component)
    if not item or not item['versions']:
        raise RuntimeError('no saved procedure for ' + component)
    for version in sorted(item['versions'], key=version_key, reverse=True):
        path = procedure_path(component, version)
        safe(path, False)
        s = os.stat(path)
        if s.st_uid != 0 or stat.S_IMODE(s.st_mode) != 0o700:
            raise RuntimeError('unsafe saved procedure')
        if hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest() != item['versions'][version]:
            raise RuntimeError('saved procedure checksum mismatch')
        run('/bin/sh', path, action, purpose='Run the saved component removal procedure')


def installation_marker(component):
    marker = OWNERS + '/lazgate-' + component + '-agent'
    if component == 'amnezia' and not present(marker):
        marker = '/var/lib/lazgate-amnezia-agent/provision/owner'
    return marker


def ownership(component, installation):
    import uuid
    if str(uuid.UUID(installation)) != installation:
        raise RuntimeError('invalid installation identity')
    marker = installation_marker(component)
    safe(marker, False)
    s = os.stat(marker)
    if s.st_uid != 0 or s.st_mode & 0o022 or pathlib.Path(marker).read_text().strip() != installation:
        raise RuntimeError('installation ownership does not match')
    return marker


def bootstrap_owner(component, item, installation):
    marker = installation_marker(component)
    if present(marker):
        ownership(component, installation)
        return
    # The registry is root-owned provenance, not a claim inferred from a name.
    # Never overwrite a present marker or backfill legacy unbound intent.
    if item['origin'] != 'lazgate' or item['phase'] != 'installing' or item.get('installation_id') != installation:
        raise RuntimeError('missing owner marker without matching bootstrap intent')
    atomic(OWNERS + '/lazgate-' + component + '-agent', (installation + '\n').encode())


def recover_update_preparations():
    """Called under the host lock; unpublished intents cannot have run commands."""
    work = ROOT + '/updates'
    safe(work)
    if not os.path.isdir(work):
        return
    for name in os.listdir(work):
        staging = name.startswith('.preparing-')
        identity = name[len('.preparing-'):] if staging else name
        if str(uuid.UUID(identity)) != identity:
            raise RuntimeError('unknown update preparation')
        directory = work + '/' + name
        safe(directory, False)
        state = directory + '/state.json'
        safe(state)
        if not staging and os.path.exists(state):
            continue
        # Legacy launch could leave only plan.json. Never discard an executor,
        # assets or unknown files when execution cannot safely be ruled out.
        paths = []
        for entry in os.listdir(directory):
            path = directory + '/' + entry
            safe(path, False)
            if entry not in ('plan.json','state.json') and not entry.startswith('.pending-'):
                raise RuntimeError('incomplete update has execution evidence; inspect host')
            if not stat.S_ISREG(os.lstat(path).st_mode):
                raise RuntimeError('unsafe update preparation resource')
            paths.append(path)
        blocker = ROOT + '/update-block.json'
        safe(blocker)
        if not staging and os.path.exists(blocker) and json.loads(pathlib.Path(blocker).read_text()).get('operation_id') == identity:
            os.unlink(blocker)
            root_fd = os.open(ROOT, os.O_RDONLY | os.O_DIRECTORY)
            try:
                os.fsync(root_fd)
            finally:
                os.close(root_fd)
        for path in paths:
            os.unlink(path)
        os.rmdir(directory)
    fd = os.open(work, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def recover_update_pruning():
    """Repair the unlink/registry-commit boundary using durable prune intent."""
    work = ROOT + '/updates'
    safe(work)
    if not os.path.isdir(work):
        return
    r = registry()
    changed = False
    for identity in os.listdir(work):
        if str(uuid.UUID(identity)) != identity:
            raise RuntimeError('unknown update receipt')
        directory = work + '/' + identity
        safe(directory + '/state.json', False)
        state = json.loads(pathlib.Path(directory + '/state.json').read_text())
        if not state.get('prune'):
            continue
        safe(directory + '/plan.json', False)
        plan = json.loads(pathlib.Path(directory + '/plan.json').read_text())
        for component in plan['components']:
            procedure = component['target'].get('uninstaller')
            owner = update_owner(component['installed']['component'])
            record = r['components'].get(owner)
            if not procedure or not record:
                continue
            retained = procedure['version']
            for version, expected in state['prune'].get(owner, {}).items():
                version_key(version)
                if version == retained:
                    raise RuntimeError('cannot prune retained procedure')
                path = procedure_path(owner, version)
                safe(path)
                if os.path.exists(path) or version not in record['versions']:
                    continue
                if record['versions'][version] != expected:
                    raise RuntimeError('pruned procedure registry checksum mismatch')
                retained_path = procedure_path(owner, retained)
                safe(retained_path, False)
                if record['versions'].get(retained) != procedure['artifact']['sha256'] or hashlib.sha256(pathlib.Path(retained_path).read_bytes()).hexdigest() != procedure['artifact']['sha256']:
                    raise RuntimeError('retained procedure checksum mismatch')
                fd = os.open(os.path.dirname(path), os.O_RDONLY | os.O_DIRECTORY)
                try:
                    os.fsync(fd)
                finally:
                    os.close(fd)
                del record['versions'][version]
                changed = True
    if changed:
        save(r)


def update_components(component):
    if component == 'hysteria':
        return {'hysteria-agent','hysteria-cascade'}
    return {component + '-agent' if component in PROFILES else component}


def update_owner(component):
    if component == 'hysteria-cascade':
        return 'hysteria'
    return component[:-6] if component.endswith('-agent') else component


def update_cleanup_guard(component):
    """Keep active/unobserved receipts; completed update data is not a consumer."""
    recover_update_preparations()
    work = ROOT + '/updates'
    safe(work)
    if not os.path.isdir(work):
        return
    migration_components = update_components(component)
    for name in os.listdir(work):
        if str(uuid.UUID(name)) != name:
            raise RuntimeError('unknown update state; cleanup refused')
        directory = work + '/' + name
        safe(directory + '/plan.json', False)
        plan = json.loads(pathlib.Path(directory + '/plan.json').read_text())
        affected = {c['installed']['component'] for c in plan['components']}
        if not migration_components.intersection(affected):
            continue
        safe(directory + '/state.json', False)
        state = json.loads(pathlib.Path(directory + '/state.json').read_text())
        if state['state'] in ('prepared', 'resuming', 'running', 'awaiting_confirmation') or not (state.get('acknowledged') or state.get('observed')):
            raise RuntimeError('active or unacknowledged update prevents cleanup')
    recover_update_pruning()


def clean_update_data(component):
    update_cleanup_guard(component)
    migration_components = update_components(component)
    for migration_component in migration_components:
        remove(ROOT + '/migrations/' + migration_component)
        remove(ROOT + '/release-baselines/' + migration_component + '.json')
    work = ROOT + '/updates'
    safe(work)
    if not os.path.isdir(work):
        return
    for name in os.listdir(work):
        directory = work + '/' + name
        plan = json.loads(pathlib.Path(directory + '/plan.json').read_text())
        affected = {c['installed']['component'] for c in plan['components']}
        if not migration_components.intersection(affected):
            continue
        # Keep the shared receipt until every affected managed component is gone.
        remaining = registry()['components']
        if any(update_owner(c) in remaining or (c == 'lazgate' and os.path.exists('/opt/lazgate/bin/laz')) for c in affected):
            continue
        # Keep the receipt until its blocker is removed: a retry still needs
        # the plan to establish that no affected consumer remains.
        blocker = ROOT + '/update-block.json'
        safe(blocker)
        if os.path.exists(blocker) and json.loads(pathlib.Path(blocker).read_text())['operation_id'] == name:
            remove(blocker)
        remove(directory)
    if not os.listdir(work):
        remove(work)


def start_cleanup_stage(name):
    record = dict(name=name, id=str(uuid.uuid4()), started=int(datetime.now(timezone.utc).timestamp() * 1000))
    print('LAZGATE_CLEANUP_STAGE_BEGIN ' + json.dumps(record), flush=True)
    return record


@contextlib.contextmanager
def cleanup_stage(name, receipt=None):
    record = start_cleanup_stage(name)
    try:
        yield
        record['finished'] = max(record['started'], int(datetime.now(timezone.utc).timestamp() * 1000))
        if receipt:
            atomic(receipt + '/' + name + '.done', json.dumps(record).encode())
    except Exception as error:
        print('LAZGATE_CLEANUP_STAGE_ERROR ' + json.dumps(str(error)), flush=True)
        raise
    print('LAZGATE_CLEANUP_STAGE_DONE ' + str(record['finished']), flush=True)


def cleanup_checkpoints(receipt):
    for name in ('resources', 'shared', 'account'):
        path = receipt + '/' + name + '.done'
        if present(path):
            safe(path, False)
            record = json.loads(pathlib.Path(path).read_bytes())
            if record['name'] != name:
                raise RuntimeError('invalid cleanup stage checkpoint')
            yield record


def cleanup(component, installation, receipt=None):
    update_cleanup_guard(component)
    if component not in PROFILES:
        raise RuntimeError('select a VPN installation for host cleanup')
    private_directory(ROOT)
    r = registry()
    item = r['components'].get(component)
    replacement = os.environ.get('LAZGATE_REINSTALL_NEXT')
    intent = ROOT + '/reinstall/' + installation + '.json'
    cleanup_lineage = json.loads(os.environ.get('LAZGATE_CLEANUP_LINEAGE', '[]'))
    if cleanup_lineage:
        if replacement:
            raise RuntimeError('conflicting cleanup modes')
        owners = {str(uuid.UUID(v['operation_id'])): str(uuid.UUID(v['replacement_id'])) for v in cleanup_lineage}
        permitted = {installation, *owners.values()}
        marker = installation_marker(component)
        safe(marker)
        actual = item.get('installation_id') if item else (pathlib.Path(marker).read_text().strip() if present(marker) else installation)
        if actual not in permitted:
            raise RuntimeError('another installation replaced the requested cleanup')
        if present(intent):
            safe(intent, False)
            saved = json.loads(pathlib.Path(intent).read_text())
            if (saved.get('component') != component or saved.get('requested', saved.get('previous')) != installation
                    or owners.get(saved.get('operation_id')) != saved.get('next')
                    or saved.get('previous') not in permitted):
                raise RuntimeError('cleanup reinstallation lineage differs')
            # Repair only a proven registry/owner commit boundary.
            if actual == saved['next'] and present(marker) and pathlib.Path(marker).read_text().strip() == saved['previous']:
                ownership(component, saved['previous'])
                atomic(marker, (actual + '\n').encode())
        installation = actual
    if replacement:
        replacement = str(uuid.UUID(replacement))
        private_directory(ROOT + '/reinstall')
        prior_operation = os.environ.get('LAZGATE_REINSTALL_PRIOR_OPERATION')
        if prior_operation and present(intent):
            safe(intent, False)
            saved = json.loads(pathlib.Path(intent).read_text())
            prior_id = str(uuid.UUID(os.environ['LAZGATE_REINSTALL_PRIOR_ID']))
            lineage = json.loads(os.environ.get('LAZGATE_REINSTALL_ANCESTORS', '[]')) or []
            if saved.get('operation_id') != prior_operation:
                for owner in lineage:
                    if saved.get('operation_id') == str(uuid.UUID(owner['operation_id'])):
                        prior_operation = owner['operation_id']
                        prior_id = str(uuid.UUID(owner['replacement_id']))
                        break
            if saved.get('operation_id') == prior_operation:
                if saved.get('component') != component or saved.get('requested', saved.get('previous')) != installation or saved.get('next') != prior_id:
                    raise RuntimeError('previous reinstallation intent differs')
                actual = item.get('installation_id') if item else installation
                if actual not in (saved['previous'], prior_id):
                    raise RuntimeError('another installation replaced the requested cleanup')
                marker = installation_marker(component)
                if actual == prior_id and present(marker) and pathlib.Path(marker).read_text().strip() == saved['previous']:
                    ownership(component, saved['previous'])
                    atomic(marker, (actual + '\n').encode())
                saved = dict(component=component, previous=actual, next=replacement,
                             operation_id=os.environ['LAZGATE_OPERATION_ID'], requested=installation)
                atomic(intent, json.dumps(saved).encode())
            if saved.get('requested') == installation and saved.get('operation_id') == os.environ['LAZGATE_OPERATION_ID'] and saved.get('next') == replacement:
                installation = saved['previous']
        permitted_replacements = [os.environ.get('LAZGATE_REINSTALL_PRIOR_ID')]
        if prior_operation:
            permitted_replacements += [str(uuid.UUID(owner['replacement_id'])) for owner in (json.loads(os.environ.get('LAZGATE_REINSTALL_ANCESTORS', '[]')) or [])]
        if prior_operation and not present(intent) and item and item.get('installation_id') in permitted_replacements:
            atomic(intent, json.dumps(dict(component=component, previous=item['installation_id'], next=replacement,
                   operation_id=os.environ['LAZGATE_OPERATION_ID'], requested=installation)).encode())
            installation = item['installation_id']
        expected = {'component': component, 'previous': installation, 'next': replacement, 'operation_id': os.environ['LAZGATE_OPERATION_ID']}
        if prior_operation and present(intent):
            saved = json.loads(pathlib.Path(intent).read_text())
            if 'requested' in saved:
                expected['requested'] = saved['requested']
        if present(intent):
            safe(intent, False)
            if json.loads(pathlib.Path(intent).read_text()) != expected:
                raise RuntimeError('different reinstallation owns retained access')
            if item and item.get('installation_id') == replacement:
                with cleanup_stage('account', receipt):
                    current_owner = pathlib.Path(installation_marker(component)).read_text().strip()
                    if current_owner == installation:
                        ownership(component, installation)
                        atomic(installation_marker(component), (replacement + '\n').encode())
                    ownership(component, replacement)
                return r  # Cleanup completed; never delete the replacement on replay.
        else:
            atomic(intent, json.dumps(expected).encode())
    if item is None:
        import pwd
        try:
            pwd.getpwnam(PROFILES[component][1])
            account_present = True
        except KeyError:
            account_present = False
        if not exists_before(component) and not account_present:
            # A crash after registry commit can leave an owner and procedure.
            # Validate any surviving owner before doing further cleanup.
            marker = installation_marker(component)
            if present(marker):
                ownership(component, installation)
            if not receipt or not present(receipt + '/resources.done'):
                with cleanup_stage('resources', receipt):
                    print('Already absent: selected installation', flush=True)
            if not receipt or not present(receipt + '/shared.done'):
                with cleanup_stage('shared', receipt):
                    errors = []
                    clean_shared(r, errors)
                    if errors:
                        raise RuntimeError('; '.join(errors))
            with cleanup_stage('account', receipt):
                clean_update_data(component)
                remove(marker)
                remove(ROOT + '/uninstallers/' + component)
                if cleanup_lineage:
                    remove(intent)
            return r
        raise RuntimeError('installation has not been explicitly adopted')
    if item.get('installation_id', installation) != installation:
        raise RuntimeError('installation provenance does not match')
    bootstrap_owner(component, item, installation)
    marker = ownership(component, installation)
    canonical = OWNERS + '/lazgate-' + component + '-agent'
    if marker != canonical:
        atomic(canonical, (installation + '\n').encode())
        marker = canonical
    if item['origin'] != 'lazgate':
        raise RuntimeError('installation has not been explicitly adopted')
    item['phase'] = 'cleaning'
    save(r)
    # The receipt is bound to the operation, component and installation in main.
    if not receipt or not present(receipt + '/resources.done'):
        with cleanup_stage('resources', receipt):
            invoke_saved(component, 'resources')
    if not receipt or not present(receipt + '/shared.done'):
        with cleanup_stage('shared', receipt):
            errors = []
            if any(c != component and c in PROFILES and v['phase'] == 'installing' for c, v in r['components'].items()):
                print('Preserved shared dependencies: another installation is incomplete', flush=True)
            else:
                clean_shared(r, errors)
            if errors:
                raise RuntimeError('; '.join(errors))
    with cleanup_stage('account', receipt):
        agent = PROFILES[component][1]
        # The current root process is independent of the stopped agent. SSH channel
        # remains authenticated, and its exit status is required by the caller.
        if item.get('accounts', {}).get(agent) != 'lazgate':
            raise RuntimeError('management account provenance is unknown; access retained')
        if replacement:
            # Preserve the proven account, authorized key and sudoers. Persist the
            # new ownership while holding the same host lock before acknowledging.
            clean_update_data(component)
            item['installation_id'] = replacement
            item['phase'] = 'installing'
            save(r)
            atomic(marker, (replacement + '\n').encode())
            return r
        # Fail on unknown operation data before destroying the only management access.
        if not any(c != component and c in PROFILES and v['origin'] != 'external' for c, v in r['components'].items()):
            provisioning_cleanup_units(os.path.basename(marker))
            for remaining in COMPONENTS:
                update_cleanup_guard(remaining)
        clean_account(agent, '/home/' + agent, management=True, receipt=receipt)
        remove('/etc/sudoers.d/' + agent)
        # Commit absence durably before discarding the proof needed by retries.
        del r['components'][component]
        save(r)
        clean_update_data(component)
        remove(marker)
        remove(ROOT + '/uninstallers/' + component)
        if cleanup_lineage:
            remove(intent)
        return r


def remove_installation_operation_markers(component):
    directory = ROOT + '/operations'
    if not os.path.exists(directory):
        return
    safe(directory, False)
    prefix = {'hysteria': 'hysteria2', 'amnezia': 'amneziawg', 'masque': 'masque', 'shoes': 'shoes'}.get(component)
    if prefix is None:
        return
    # Called only after ownership-checked removal of this component. Preserve
    # neighbouring components and host-level update operation receipts.
    current = os.environ.get('LAZGATE_OPERATION_KIND') if os.environ.get('LAZGATE_OPERATION_ID') else None
    for name in os.listdir(directory):
        if name.startswith(prefix + '.') and name != current:
            remove(directory + '/' + name)
    fd = os.open(directory, os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def finish_cleanup_operation_marker():
    identity = os.environ.get('LAZGATE_OPERATION_ID')
    if not identity or os.environ.get('LAZGATE_REINSTALL_NEXT'):
        return  # Standalone/manual versioned cleanup has no journal operation.
    import base64
    import types
    marker = types.ModuleType('operation_marker')
    exec(base64.b64decode(os.environ['LAZGATE_OPERATION_MARKER_SOURCE']), marker.__dict__)
    kind = os.environ['LAZGATE_OPERATION_KIND']
    if kind not in ('vpn.cleanup', 'hysteria2.uninstall'):
        raise RuntimeError('invalid cleanup operation kind')
    marker.marker('finish', kind, identity)


def check_finished_firewall(directory, operation):
    safe(directory, False)
    receipt = pathlib.Path(directory, 'ufw.json')
    safe(str(receipt), False)
    if not receipt.is_file() or receipt.stat().st_uid or receipt.stat().st_mode & 0o022:
        raise RuntimeError('untrusted firewall receipt; catalogue retained')
    state = json.loads(receipt.read_text())
    if state.get('operation') != operation or state.get('phase') not in ('confirmed', 'rolled_back'):
        raise RuntimeError('unfinished firewall recovery; catalogue retained')
    files = {'plan.json', 'worker.py', 'ufw_transaction.py', 'lifecycle.py', 'ufw.json', 'ufw-package.json'}
    for child in pathlib.Path(directory).iterdir():
        safe(str(child), False)
        if child.name in files and child.is_file():
            continue
        if child.name == '__pycache__' and child.is_dir():
            for cache in child.iterdir():
                safe(str(cache), False)
                if not cache.is_file() or not re.fullmatch(r'(?:ufw_transaction|lifecycle)\.cpython-[0-9]+(?:\.opt-[0-9]+)?\.pyc',cache.name):
                    raise RuntimeError('unrecognized firewall cache; catalogue retained')
            continue
        raise RuntimeError('remaining firewall recovery files; catalogue retained')


def provisioning_cleanup_units(ignored_owner=None):
    work = PROVISIONING_ROOT
    units = []
    if present(work):
        safe(work)
        owners = work + '/owners'
        if present(owners) and set(os.listdir(owners)) - ({'lock'} | ({ignored_owner} if ignored_owner else set())):
            raise RuntimeError('unclaimed installation owner remains; catalogue retained')
        known = {'owners', 'execution.lock', 'package-recovery', 'amnezia-install-active'}
        for name in os.listdir(work):
            if name in known:
                continue
            if not re.fullmatch('[a-f0-9-]{36}', name):
                raise RuntimeError('unrecognized provisioning state; catalogue retained')
            directory = work + '/' + name
            safe(directory)
            if not os.path.isdir(directory):
                raise RuntimeError('invalid operation directory')
            if present(directory + '/firewall'):
                check_finished_firewall(directory + '/firewall', name)
            if present(directory + '/done') or present(directory + '/cancelled'):
                units.append('lazgate-upgrade-' + name + '.service')
                continue
            for child in os.listdir(directory):
                if child == 'artifacts':
                    artifacts = directory + '/artifacts'
                    safe(artifacts, False)
                    if not os.path.isdir(artifacts) or set(os.listdir(artifacts)) - {'amnezia'}:
                        raise RuntimeError('unrecognized build artifacts; catalogue retained')
                    for entry in os.listdir(artifacts):
                        safe(artifacts + '/' + entry, False)
                        if not os.path.isdir(artifacts + '/' + entry):
                            raise RuntimeError('invalid build artifact directory')
                    continue
                if child in ('stages', 'work', 'cancel-request', 'firewall'):
                    continue
                if re.fullmatch('certificate-[a-f0-9]{64}', child):
                    units.append('lazgate-' + child.split('-')[0] + '-' + name + '-' + child.split('-')[1] + '.service')
                    continue
                raise RuntimeError('unfinished or unrecognized legacy operation; catalogue retained')
        for path in glob.glob(work + '/*/stages/*'):
            if not os.path.isdir(path):
                continue
            operation, stage = path.split('/')[-3], os.path.basename(path)
            if stage.endswith('.next'):
                stage = stage[:-5]
            if not re.fullmatch('[a-z][a-z0-9_-]{0,47}', stage):
                raise RuntimeError('invalid stage identity')
            units.append('lazgate-stage-' + operation + '-' + stage + '.service')
    return units


def final_cleanup(r, retain_operation=False):
    current = os.environ.get('LAZGATE_OPERATION_KIND') if retain_operation else None
    if os.path.isdir(ROOT + '/operations') and any(name != current and not re.fullmatch(r'[a-z][a-z0-9]*(?:\.[a-z][a-z0-9_]*)+_finished_[0-9]+', name) for name in os.listdir(ROOT + '/operations')):
        print('Preserved catalogue: operation markers remain', flush=True)
        return
    if os.path.isdir(ROOT + '/reinstall') and os.listdir(ROOT + '/reinstall'):
        print('Preserved catalogue: reinstallation retains access', flush=True)
        return
    for component in COMPONENTS:
        update_cleanup_guard(component)
    if os.path.isdir(ROOT + '/updates') and os.listdir(ROOT + '/updates'):
        print('Preserved catalogue: update receipts remain', flush=True)
        return
    if present(ROOT + '/ufw'):
        safe(ROOT + '/ufw', False)
        if os.listdir(ROOT + '/ufw'):
            print('Preserved catalogue: unresolved UFW ownership records remain', flush=True)
            return
    # External provenance alone does not retain LazGate's private catalogue.
    for item in r['components'].values():
        if item['origin'] != 'external':
            print('Preserved catalogue: remaining managed component', flush=True)
            return
    for component in PROFILES:
        if exists_before(component):
            print('Preserved catalogue: remaining installation', flush=True)
            return
    # With no remaining installation, stopped stage/certificate jobs are no
    # longer needed. Active jobs and unfinished OS upgrades remain consumers.
    active = run('systemctl', 'list-units', '--all', '--no-legend', '--plain', 'lazgate-stage-*', 'lazgate-certificate-*', 'lazgate-upgrade-*', purpose='Check for active provisioning and update jobs')
    if any(re.search(r'\b(activating|active|deactivating)\b', line) for line in active.splitlines()):
        print('Preserved catalogue: a provisioning operation is still active', flush=True)
        return
    host = '/var/lib/lazgate-host'
    if present(host):
        safe(host)
        if set(os.listdir(host)) - {'identity.lock', 'host-id'}:
            print('Preserved catalogue: unrecognized host metadata', flush=True)
            return
        remove(host)
    work = PROVISIONING_ROOT
    units = provisioning_cleanup_units()
    if present(work):
        for unit in units:
            stop(unit)
            remove('/etc/systemd/system/' + unit)
        remove(work)
        run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')
    if not retain_operation:
        remove(ROOT)
    return True

def adopt(component, installation):
    r = registry()
    if component == 'caddy':
        marker = '/opt/lazgate/.lazgate-installation'
        unit = '/etc/systemd/system/lazgate-caddy.service'
        for path in (marker, unit, '/opt/lazgate/bin/caddy'):
            safe(path, False)
            if os.stat(path).st_uid != 0 or os.stat(path).st_mode & 0o022:
                raise RuntimeError('untrusted legacy Caddy resource')
        if pathlib.Path(marker).read_text().strip() != 'native-v1':
            raise RuntimeError('unknown legacy installer marker')
        text = pathlib.Path(unit).read_text().splitlines()
        for expected in ('User=lazgate-caddy',
                'ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile',
                'ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile'):
            if expected not in text:
                raise RuntimeError('legacy Caddy unit is not recognized')
    elif component in PROFILES:
        ownership(component, installation)
        agent = PROFILES[component][1]
        config = '/etc/' + agent + '/config.yaml'
        safe(config, False)
        if os.stat(config).st_mode & 0o077:
            raise RuntimeError('untrusted legacy agent configuration')
        text = pathlib.Path(config).read_text()
        if not re.search(r'^installation_id: ["\']?' + re.escape(installation) + r'["\']?\s*$', text, re.M):
            raise RuntimeError('legacy agent identity does not match installation')
        unit = '/etc/systemd/system/' + agent + '.service'
        safe(unit, False)
        if 'ExecStart=/usr/local/bin/' + agent + ' --config /etc/' + agent + '/config.yaml' not in pathlib.Path(unit).read_text().splitlines():
            raise RuntimeError('legacy agent unit is not recognized')
        r['components'][component]['accounts'][agent] = 'lazgate'
    else:
        raise RuntimeError('no sufficient legacy ownership evidence for shared component')
    r['components'][component]['origin'] = 'lazgate'
    r['components'][component]['phase'] = 'installed'
    save(r)
    print('Explicitly adopted: ' + component, flush=True)


def receipt_units(receipt):
    unit = 'lazgate-cleanup-receipt-' + os.path.basename(receipt)
    directory = receipt + '/units'
    service = ('[Unit]\nDescription=Deliver saved LazGate cleanup result\n'
               '[Service]\nType=oneshot\nEnvironment=RUNTIME_DIRECTORY=' + receipt + '\n'
               'Environment=LAZGATE_RECEIPT_RELAY=1\n'
               'ExecStart=/bin/sh ' + receipt + '/resume.sh\n')
    timer = ('[Unit]\nDescription=Retry LazGate cleanup acknowledgement\n'
             '[Timer]\nOnActiveSec=1min\nOnUnitInactiveSec=1min\n'
             '[Install]\nWantedBy=timers.target\n')
    return unit, directory, {'service': service.encode(), 'timer': timer.encode()}


def prepare_receipt_delivery(receipt, operation, identity):
    size = int(os.environ.get('LAZGATE_RECEIPT_INPUT', '0'))
    if not size:
        return
    if not 0 < size <= 8192:
        raise RuntimeError('invalid receipt delivery frame')
    data = bytearray()
    while len(data) < size:
        chunk = os.read(3, size - len(data))
        if not chunk:
            raise RuntimeError('incomplete receipt delivery frame')
        data.extend(chunk)
    destination = json.loads(data)
    if destination['operation'] != operation or destination['installation'] != identity:
        raise RuntimeError('receipt delivery identity differs')
    fields = {'operation', 'installation', 'url', 'host_key', 'permit', 'probe_hash', 'ack_hash'}
    if set(destination) != fields:
        raise RuntimeError('invalid receipt delivery configuration')
    # Only public verification material is retained. The existing sshd private
    # key is used in place by ssh-keygen, including after a VPS restart.
    atomic(receipt + '/delivery.json', data)
    atomic(receipt + '/resume.sh', pathlib.Path(os.environ['LAZGATE_CLEANUP_SCRIPT']).read_bytes(), 0o700)


def send_receipt(receipt, purpose, started=0):
    import urllib.request
    import hmac
    destination = json.loads(pathlib.Path(receipt, 'delivery.json').read_bytes())
    payload = {name: destination[name] for name in ('operation', 'installation')}
    payload['purpose'] = purpose
    if purpose == 'done':
        payload['started_at_ms'] = started
        payload['checkpoints'] = list(cleanup_checkpoints(receipt))
    raw = json.dumps(payload, separators=(',', ':')).encode()
    if purpose == 'probe':
        sshd = subprocess.run(['/usr/sbin/sshd', '-T'], check=True, capture_output=True, text=True)
        for line in sshd.stdout.splitlines():
            if line.startswith('hostkey '):
                key = line.split(' ', 1)[1]
                public = pathlib.Path(key + '.pub')
                if public.is_file() and ' '.join(public.read_text().split()[:2]) == destination['host_key']:
                    break
        else:
            raise RuntimeError('trusted SSH host signing key unavailable for receipt delivery')
        atomic(receipt + '/signer-path', key.encode())
    else:
        key = pathlib.Path(receipt, 'signer-path').read_text()
    signature = subprocess.run(['ssh-keygen', '-Y', 'sign', '-f', key, '-n', 'lazgate-cleanup-receipt'],
                               input=raw, capture_output=True, check=True).stdout.decode()
    envelope = {'host_key': destination['host_key'], 'permit': destination['permit'],
                'payload': payload, 'signature': signature}
    request = urllib.request.Request(destination['url'], data=json.dumps(envelope, separators=(',', ':')).encode(),
                                     headers={'Content-Type': 'application/json'})
    # A redirect cannot acknowledge the receipt on the configured panel's behalf.
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args):
            return None
    with urllib.request.build_opener(NoRedirect).open(request, timeout=15) as result:
        reply = result.read(65)
    if not hmac.compare_digest(hashlib.sha256(reply).hexdigest(), destination['probe_hash' if purpose == 'probe' else 'ack_hash']):
        raise RuntimeError('invalid LazGate receipt acknowledgement')


def acknowledge_cleanup(receipt_root, receipt, started):
    import select
    if os.environ.get('LAZGATE_RECEIPT_RELAY') == '1':
        send_receipt(receipt, 'done', started)
    else:
        print('LAZGATE_CLEANUP_RESULT_V1 success', flush=True)
        if not select.select([3], [], [], 60)[0] or os.read(3, 4) != b'ACK\n':
            raise RuntimeError('control-plane acknowledgement missing; root receipt retained')
    if present(receipt + '/units'):
        remove_recovery_units(*receipt_units(receipt))
    remove(receipt)
    if not os.listdir(receipt_root):
        os.rmdir(receipt_root)


def main():
    if os.geteuid() != 0:
        raise RuntimeError('root privileges are required')
    component, action = sys.argv[1:3]
    if component not in COMPONENTS:
        raise RuntimeError('unknown component')
    if action.startswith('settings-group-'):
        operation = sys.argv[3]
        command = action.removeprefix('settings-group-')
        with locked():
            if command in ('init', 'read', 'commit', 'abort'):
                print('LAZGATE_DECISION ' + group_authority(operation, command, component), flush=True)
            elif command == 'key':
                print('LAZGATE_GROUP_KEY ' + group_peer_key(operation), flush=True)
            elif command == 'endpoint':
                group_endpoint(operation, *sys.argv[4:])
                print('LAZGATE_DECISION ' + group_read_decision(operation), flush=True)
            elif command in ('authorize', 'revoke'):
                group_authorization(component, operation, *sys.argv[4:])
            elif command == 'drop-peer':
                directory = group_directory(operation)
                for name in ('authority.json', 'known-hosts', 'read-key', 'read-key.pub'):
                    remove(directory + '/' + name)
                if present(directory) and not os.listdir(directory):
                    os.rmdir(directory)
            else:
                raise RuntimeError('invalid settings group command')
    elif action in ('settings-begin', 'settings-begin-group', 'settings-begin-rules', 'settings-status', 'settings-check',
                    'settings-vote', 'settings-commit', 'settings-rollback', 'settings-abort', 'settings-forget'):
        with locked():
            state = settings_transaction(component, action.removeprefix('settings-'), sys.argv[3], sys.argv[4])
            print('LAZGATE_SETTINGS ' + state, flush=True)
    elif component in ('cascade', 'hysteria', 'shoes') and action in ('cascade-settings-arm', 'cascade-settings-check', 'cascade-settings-vote', 'cascade-settings-commit',
                                              'cascade-settings-rollback', 'cascade-settings-abort'):
        with locked():
            state = cascade_settings_recovery(sys.argv[3], action.removeprefix('cascade-settings-'), component)
            print('LAZGATE_SETTINGS ' + state, flush=True)
    elif action == 'ufw-open':
        with locked():
            marker = ufw_open_listener(component, sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6], sys.argv[7] if len(sys.argv) > 7 else 'udp', sys.argv[8] if len(sys.argv) > 8 else '', sys.argv[9] if len(sys.argv) > 9 else '')
            print('LAZGATE_UFW_APPLIED ' + marker, flush=True)
    elif action in ('ufw-inspect', 'ufw-inspect-established'):
        with locked():
            ufw_inspect_listener(component, sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6] if len(sys.argv) > 6 else 'udp', established=action == 'ufw-inspect-established')
    elif action == 'ufw-confirm':
        with locked():
            ufw_confirm_listener(component, sys.argv[3], sys.argv[4], sys.argv[6], port=int(sys.argv[5]), transport=sys.argv[7] if len(sys.argv) > 7 else 'udp')
    elif action == 'ufw-rollback':
        with locked():
            ufw_remove_listener(component, sys.argv[3], sys.argv[4], rollback_marker=sys.argv[6], port=int(sys.argv[5]), transport=sys.argv[7] if len(sys.argv) > 7 else 'udp')
    elif action in ('ufw-retire', 'ufw-retire-unused'):
        with locked():
            ufw_remove_listener(component, sys.argv[3], sys.argv[4], port=int(sys.argv[5]), check_consumers=True, transport=sys.argv[6] if len(sys.argv) > 6 else 'udp', retain_consumed=action == 'ufw-retire-unused')
    elif action == 'ufw-retire-switch':
        with locked():
            ufw_retire_switch_listener(component, sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6])
    elif action == 'ufw-retire-rebound':
        with locked():
            ufw_retire_rebound_web(component, sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6], sys.argv[7], sys.argv[8], sys.argv[9:])
    elif component == 'shoes' and action == 'ufw-list-listeners':
        with locked():
            shoes_listener_inventory(sys.argv[3])
    elif action == 'ufw-list-routes':
        with locked():
            ufw_route_inventory(component, sys.argv[3])
    elif action == 'ufw-retire-routes':
        with locked():
            ufw_retire_routes(component, sys.argv[3], set(sys.argv[4:]))
    elif action == 'ufw-reconcile-routes':
        with locked():
            retain = set(sys.argv[4:])
            verify_ufw_egress(retain)
            ufw_retire_routes(component, sys.argv[3], retain)
    elif action == 'finish-install':
        with locked():
            r = registry()
            r['components'][component]['phase'] = 'installed'
            save(r)
    elif action == 'prepare':
        path = sys.argv[3]
        safe(path, False)
        with locked():
            prepare(component, pathlib.Path(path).read_bytes(), sys.argv[4] if len(sys.argv) > 4 else None)
    elif action == 'adopt':
        with locked():
            adopt(component, sys.argv[3])
    elif action == 'transport-migrate':
        if component not in ('cascade', 'masque'):
            raise RuntimeError('invalid transport migration component')
        with locked():
            cascade_transport_migrate(component)
    elif component == 'cascade' and action == 'mtu-migrate':
        with locked():
            cascade_transport_migrate(component, verify_first=True)
    elif action in ('detach', 'detach-routing', 'detach-firewall'):
        if component != 'cascade' or sys.argv[3] not in ('amnezia', 'masque'):
            raise RuntimeError('invalid cascade participant')
        with locked():
            if action == 'detach-firewall':
                detach_firewall(sys.argv[3])
            else:
                detach_local(sys.argv[3], retire_firewall=action == 'detach')
    elif action == 'cleanup-panel-update-data':
        if component != 'caddy' or os.path.exists('/opt/lazgate/bin/laz'):
            raise RuntimeError('remove the panel before collecting its update metadata')
        with locked():
            clean_update_data('lazgate')
            r = registry()
            errors = []
            clean_shared(r, errors)
            if errors:
                raise RuntimeError('; '.join(errors))
            final_cleanup(r)
    elif action == 'collect-shared':
        with locked():
            r = registry()
            errors = []
            clean_shared(r, errors)
            if errors:
                raise RuntimeError('; '.join(errors))
            final_cleanup(r)
    elif action == 'resources':
        with locked():
            protocol_resources(component)
    elif action == 'shared-resources':
        with locked():
            cleanup_shared(component)
    elif action == 'cleanup':
        identity = str(uuid.UUID(sys.argv[3]))
        receipt_root = CLEANUP_ROOT
        receipt = receipt_root + '/' + identity
        with locked():
            private_directory(receipt_root)
            private_directory(receipt)
            source = os.environ.get('LAZGATE_PROCEDURE_PATH', '')
            safe(source, False)
            body = pathlib.Path(source).read_bytes()
            digest = hashlib.sha256(body).hexdigest()
            operation = os.environ.get('LAZGATE_OPERATION_ID')
            operation_kind = os.environ.get('LAZGATE_OPERATION_KIND')
            result_path = receipt + '/result.json'
            relay = os.environ.get('LAZGATE_RECEIPT_RELAY') == '1'
            if relay:
                # A timer never resumes a blocked cleanup with its login still active.
                try:
                    pwd.getpwnam(PROFILES[component][1])
                    return
                except KeyError:
                    pass
            if present(result_path):
                safe(result_path, False)
                prior = json.loads(pathlib.Path(result_path).read_text())
                if prior.get('component') != component or prior.get('operation_id') != operation:
                    raise RuntimeError('cleanup receipt belongs to another operation')
                for checkpoint in cleanup_checkpoints(receipt):
                    print('LAZGATE_CLEANUP_STAGE_SAVED ' + json.dumps(checkpoint), flush=True)
                if prior.get('state') == 'success':
                    if not relay:
                        prepare_receipt_delivery(receipt, operation, identity)
                    started = start_cleanup_stage('confirm')['started']
                    if present(ROOT + '/operations'):
                        finish_cleanup_operation_marker()
                    if prior.get('collect_root') and present(ROOT):
                        final_cleanup(registry())
                    acknowledge_cleanup(receipt_root, receipt, started)
                    return
            if not relay:
                prepare_receipt_delivery(receipt, operation, identity)
            atomic(receipt + '/procedure.sh', body, 0o700)
            atomic(receipt + '/result.json', json.dumps({'state': 'running', 'component': component, 'sha256': digest, 'operation_id': operation, 'operation_kind': operation_kind}).encode())
            try:
                if not present(receipt + '/account.done'):
                    result = cleanup(component, identity, receipt)
                else:
                    result = registry()
                    owner = result['components'].get(component)
                    if owner and (not os.environ.get('LAZGATE_REINSTALL_NEXT')
                                  or owner.get('installation_id') != os.environ['LAZGATE_REINSTALL_NEXT']):
                        raise RuntimeError('installation changed after account cleanup')
                started = start_cleanup_stage('confirm')['started']
                remove_installation_operation_markers(component)
                collect_root = final_cleanup(result, retain_operation=True)
            except Exception as error:
                atomic(receipt + '/result.json', json.dumps({'state': 'failed', 'component': component, 'reason': str(error), 'sha256': digest, 'operation_id': operation, 'operation_kind': operation_kind}).encode())
                raise
            atomic(receipt + '/result.json', json.dumps({'state': 'success', 'component': component, 'sha256': digest, 'operation_id': operation, 'operation_kind': operation_kind, 'collect_root': bool(collect_root)}).encode())
            finish_cleanup_operation_marker()
            if collect_root:
                remove(ROOT)
            acknowledge_cleanup(receipt_root, receipt, started)
    else:
        raise RuntimeError('unsupported lifecycle action')


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print('Incomplete: ' + str(error), file=sys.stderr, flush=True)
        sys.exit(1)

LAZGATE_UNINSTALL_PYTHON
