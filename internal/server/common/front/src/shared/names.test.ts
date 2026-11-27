import { describe, expect, it } from 'vitest';
import { isValidName } from './names';
import { slugify } from './slug';

describe('restricted names', () => {
  it('accepts Latin letters, digits, hyphen, dot and underscore', () => {
    for (const value of ['User_1', 'server.example', 'Phone-2', 'A', '_.-']) expect(isValidName(value)).toBe(true);
  });
  it('rejects empty values, spaces, Unicode and control characters', () => {
    for (const value of ['', ' ', 'User Name', ' user', 'user ', 'Имя', 'a/b', 'a@b', 'a\n', 'a\u2028', 'a\u2029', 'x\0', 'é', '１']) expect(isValidName(value)).toBe(false);
  });
  it('generates valid logins from display names', () => {
    for (const value of ['Имя пользователя', 'Name With Spaces', 'User_1.test', '😃', '']) expect(isValidName(slugify(value))).toBe(true);
  });
});
