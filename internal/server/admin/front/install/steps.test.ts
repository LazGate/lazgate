import { describe, expect, it } from 'vitest';
import { settingsSteps } from './steps';
import { amneziaSections } from '../settings/amnezia';
import { hysteriaSections } from '../settings/hysteria';
describe('installation stages', () => {
  for (const awg of [false, true]) it(`assigns every ${awg ? 'Amnezia' : 'Hysteria'} section to exactly one stage`, () => {
    const ids = settingsSteps(awg).flatMap(stage => stage.sections);
    expect([...ids].sort()).toEqual((awg ? amneziaSections : hysteriaSections).map(section => section.id).sort());
    expect(new Set(ids).size).toBe(ids.length);
    expect(settingsSteps(awg)[0]!.sections[0]).toBe('main');
    expect(settingsSteps(awg).map(stage => stage.title)).toEqual(['Settings']);
  });
});
