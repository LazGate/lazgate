// These are hints only: browsers and password-manager extensions may ignore them.
export function passwordInputAttributes(login = false) {
  return login ? { autocomplete: 'current-password' } : {
    autocomplete: 'off',
    'data-lpignore': 'true',
    'data-1p-ignore': 'true',
    'data-bwignore': 'true',
  };
}
