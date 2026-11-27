import { amneziaSections } from '../settings/amnezia';
import { hysteriaSections } from '../settings/hysteria';

export function settingsSteps(awg: boolean) {
  return [{ title: "Settings", sections: (awg ? amneziaSections : hysteriaSections).map(section => section.id) }];
}

