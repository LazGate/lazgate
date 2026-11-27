import { onMounted, onUnmounted } from 'vue';

const listControl = '.token-set, [role="combobox"], [role="listbox"], [role="option"], [role="menu"], [role="menuitem"]';
const interactive = `input, textarea, select, button, a, [role="button"], [role="dialog"], [tabindex="0"], ${listControl}`;

function plainEnter(event: KeyboardEvent) {
  return event.key === 'Enter' && !event.defaultPrevented && !event.isComposing && !event.repeat
    && !event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey;
}

export function useWizardEnter(enabled: () => boolean, next: () => void | Promise<void>) {
  function advance(event: KeyboardEvent) {
    event.preventDefault();
    void next();
  }
  function onPageEnter(event: KeyboardEvent) {
    const target = event.target;
    if (!plainEnter(event) || !enabled() || !(target instanceof HTMLElement) || target.isContentEditable || target.closest(interactive)) return;
    advance(event);
  }
  onMounted(() => window.addEventListener('keydown', onPageEnter));
  onUnmounted(() => window.removeEventListener('keydown', onPageEnter));
  return (event: KeyboardEvent) => {
    const target = event.target;
    if (!plainEnter(event) || !enabled() || !(target instanceof HTMLInputElement)) return;
    if (target.closest(listControl) || !['text', 'password', 'number'].includes(target.type)) return;
    advance(event);
  };
}
