// Single-letter shortcuts must never fire from something that takes text.
// A themed select focuses its options while its list is open.
export function isTyping(target: EventTarget | null) {
  return target instanceof HTMLElement && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT|OPTION)$/.test(target.tagName));
}

// Esc from an open select list closes the list and nothing else.
export const inSelectList = (target: EventTarget | null) => target instanceof HTMLOptionElement;
