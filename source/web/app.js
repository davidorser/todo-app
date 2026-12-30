'use strict';

// The server keeps the items. This browser keeps a copy so the app opens at once
// and works offline. Each item remembers which of its fields the server doesn't
// have yet, in `unsent`.
//
// Everything is an item. A list is an item with other items inside it, and all of
// a person's lists are inside one item called Home.

const PAGE_VERSION = 5; // the server refuses a page that is too old, see server.go
const STORAGE_KEY = 'todo.state.v3';
const OLD_STORAGE_KEY = 'todo.state.v2'; // where pages before version 5 kept theirs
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
  signed_out: 'You are signed out. Sign in again.',
  unknown_person: 'Nobody with that name has signed in to this app yet. Check the spelling.',
  own_name: 'That is your own name. The list is already yours.',
  no_list: 'You can\u2019t do that any more, because this list has changed.',
  not_saved: 'This list isn\u2019t saved on the server yet. Check your connection and try again.',
  unreachable: 'Can\u2019t reach the server. Check your connection and try again.',
};

// The app's data. `state` is the part that is saved in the browser:
//   user     the signed-in name, or '' for nobody
//   rev      the number of the newest change this browser has
//   home     the id of this person's top item, or '' before the first sync
//   current  the id of the list on the screen, or '' before the first sync
//   items    all items, lists too, in no particular order, see newItem
let state = loadState();

let needsSignIn = false;
let firstTime = false; // the sign-in form is asking for a new password
let offline = false;
let outdated = false; // the server is newer than this page
let editingId = ''; // the id of the to-do being edited, or ''
let panel = ''; // the form that covers the to-dos: 'list', 'share', 'find' or ''
let panelListId = ''; // the id of the list in that form, or '' for a new one
let choosingList = false; // a phone is showing all lists instead of one
let foundLists = null; // the lists found by the last search, or null while it runs
let foundText = ''; // what that search was for
let waiting = 0; // how many lists others have shared with us that we haven't added
let listToShow = ''; // the id of a list to show as soon as the server has sent it
let undoSteps = []; // what Undo has to put back, see offerUndo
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
  return { user: '', rev: 0, home: '', current: '', items: [] };
}

function loadState() {
  const saved = readStorage(STORAGE_KEY) || emptyState();
  const old = readStorage(OLD_STORAGE_KEY);
  if (old) {
    addOldState(saved, old);
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(saved));
      localStorage.removeItem(OLD_STORAGE_KEY);
    } catch {
      // It stays where it is, and is read again next time.
    }
  }
  return saved;
}

function readStorage(key) {
  try {
    const saved = JSON.parse(localStorage.getItem(key));
    return saved && Array.isArray(saved.items) ? saved : null;
  } catch {
    return null; // Storage is off or unreadable. The server has the items.
  }
}

// Pages before version 5 kept lists and items apart, and marked a whole item as
// `dirty`. What they had not sent yet must not get lost. The rest comes from the
// server again, because this starts from change 0.
function addOldState(saved, old) {
  if (saved.user && saved.user !== old.user) {
    return; // someone else has signed in since
  }
  saved.user = old.user;
  saved.current = saved.current || old.current || '';
  // They sorted by time: the oldest list first, but the newest to-do.
  const lists = (old.lists || []).sort((a, b) => a.created - b.created);
  const items = old.items.sort((a, b) => b.created - a.created);
  const removing = {}; // for each list's id, whether checking off removes an item
  for (const list of lists) {
    removing[list.id] = list.removeDone;
    addOldItem(saved, list, {
      parent: '', // Home, but its id isn't known yet, see setHome
      title: list.name,
      whenDone: 'none',
      newItems: list.removeDone ? 'delete' : 'done',
      created: list.created,
    });
  }
  for (const item of items) {
    addOldItem(saved, item, {
      parent: item.list || '',
      title: item.text,
      whenDone: removing[item.list] ? 'delete' : 'done',
      doneAt: item.done ? Date.now() : 0,
      created: item.created,
    });
  }
}

function addOldItem(saved, old, fields) {
  let item = saved.items.find((other) => other.id === old.id);
  if (item && !old.dirty) {
    return;
  }
  if (!item) {
    item = blankItem(old.id, old.owner || saved.user);
    item.position = saved.items.length;
    saved.items.push(item);
  }
  if (old.deleted) {
    fields = { deleted: true };
  }
  Object.assign(item, fields);
  if (old.dirty) {
    Object.assign(item.unsent, fields);
  }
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

// An item with nothing in it. The fields are the ones of `item` in items.go, which
// says what they mean, and `unsent`.
function blankItem(id, owner) {
  return {
    id: id,
    parent: '',
    position: 0,
    title: '',
    subtitle: '',
    note: '',
    whenDone: 'done',
    doneAt: 0,
    due: '',
    created: 0,
    deleted: false,
    newItems: 'done',
    showSubtitles: false,
    extra: {},
    owner: owner,
    code: '', // the server makes one when the item is first shared
    people: [], // the others it is shared with, as { name, addedBy }
    unsent: {}, // the fields that the server doesn't have yet
  };
}

// Makes an item at the top of another one. For a list, `whenDone` is 'none'.
function newItem(parent, title, whenDone, newItems) {
  const item = blankItem(newId(), state.user);
  const positions = itemsIn(parent).map((other) => other.position);
  change(item, {
    parent: parent,
    position: Math.min(1, ...positions) - 1, // `...` passes each one as an argument
    title: title,
    whenDone: whenDone,
    newItems: newItems,
    created: Date.now(), // milliseconds since 1970
  });
  return item;
}

// Every change to an item goes through here, so that the server hears about it.
// Object.assign copies the fields of the second object into the first.
function change(item, fields) {
  Object.assign(item, fields);
  Object.assign(item.unsent, fields);
}

function isUnsent(item) {
  return Object.keys(item.unsent).length > 0;
}

function hasUnsent() {
  return state.items.some(isUnsent);
}

// Makes a second object with the same fields. `...` means "all fields of". The bag
// of unsent fields is an object of its own, so it needs a copy too.
function copyOf(item) {
  return { ...item, unsent: { ...item.unsent } };
}

function findItem(id) {
  return state.items.find((item) => item.id === id);
}

// The items inside another one, in their order.
function itemsIn(parent) {
  const inside = state.items.filter((item) => item.parent === parent && !item.deleted);
  inside.sort((a, b) => a.position - b.position || (a.id < b.id ? -1 : 1));
  return inside;
}

// Finds a list that isn't deleted, or gives undefined.
function findList(id) {
  return shownLists().find((list) => list.id === id);
}

function isMine(list) {
  return list.owner === state.user;
}

// Our last own list has to stay, so that there is always one to put things on.
function isLastOwnList(list) {
  return isMine(list) && shownLists().filter(isMine).length === 1;
}

function shownLists() {
  return itemsIn(state.home).filter((item) => item.id !== state.home);
}

// If the list on the screen is gone, shows the first one.
function checkCurrent() {
  if (!findList(state.current)) {
    const lists = shownLists();
    state.current = lists.length > 0 ? lists[0].id : '';
  }
}

// Call this after changing items.
function dataChanged() {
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
  const sent = state.home ? unsentChanges() : [];
  const reply = await ask('sync', {
    page: PAGE_VERSION,
    user: user,
    since: state.rev,
    changes: sent,
  });

  // The app kept running during that await, so things may have changed.
  syncing = false;
  if (state.user !== user) {
    return; // signed in or out meanwhile
  }

  offline = false;
  outdated = reply.error === 'old_page';
  if (!reply.error) {
    state.user = reply.user;
    waiting = reply.waiting;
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
  if (syncAgain || (!reply.error && hasUnsent())) {
    syncSoon();
  }
}

// Each change is an item's id and its unsent fields, but no more than fit in one
// request. An item can't arrive before the one it is inside, so outer ones go first.
function unsentChanges() {
  const byId = itemsById();
  return state.items
    .filter(isUnsent)
    .sort((a, b) => depthOf(a, byId) - depthOf(b, byId))
    .slice(0, MAX_CHANGES)
    .map((item) => ({ id: item.id, ...item.unsent }));
}

// A Map finds an item by its id at once, where findItem has to search them all.
function itemsById() {
  return new Map(state.items.map((item) => [item.id, item]));
}

// How many items this one is inside, or -1 if the way up doesn't end at Home.
function depthOf(item, byId) {
  let depth = 0;
  while (item && !item.deleted && depth < 100) {
    if (item.id === state.home) {
      return depth;
    }
    item = byId.get(item.parent);
    depth++;
  }
  return -1;
}

function mergeReply(reply, sent) {
  if (reply.rev < state.rev) {
    sendAllAgain();
  }
  setHome(reply.home);
  const byId = itemsById();
  // The server has what we sent, unless we changed it again since.
  for (const fields of sent) {
    const item = byId.get(fields.id);
    for (const name in fields) { // visits the names of the fields
      if (item && item.unsent[name] === fields[name]) {
        delete item.unsent[name];
      }
    }
  }
  // Take the server's version of every field we haven't changed ourselves.
  for (const incoming of reply.items) {
    const item = byId.get(incoming.id);
    if (!item) {
      incoming.unsent = {};
      state.items.push(incoming);
      continue;
    }
    for (const name in incoming) {
      if (!(name in item.unsent)) {
        item[name] = incoming[name];
      }
    }
  }
  if (reply.full) {
    // This was everything we have, so anything else isn't ours any more.
    const had = new Set(reply.items.map((item) => item.id));
    state.items = state.items.filter((item) => isUnsent(item) || had.has(item.id));
  }
  // Forget what is deleted, and what was inside it, once the server knows.
  const kept = itemsById();
  state.items = state.items.filter((item) => isUnsent(item) || depthOf(item, kept) !== -1);
  state.rev = reply.rev;
  if (findList(listToShow)) {
    state.current = listToShow;
    listToShow = '';
  }
  checkCurrent();
}

// The server's database was replaced by an older copy. Give it back everything it
// may have lost, but leave other people's lists to their owners.
function sendAllAgain() {
  for (const item of state.items) {
    const othersList = item.parent === state.home && !isMine(item);
    if (item.id === state.home || othersList || item.deleted) {
      continue;
    }
    // This takes the fields named on the left out of a copy, and leaves the rest.
    const { id, owner, code, people, unsent, deleted, ...fields } = item;
    item.unsent = { ...fields, ...unsent };
  }
}

// The first sync tells us the id of our Home. Until then it is '', which is what
// the lists from an older page have as their parent.
function setHome(id) {
  for (const item of state.items) {
    if (item.parent === state.home && item.id !== id) {
      item.parent = id;
      if ('parent' in item.unsent) {
        item.unsent.parent = id;
      }
    }
  }
  state.home = id;
}

// ---- Drawing the page ----

// Redraws everything from `state`. Nothing else decides what the lists show.
function render() {
  const signedIn = Boolean(state.user && !needsSignIn);
  if (panel === 'share' && !findList(panelListId)) {
    panel = ''; // the list was deleted, or isn't shared with us any more
  }
  $('app').hidden = !signedIn || panel !== '';
  $('list-form').hidden = !signedIn || panel !== 'list';
  $('share-form').hidden = !signedIn || panel !== 'share';
  $('find-form').hidden = !signedIn || panel !== 'find';
  $('lists').hidden = !signedIn;
  $('all-lists').hidden = !signedIn || panel !== '';
  // style.css uses this class on narrow screens only.
  document.querySelector('main').classList.toggle('choosing', signedIn && choosingList);
  $('waiting').hidden = !signedIn || waiting === 0 || panel === 'find';
  $('sign-in').hidden = !needsSignIn;
  $('insecure').hidden = window.isSecureContext;
  const list = findList(state.current);
  $('list-header').hidden = signedIn && panel !== ''; // the forms have their own titles
  $('edit-list').hidden = !signedIn || !list || !isMine(list); // only the owner may
  $('share-list').hidden = !signedIn || !list;
  $('shared-note').hidden = !signedIn || !list || (isMine(list) && list.people.length === 0);
  $('title').textContent = signedIn && list ? list.title : 'To-Do';
  if (!signedIn) {
    $('count').textContent = '';
    return;
  }

  renderListButtons();
  $('waiting').textContent = waiting === 1
    ? 'A list has been shared with you. Find it'
    : waiting + ' lists have been shared with you. Find them';
  if (list) {
    $('shared-note').textContent = isMine(list)
      ? 'Shared with ' + list.people.map((person) => person.name).join(', ')
      : 'Shared by ' + list.owner;
  }
  if (panel === 'share') {
    renderShareForm(findList(panelListId));
  }
  if (panel === 'find') {
    renderFoundLists();
  }

  const shown = list ? itemsIn(list.id) : [];
  $('open-list').replaceChildren();
  $('done-list').replaceChildren();
  let openCount = 0;
  let doneCount = 0;
  for (const item of shown) {
    if (item.doneAt) {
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

// Draws the button for each list, with a line such as "3 to do, from ann".
function renderListButtons() {
  // Redrawing replaces the buttons, so the keyboard focus has to be put back.
  const focusedId = document.activeElement ? document.activeElement.dataset.list : '';
  $('list-buttons').replaceChildren();
  for (const list of shownLists()) {
    const button = makeButton(list.title, () => showList(list.id));
    button.dataset.list = list.id;
    if (list.id === state.current) {
      button.setAttribute('aria-current', 'true');
    }
    const small = document.createElement('small');
    small.textContent = listDetails(list);
    button.append(small);
    const row = document.createElement('li');
    row.append(button);
    $('list-buttons').append(row);
    if (list.id === focusedId) {
      button.focus({ preventScroll: true });
    }
  }
  $('find-list').textContent = 'Find a list' + (waiting > 0 ? ' (' + waiting + ' new)' : '');
}

function listDetails(list) {
  const openItems = itemsIn(list.id).filter((item) => !item.doneAt);
  const count = openItems.length > 0 ? openItems.length + ' to do' : 'Nothing to do';
  if (!isMine(list)) {
    return count + ', from ' + list.owner;
  }
  return count + (list.people.length > 0 ? ', shared' : '');
}

function makeButton(text, whenClicked) {
  const button = document.createElement('button');
  button.type = 'button';
  button.textContent = text;
  button.addEventListener('click', whenClicked);
  return button;
}

// Makes a row with a name, a smaller line below it, and maybe a button.
function makeNameRow(name, details, button) {
  const row = document.createElement('li');
  row.className = 'person';
  const text = document.createElement('span');
  const small = document.createElement('small');
  small.textContent = details;
  text.append(name, small);
  row.append(text);
  if (button) {
    button.className = 'quiet';
    row.append(button);
  }
  return row;
}

function renderShareForm(list) {
  const mine = isMine(list);
  $('share-title').textContent = 'Share ' + list.title;
  $('share-code').hidden = list.people.length === 0;
  const code = document.createElement('strong');
  code.textContent = list.code;
  $('share-code').replaceChildren('Code: ', code);
  $('leave-list').hidden = mine;

  $('share-people').replaceChildren();
  if (!mine) {
    $('share-people').append(makeNameRow(list.owner, 'Owner', null));
  }
  for (const person of list.people) {
    const addedByMe = person.addedBy === state.user && person.name !== state.user;
    let button = null;
    if (mine || addedByMe) {
      button = makeButton('Remove', () => removePerson(list.id, person.name));
      button.setAttribute('aria-label', 'Remove ' + person.name);
    }
    const details = person.addedBy === list.owner ? '' : 'Added by ' + person.addedBy;
    $('share-people').append(makeNameRow(person.name, details, button));
  }
}

function renderFoundLists() {
  $('found-lists').replaceChildren();
  $('found-none').hidden = foundLists === null || foundLists.length > 0;
  $('found-none').textContent = foundText
    ? 'No list shared with you has that name or code. Its owner has to share it with you first.'
    : 'Nobody has shared a list with you yet.';
  if (foundLists === null) {
    return; // still searching
  }
  for (const found of foundLists) {
    const button = found.added
      ? makeButton('Open', () => showList(found.id))
      : makeButton('Add', () => addFoundList(found.id));
    button.setAttribute('aria-label', button.textContent + ' ' + found.name);
    const owner = found.owner === state.user ? 'Yours' : 'From ' + found.owner;
    $('found-lists').append(makeNameRow(found.name, owner + ', code ' + found.code, button));
  }
}

function savedText() {
  if (outdated) {
    return 'There is a new version of this app. Reload the page to use it.';
  }
  if (offline) {
    return hasUnsent() ? 'Offline. Your changes will be sent later.' : 'Offline.';
  }
  return hasUnsent() ? 'Saving\u2026' : 'Saved. Signed in as ' + state.user;
}

// Makes the page elements for one to-do: checkbox, text and delete button.
function makeRow(item) {
  const row = document.createElement('li');
  row.dataset.id = item.id;
  row.className = item.doneAt ? 'done' : '';

  const checkArea = document.createElement('label');
  checkArea.className = 'check';
  const box = document.createElement('input');
  box.type = 'checkbox';
  box.checked = item.doneAt > 0;
  box.setAttribute('aria-label', item.title);
  box.addEventListener('change', () => toggleItem(item.id));
  checkArea.append(box);

  const remove = document.createElement('button');
  remove.type = 'button';
  remove.className = 'remove';
  remove.textContent = '\u00d7';
  remove.title = 'Delete';
  remove.setAttribute('aria-label', 'Delete: ' + item.title);
  remove.addEventListener('click', () => deleteItem(item.id));

  const text = item.id === editingId ? makeEditBox(item) : makeTextButton(item);
  row.append(checkArea, text, remove);
  return row;
}

function makeTextButton(item) {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'text';
  button.textContent = item.title;
  button.title = 'Edit';
  button.setAttribute('aria-label', 'Edit: ' + item.title);
  button.addEventListener('click', () => startEdit(item.id));
  return button;
}

function makeEditBox(item) {
  const box = document.createElement('input');
  box.type = 'text';
  box.className = 'edit';
  box.value = item.title;
  box.maxLength = 500;
  box.enterKeyHint = 'done';
  box.setAttribute('aria-label', 'Edit to-do');
  box.addEventListener('keydown', (event) => {
    if (event.isComposing) {
      return; // Enter is choosing a character, as in Japanese typing
    }
    if (event.key === 'Enter') {
      // Without this, the same key press also lands on the text button, which gets
      // the focus next, and that opens the edit box again.
      event.preventDefault();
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

// ---- Changing lists ----

function showList(id) {
  state.current = id;
  checkCurrent(); // in case it has gone meanwhile
  panel = '';
  choosingList = false;
  showProblem('');
  saveState();
  render();
  window.scrollTo(0, 0);
  // Only one of these two is on the screen, and focusing a hidden one does nothing.
  $('all-lists').focus({ preventScroll: true });
  focusCurrentList();
}

// Shows all lists. Only phones have the button for this, see style.css.
function chooseList() {
  choosingList = true;
  render();
  window.scrollTo(0, 0);
  focusCurrentList();
}

function focusCurrentList() {
  const button = currentListButton();
  if (button) {
    button.focus({ preventScroll: true });
    scrollToCurrentList();
  }
}

function currentListButton() {
  return document.querySelector('#list-buttons [aria-current]');
}

// There can be more lists than fit on the screen.
function scrollToCurrentList() {
  currentListButton().scrollIntoView({ block: 'nearest' });
}

// Opens the form for the list with this id, or for a new list if it is ''.
function openListForm(id) {
  const list = findList(id);
  openPanel('list', id);
  $('list-form-title').textContent = list ? 'Edit list' : 'New list';
  $('list-name').value = list ? list.title : '';
  $('rule-remove').checked = Boolean(list && list.newItems === 'delete');
  $('rule-keep').checked = !$('rule-remove').checked;
  $('save-list').textContent = list ? 'Save' : 'Create list';
  const shared = Boolean(list && list.people.length > 0);
  $('delete-list').hidden = !list || shared || isLastOwnList(list);
  $('delete-note').hidden = !shared;
  render();
  $('list-name').focus();
}

// Which form shows is decided in render, from `panel`.
function openPanel(name, listId) {
  panel = name;
  panelListId = listId;
  choosingList = false;
  showProblem('');
}

function closePanel() {
  panel = '';
  showProblem('');
  render();
}

function saveListForm() {
  const name = $('list-name').value.trim();
  if (!name) {
    $('list-name').value = ''; // spaces only
    $('list-name').focus();
    return;
  }
  const rule = $('rule-remove').checked ? 'delete' : 'done';
  const list = findList(panelListId);
  if (list) {
    if (list.title !== name) {
      change(list, { title: name });
    }
    if (list.newItems !== rule) {
      setRule(list, rule);
    }
  } else if (!panelListId) {
    const added = newItem(state.home, name, 'none', rule);
    state.items.push(added);
    state.current = added.id;
  }
  // Otherwise another device deleted the list while the form was open.
  panel = '';
  dataChanged();
  scrollToCurrentList();
  $('new-item').focus();
}

// The rule for new items is the list's. The items it already has each have their
// own, and follow along.
function setRule(list, rule) {
  change(list, { newItems: rule });
  for (const item of itemsIn(list.id)) {
    if (item.whenDone !== 'none') {
      change(item, { whenDone: rule });
    }
  }
}

function deleteList(id) {
  const list = findList(id);
  if (!list || list.people.length > 0 || isLastOwnList(list)) {
    closePanel(); // it changed on another device while the form was open
    return;
  }
  // Only the list is marked as deleted. What is inside it goes along, and comes
  // back with it.
  const gone = { deleted: true };
  const steps = [undoStep(list, gone)];
  for (const item of itemsIn(id)) {
    steps.push(undoStep(item, {}));
  }
  change(list, gone);
  checkCurrent();
  panel = '';
  dataChanged();
  offerUndo('Deleted ' + list.title, steps);
}

// ---- Sharing lists ----

// Sharing is decided on the server, so unlike the rest of the app it needs a
// connection. Each of these asks the server, then syncs to get the result.
async function askAndSync(action, body) {
  const reply = await ask(action, body);
  showProblem(reply.error);
  sync();
  return !reply.error;
}

function openShareForm() {
  openPanel('share', state.current);
  $('share-name').value = '';
  render();
}

async function sharePerson() {
  const id = panelListId;
  const name = $('share-name').value.trim();
  if (!name) {
    $('share-name').focus();
    return;
  }
  if (isUnsent(findList(id))) {
    await sync(); // a new list has to reach the server first
  }
  const list = findList(id);
  if (!list || isUnsent(list)) {
    showProblem('not_saved');
    return;
  }
  if (await askAndSync('share', { list: id, name: name })) {
    $('share-name').value = '';
  }
}

function removePerson(listId, name) {
  askAndSync('unshare', { list: listId, name: name });
}

// The list goes away when the sync finds that it isn't ours any more.
async function leaveList() {
  if (await askAndSync('unshare', { list: panelListId, name: state.user })) {
    closePanel();
  }
}

// Starts with an empty search, which finds everything that is shared with us.
function openFindForm() {
  openPanel('find', '');
  $('find-text').value = '';
  searchLists();
  $('find-text').focus();
}

async function searchLists() {
  foundText = $('find-text').value.trim();
  foundLists = null;
  showProblem('');
  render();
  const reply = await ask('find', { text: foundText });
  if (reply.error) {
    showProblem(reply.error);
    return;
  }
  foundLists = reply.lists;
  render();
}

async function addFoundList(id) {
  listToShow = id;
  if (await askAndSync('add', { list: id })) {
    closePanel();
  }
}

// ---- Changing items ----

function toggleItem(id) {
  const item = findItem(id);
  if (!item) {
    return;
  }
  if (item.whenDone === 'delete' && !item.doneAt) {
    changeAll('Checked off', [item], { doneAt: Date.now(), deleted: true });
    return;
  }
  change(item, { doneAt: item.doneAt ? 0 : Date.now() });
  dataChanged();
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
  if (item && trimmed && trimmed !== item.title) {
    change(item, { title: trimmed });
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

function deleteItem(id) {
  const item = findItem(id);
  if (item) {
    changeAll('Deleted', [item], { deleted: true });
  }
}

// The checked items on the list that is showing.
function doneItems() {
  return itemsIn(state.current).filter((item) => item.doneAt);
}

// Changes some items in the same way, and offers Undo. `verb` is what the Undo bar
// says happened, such as 'Deleted'.
function changeAll(verb, items, fields) {
  const steps = items.map((item) => undoStep(item, fields));
  for (const item of items) {
    change(item, fields);
  }
  dataChanged();
  offerUndo(verb + ' ' + (items.length === 1 ? items[0].title : items.length + ' items'), steps);
}

// ---- Undo ----

// Call this before a change. It remembers what is in the fields that will change,
// and keeps a copy of the item for when it has been forgotten by the time of the
// Undo, because the server knew that it was deleted.
function undoStep(item, fields) {
  const back = {};
  for (const name in fields) {
    back[name] = item[name];
  }
  return { copy: copyOf(item), back: back };
}

function offerUndo(text, steps) {
  undoSteps = steps;
  $('undo-text').textContent = text;
  $('undo-bar').hidden = false;
  clearTimeout(undoTimer);
  undoTimer = setTimeout(hideUndo, UNDO_MS);
}

function hideUndo() {
  clearTimeout(undoTimer);
  undoSteps = [];
  $('undo-bar').hidden = true;
}

// Undo is one more change, like any other.
function undo() {
  for (const step of undoSteps) {
    let item = findItem(step.copy.id);
    if (!item) {
      item = step.copy;
      item.unsent = {}; // or it wouldn't have been forgotten
      state.items.push(item);
    }
    change(item, step.back);
  }
  const first = undoSteps[0].copy;
  if (first.parent === state.home) {
    state.current = first.id; // it was a list
  }
  hideUndo();
  dataChanged();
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
  if (hasUnsent()) {
    await sync();
  }
  let reply = { error: 'unreachable' };
  if (!hasUnsent()) {
    reply = await ask('sign-out', {});
  }
  if (reply.error) {
    $('saved').textContent = 'You need a connection to sign out.';
    return;
  }
  hideUndo();
  panel = '';
  choosingList = false;
  waiting = 0;
  state = emptyState(); // leave no copy of the lists in this browser
  needsSignIn = true;
  saveState();
  render();
  $('name').focus();
}

// ---- Setup: say which function runs for which event ----

$('add-form').addEventListener('submit', (event) => {
  event.preventDefault(); // stop the browser from loading a new page
  const title = $('new-item').value.trim();
  const list = findList(state.current);
  if (title && list) {
    state.items.push(newItem(list.id, title, list.newItems, 'done'));
    dataChanged();
    $('new-item').value = '';
  }
  $('new-item').focus();
});

$('clear-done').addEventListener('click', () => changeAll('Deleted', doneItems(), { deleted: true }));
$('uncheck-all').addEventListener('click', () => changeAll('Unchecked', doneItems(), { doneAt: 0 }));
$('undo').addEventListener('click', undo);

$('all-lists').addEventListener('click', chooseList);
$('new-list').addEventListener('click', () => openListForm(''));
$('find-list').addEventListener('click', openFindForm);
$('edit-list').addEventListener('click', () => openListForm(state.current));
$('cancel-list').addEventListener('click', closePanel);
$('delete-list').addEventListener('click', () => deleteList(panelListId));
$('list-form').addEventListener('submit', (event) => {
  event.preventDefault();
  saveListForm();
});

$('share-list').addEventListener('click', openShareForm);
$('close-share').addEventListener('click', closePanel);
$('leave-list').addEventListener('click', leaveList);
$('share-form').addEventListener('submit', (event) => {
  event.preventDefault();
  sharePerson();
});

$('waiting').addEventListener('click', openFindForm);
$('close-find').addEventListener('click', closePanel);
$('find-form').addEventListener('submit', (event) => {
  event.preventDefault();
  searchLists();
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
  const oldCurrent = state.current;
  state = loadState();
  if (findList(oldCurrent)) {
    state.current = oldCurrent; // each tab can show a different list
  }
  if (state.user !== oldUser) {
    needsSignIn = !state.user;
    editingId = '';
    panel = '';
    choosingList = false;
    waiting = 0;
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
