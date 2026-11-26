// shortcuts.js: the keyboard shortcuts that exist, registered by the
// modules that handle them (shortcuts.register(keys, what, where)), so the
// Help › Keyboard shortcuts page lists only those.

const list = [];

export const shortcuts = {
  // register(keys, what, where): keys as the user presses them ("↑ ↓"),
  // what they do, and where they work.
  register(keys, what, where) { list.push({ keys, what, where }); },
  get list() { return list.slice(); },
};
