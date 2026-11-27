const invalidCharacters = /[^A-Za-z0-9_.-]/;
export const isValidName = (value: string) => value.length > 0 && !invalidCharacters.test(value);
