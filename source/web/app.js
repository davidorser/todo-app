'use strict';

// The server keeps the list. This browser keeps a copy so the app opens at once
// and works offline. A changed item is "dirty" until the server has it.

const STORAGE_KEY = 'todo.state.v2';
const UNDO_MS = 7000;
const SYNC_EVERY_MS = 30000;
const SYNC_DELAY_MS = 300;
const ASK_LIMIT_MS = 20000; // give up on a request after this
const MAX_CHANGES = 200; // the most the server takes at once

// What the server's error codes mean in words.
const PROBLEMS = {
  wrong_password: 'That name and password don\u2019t match. If you have never signed in, press \u201cFirst time here?\u201d.',
  cannot_set_up: 'That didn\u2019t work. Check the name and setup code. If you already chose a password, sign in with it instead.',
  new_code: 'You need a setup code to choose a password. Ask the person who runs this app if you don\u2019t have it.',
  short_password: 'The password needs at least 10 characters.',
  different_passwords: 'The two passwords are different.',
  too_many_tries: 'Too many tries. Wait 15 minutes and try again.',
  unreachable: 'Can\u2019t reach the server. Check your connection and try again.',
};

// The app's data. `state` is the part that is saved in the browser:
//   user   the signed-in name, or '' for nobody
//   rev    the newest server revision this browser has
//   items  a list of to-dos, see newItem
let state = loadState();

let needsSignIn = false;
let firstTime = false; // the sign-in form is asking for a new password
let offline = false;
let editingId = ''; // the id of the to-do being edited, or ''
let undoItems = []; // copies of what was just deleted
let undoTimer = 0;
let syncTimer = 0;
let syncing = false; // a request is on its way
let syncAgain = false; // something changed while it was

// Finds a part of the page by its id in index.html.
function $(id) {
  return document.getElementById(id);
}

// ---- Data ----

function emptyState() {
  return { user: '', rev: 0, items: [] };
}

function loadState() {
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY));
    if (saved && Array.isArray(saved.items)) {
      return saved;
    }
  } catch {
    // Storage is off or unreadable. The server has the list.
  }
  return emptyState();
}

function saveState() {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
  } catch {
    // The server still has the list. Only the offline copy is missing.
  }
}

// crypto.randomUUID is missing on plain http pages, so ids are made by hand.
function newId() {
  return Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10);
}

function newItem(text) {
  return {
    id: newId(),
    text: text,
    done: false,
    deleted: false,
    created: Date.now(), // milliseconds since 1970
    dirty: newId(), // '' once the server has this version
  };
}

function copyItem(item) {
  return {
    id: item.id,
    text: item.text,
    done: item.done,
    deleted: item.deleted,
    created: item.created,
    dirty: item.dirty,
  };
}

// Call this after changing an item. The new mark differs from the last one, so
// that sync can tell if the item changed again while a request was on its way.
function markDirty(item) {
  item.dirty = newId();
}

function hasDirtyItems() {
  return state.items.some((item) => item.dirty);
}

function findItem(id) {
  return state.items.find((item) => item.id === id);
}

// Call this after changing the list.
function listChanged() {
  saveState();
  render();
  syncSoon();
}

// ---- Talking to the server ----

// Sends one request and returns the reply as an object. If anything went wrong,
// the object has an `error` code.
async function ask(action, body) {
  const stopper = new AbortController();
  const timer = setTimeout(() => stopper.abort(), ASK_LIMIT_MS);
  try {
    const response = await fetch('api/' + action, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal: stopper.signal,
    });
    return await response.json();
  } catch {
    return { error: 'unreachable' };
  } finally {
    clearTimeout(timer);
  }
}

function syncSoon() {
  clearTimeout(syncTimer);
  syncTimer = setTimeout(sync, SYNC_DELAY_MS);
}

// Sends our changes and gets everyone else's.
async function sync() {
  if (needsSignIn) {
    return;
  }
  if (syncing) {
    syncAgain = true;
    return;
  }
  syncing = true;
  syncAgain = false;

  const user = state.user;
  const sent = [];
  for (const item of state.items) {
    if (user && item.dirty && sent.length < MAX_CHANGES) {
      sent.push(copyItem(item));
    }
  }
  const reply = await ask('sync', { user: user, since: state.rev, changes: sent });

  // The app kept running during that await, so things may have changed.
  syncing = false;
  if (state.user !== user) {
    return; // signed in or out meanwhile
  }

  offline = false;
  if (!reply.error) {
    state.user = reply.user;
    mergeReply(reply, sent);
    saveState();
  } else if (reply.error === 'signed_out') {
    needsSignIn = true;
  } else if (reply.error === 'new_code') {
    needsSignIn = true;
    askForCode(user);
  } else if (reply.error === 'other_user') {
    state = emptyState();
    syncAgain = true;
  } else if (user) {
    offline = true;
  } else {
    needsSignIn = true;
    showProblem(reply.error);
  }

  // Don't redraw under someone who is editing. The edit redraws when it ends.
  if (!editingId || needsSignIn) {
    render();
  }
  if (syncAgain || (!reply.error && hasDirtyItems())) {
    syncSoon();
  }
}

function mergeReply(reply, sent) {
  // The server has what we sent, unless the item changed again since.
  for (const copy of sent) {
    const item = findItem(copy.id);
    if (item && item.dirty === copy.dirty) {
      item.dirty = '';
    }
  }
  // Take the server's version of everything we haven't changed ourselves.
  for (const incoming of reply.items) {
    incoming.dirty = '';
    const index = state.items.findIndex((item) => item.id === incoming.id);
    if (index === -1) {
      state.items.push(incoming);
    } else if (!state.items[index].dirty) {
      state.items[index] = incoming;
    }
  }
  // Forget deleted items once the server knows about them.
  state.items = state.items.filter((item) => item.dirty || !item.deleted);
  state.rev = reply.rev;
}

// ---- Drawing the page ----

// Redraws everything from `state`. Nothing else decides what the lists show.
function render() {
  const signedIn = state.user && !needsSignIn;
  $('app').hidden = !signedIn;
  $('sign-in').hidden = !needsSignIn;
  $('insecure').hidden = window.isSecureContext;
  if (!signedIn) {
    $('count').textContent = '';
    return;
  }

  const shown = state.items.filter((item) => !item.deleted);
  shown.sort((a, b) => b.created - a.created); // newest first
  $('open-list').replaceChildren();
  $('done-list').replaceChildren();
  let openCount = 0;
  let doneCount = 0;
  for (const item of shown) {
    if (item.done) {
      $('done-list').append(makeRow(item));
      doneCount++;
    } else {
      $('open-list').append(makeRow(item));
      openCount++;
    }
  }

  $('done-section').hidden = doneCount === 0;
  $('count').textContent = openCount > 0 ? openCount + ' to do' : '';
  $('empty').hidden = openCount > 0;
  $('empty').textContent = doneCount > 0
    ? 'All done.'
    : 'Nothing here yet. Type something above and press Add.';
  $('saved').textContent = savedText();
}

function savedText() {
  if (offline) {
    return hasDirtyItems() ? 'Offline. Your changes will be sent later.' : 'Offline.';
  }
  return hasDirtyItems() ? 'Saving\u2026' : 'Saved. Signed in as ' + state.user;
}

// Makes the page elements for one to-do: checkbox, text and delete button.
function makeRow(item) {
  const row = document.createElement('li');
  row.dataset.id = item.id;
  row.className = item.done ? 'done' : '';

  const checkArea = document.createElement('label');
  checkArea.className = 'check';
  const box = document.createElement('input');
  box.type = 'checkbox';
  box.checked = item.done;
  box.setAttribute('aria-label', item.text);
  box.addEventListener('change', () => toggleItem(item.id));
  checkArea.append(box);

  const remove = document.createElement('button');
  remove.type = 'button';
  remove.className = 'remove';
  remove.textContent = '\u00d7';
  remove.title = 'Delete';
  remove.setAttribute('aria-label', 'Delete: ' + item.text);
  remove.addEventListener('click', () => deleteItems([item.id]));

  const text = item.id === editingId ? makeEditBox(item) : makeTextButton(item);
  row.append(checkArea, text, remove);
  return row;
}

function makeTextButton(item) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'text';
  button.textContent = item.text;
  button.title = 'Edit';
  button.setAttribute('aria-label', 'Edit: ' + item.text);
  button.addEventListener('click', () => startEdit(item.id));
  return button;
}

function makeEditBox(item) {
  const box = document.createElement('input');
  box.type = 'text';
  box.className = 'edit';
  box.value = item.text;
  box.maxLength = 500;
  box.enterKeyHint = 'done';
  box.setAttribute('aria-label', 'Edit to-do');
  box.addEventListener('keydown', (event) => {
    if (event.isComposing) {
      return; // Enter is choosing a character, as in Japanese typing
    }
    if (event.key === 'Enter') {
      finishEdit(box.value, true);
    } else if (event.key === 'Escape') {
      finishEdit('', true);
    }
  });
  box.addEventListener('blur', () => finishEdit(box.value, false));
  return box;
}

// Redrawing replaces the elements, so the keyboard focus has to be put back.
// `part` is a CSS class used in makeRow.
function focusRow(id, part) {
  for (const row of document.querySelectorAll('li')) {
    if (row.dataset.id === id) {
      const element = row.querySelector(part);
      if (element) {
        element.focus({ preventScroll: part !== '.edit' });
      }
    }
  }
}

// ---- Changing the list ----

function toggleItem(id) {
  const item = findItem(id);
  if (!item) {
    return;
  }
  item.done = !item.done;
  markDirty(item);
  listChanged();
  focusRow(id, '.check input');
}

function startEdit(id) {
  editingId = id;
  render();
  focusRow(id, '.edit');
}

// An empty text keeps the old one.
function finishEdit(newText, keepFocus) {
  if (!editingId) {
    return; // redrawing the list also causes a blur event
  }
  const id = editingId;
  editingId = '';
  const item = findItem(id);
  const trimmed = newText.trim();
  if (item && trimmed && trimmed !== item.text) {
    item.text = trimmed;
    markDirty(item);
    saveState();
    syncSoon();
  }
  if (keepFocus) {
    render();
    focusRow(id, '.text');
  } else {
    // Wait a moment, so that a tap on another button still lands on that button.
    setTimeout(() => {
      if (!editingId) {
        render();
      }
    }, 200);
  }
}

function deleteItems(ids) {
  undoItems = [];
  for (const id of ids) {
    const item = findItem(id);
    if (item && !item.deleted) {
      undoItems.push(copyItem(item));
      item.deleted = true;
      markDirty(item);
    }
  }
  if (undoItems.length === 0) {
    return;
  }
  listChanged();

  $('undo-text').textContent = undoItems.length === 1
    ? 'Deleted 1 item'
    : 'Deleted ' + undoItems.length + ' items';
  $('undo-bar').hidden = false;
  clearTimeout(undoTimer);
  undoTimer = setTimeout(hideUndo, UNDO_MS);
}

function hideUndo() {
  clearTimeout(undoTimer);
  undoItems = [];
  $('undo-bar').hidden = true;
}

// ---- The sign-in form ----

function showProblem(code) {
  $('problem').hidden = !code;
  $('problem').textContent = code
    ? PROBLEMS[code] || 'Something went wrong on the server. Try again later.'
    : '';
}

// Switches between signing in and choosing a password.
function setFirstTime(on, codeNeeded) {
  firstTime = on;
  $('code-field').hidden = !on;
  $('again-field').hidden = !on;
  $('code').required = codeNeeded;
  $('password-again').required = on;
  $('code-label').textContent = codeNeeded ? 'New setup code' : 'Setup code, if you were given one';
  $('password-label').textContent = on ? 'Choose a password (at least 10 characters)' : 'Password';
  $('password').autocomplete = on ? 'new-password' : 'current-password';
  $('sign-in-button').textContent = on ? 'Set password and sign in' : 'Sign in';
  $('switch-form').textContent = on ? 'I already have a password' : 'First time here?';
  $('password').value = '';
  $('password-again').value = '';
  $('code').value = '';
  showProblem('');
}

// The server has a setup code for this person that they haven't used yet.
function askForCode(name) {
  setFirstTime(true, true);
  $('name').value = name;
  showProblem('new_code');
}

async function submitSignIn() {
  const name = $('name').value;
  const password = $('password').value;
  if (firstTime && password !== $('password-again').value) {
    showProblem('different_passwords');
    $('password-again').focus();
    return;
  }

  $('sign-in-button').disabled = true;
  let reply;
  if (firstTime) {
    reply = await ask('first-sign-in', { name: name, code: $('code').value, password: password });
  } else {
    reply = await ask('sign-in', { name: name, password: password });
  }
  $('sign-in-button').disabled = false;

  if (reply.error === 'new_code') {
    askForCode(name);
    $('code').focus();
    return;
  }
  if (reply.error) {
    showProblem(reply.error);
    if (!firstTime) {
      $('password').value = '';
    }
    $('password').focus();
    return;
  }

  setFirstTime(false, false);
  if (state.user !== reply.user) {
    state = emptyState(); // don't mix two people's lists
  }
  state.user = reply.user;
  needsSignIn = false;
  offline = false;
  saveState();
  render();
  sync();
}

async function signOut() {
  if (hasDirtyItems()) {
    await sync();
  }
  let reply = { error: 'unreachable' };
  if (!hasDirtyItems()) {
    reply = await ask('sign-out', {});
  }
  if (reply.error) {
    $('saved').textContent = 'You need a connection to sign out.';
    return;
  }
  hideUndo();
  state = emptyState(); // leave no copy of the list in this browser
  needsSignIn = true;
  saveState();
  render();
  $('name').focus();
}

// ---- Setup: say which function runs for which event ----

$('add-form').addEventListener('submit', (event) => {
  event.preventDefault(); // stop the browser from loading a new page
  const text = $('new-item').value.trim();
  if (text) {
    state.items.push(newItem(text));
    listChanged();
    $('new-item').value = '';
  }
  $('new-item').focus();
});

$('clear-done').addEventListener('click', () => {
  const ids = [];
  for (const item of state.items) {
    if (item.done) {
      ids.push(item.id);
    }
  }
  deleteItems(ids);
});

$('undo').addEventListener('click', () => {
  for (const item of undoItems) {
    markDirty(item);
    state.items = state.items.filter((other) => other.id !== item.id);
    state.items.push(item);
  }
  hideUndo();
  listChanged();
});

$('sign-in').addEventListener('submit', (event) => {
  event.preventDefault();
  submitSignIn();
});

$('switch-form').addEventListener('click', () => {
  setFirstTime(!firstTime, false);
  $($('name').value ? 'password' : 'name').focus();
});

$('sign-out').addEventListener('click', signOut);

// Another tab of this browser saved the state, so take it over.
window.addEventListener('storage', (event) => {
  if (event.key !== STORAGE_KEY && event.key !== null) {
    return;
  }
  const oldUser = state.user;
  state = loadState();
  if (state.user !== oldUser) {
    needsSignIn = !state.user;
    editingId = '';
    hideUndo();
  }
  if (!editingId) {
    render();
  }
});

// Sync when the connection returns, when the app is looked at, and regularly.
function syncIfVisible() {
  if (!document.hidden) {
    sync();
  }
}
window.addEventListener('online', sync);
document.addEventListener('visibilitychange', syncIfVisible);
setInterval(syncIfVisible, SYNC_EVERY_MS);

render();
sync();

// Offline use and "install" need https. On plain http the app still works as a page.
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('sw.js').catch(() => {});
}
