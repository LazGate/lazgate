import { fieldError, type Section, type SettingsModel } from './model';

export function sectionForPath(sections: Section[], path: string) {
  if (path === 'blocked_countries' || path === 'settings.blocked_countries') return 'main';
  return sections.find(section => section.fields.some(field => field.path === path))?.id
    || (path.includes('outbounds') ? 'routing' : path === 'header_protection_key' ? 'protocol' : 'masquerade');
}

export function sectionValidation(sections: Section[], draft: SettingsModel, errors: Record<string, string>) {
  return new Map(sections.map(section => {
    const field = section.fields.find(field => (!field.when || field.when(draft)) && (errors[field.path] || fieldError(field, draft)));
    const message = field ? errors[field.path] || fieldError(field, draft)
      : Object.entries(errors).find(([path, value]) => value && sectionForPath(sections, path) === section.id)?.[1];
    return [section.id, message] as const;
  }));
}
