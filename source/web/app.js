'use strict';

// The server keeps the lists. This browser keeps a copy so the app opens at once
// and works offline. A changed list or item is "dirty" until the server has it.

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
  signed_out: 'You are signed out. Sign in again.',
  unknown_person: 'Nobody with that name has signed in to this app yet. Check the spelling.',
  own_name: 'That is your own name. The list is already yours.',
  no_list: 'You can\u2019t do that any more, because this list has changed.',
  not_saved: 'This list isn\u2019t saved on the server yet. Check your connection and try again.',
  unreachable: 'Can\u2019t reach the server. Check your connection and try again.',
};

// The app's data. `state` is the part that is saved in the browser:
//   user     the signed-in name, or '' for nobody
//   rev      the newest server revision this browser has
//   current  the id of the list on the screen, or '' before the first sync
//   lists    see newList
//   items    the to-dos of all lists together, see newItem
let state = loadState();

let needsSignIn = false;
let firstTime = false; // the sign-in form is asking for a new password
let offline = false;
let editingId = ''; // the id of the to-do being edited, or ''
let panel = ''; // the form that covers the to-dos: 'list', 'share', 'find' or ''
let panelListId = ''; // the id of the list in that form, or '' for a new one
let choosingList = false; // a phone is showing all lists instead of one
let foundLists = null; // the lists found by the last search, or null while it runs
let foundText = ''; // what that search was for
let waiting = 0; // how many lists others have shared with us that we haven't added
let listToShow = ''; // the id of a list to show as soon as the server has sent it
let undoItems = []; // copies of items as they were before the last change
let undoList = null; // a copy of the list that was just deleted, if one was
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
  return { user: '', rev: 0, current: '', lists: [], items: [] };
}

function loadState() {
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY));
    if (saved && Array.isArray(saved.items)) {
      addMissingParts(saved);
      return saved;
    }
  } catch {
    // Storage is off or unreadable. The server has the list.
  }
  return emptyState();
}

// Data saved by the version with only one list has no lists in it. Until the
// server has said which lists there are, every item gets list '', which is what
// the page shows. Revision 0 asks the server for everything.
//
// Data from before sharing has no owners, and no `extra` on the items.
function addMissingParts(saved) {
  if (!saved.lists) {
    saved.lists = [];
    saved.current = '';
    saved.rev = 0;
    for (const item of saved.items) {
      item.list = '';
    }
  }
  for (const list of saved.lists) {
    if (!list.people) {
      list.owner = saved.user;
      list.code = '';
      list.people = [];
    }
  }
  for (const item of saved.items) {
    if (!item.extra) {
      item.extra = {};
    }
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

function newList(name, removeDone) {
  return {
    id: newId(),
    name: name,
    removeDone: removeDone, // checking an item off removes it
    deleted: false,
    created: Date.now(), // milliseconds since 1970
    owner: state.user,
    code: '', // the server makes one when the list is first shared
    people: [], // the names of the others it is shared with
    dirty: newId(), // '' once the server has this version
  };
}

function newItem(text) {
  return {
    id: newId(),
    list: state.current,
    text: text,
    done: false,
    deleted: false,
    created: Date.now(),
    extra: {}, // room for later, such as a longer note
    dirty: newId(),
  };
}

// Makes a second object with the same fields. `...` means "all fields of".
function copyOf(thing) {
  return { ...thing };
}

// Call this after changing a list or an item. The new mark differs from the last
// one, so that sync can tell if it changed again while a request was on its way.
function markDirty(thing) {
  thing.dirty = newId();
}

function hasDirty() {
  return state.lists.some((list) => list.dirty) || state.items.some((item) => item.dirty);
}

function findItem(id) {
  return state.items.find((item) => item.id === id);
}

// Finds a list that isn't deleted, or gives undefined.
function findList(id) {
  return state.lists.find((list) => list.id === id && !list.deleted);
}

function isMine(list) {
  return list.owner === state.user;
}

// Our last own list has to stay, so that there is always one to put things on.
function isLastOwnList(list) {
  return isMine(list) && shownLists().filter(isMine).length === 1;
}

// The lists to show, oldest first.
function shownLists() {
  const shown = state.lists.filter((list) => !list.deleted);
  shown.sort((a, b) => a.created - b.created || (a.id < b.id ? -1 : 1));
  return shown;
}

// If the list on the screen is gone, shows the first one.
function checkCurrent() {
  if (!findList(state.current)) {
    const lists = shownLists();
    state.current = lists.length > 0 ? lists[0].id : '';
  }
}

// Call this after changing a list or its items.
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
  const sentLists = user ? copyDirty(state.lists) : [];
  // An item can't arrive before its list, so a full load of lists goes alone.
  const sentItems = user && sentLists.length < MAX_CHANGES ? copyDirty(state.items) : [];
  const reply = await ask('sync', {
    user: user,
    since: state.rev,
    lists: sentLists,
    changes: sentItems,
  });

  // The app kept running during that await, so things may have changed.
  syncing = false;
  if (state.user !== user) {
    return; // signed in or out meanwhile
  }

  offline = false;
  if (!reply.error) {
    state.user = reply.user;
    waiting = reply.waiting;
    mergeReply(reply, sentLists, sentItems);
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
  if (syncAgain || (!reply.error && hasDirty())) {
    syncSoon();
  }
}

// Copies what has to be sent, but no more than fits in one request.
function copyDirty(things) {
  return things.filter((thing) => thing.dirty).slice(0, MAX_CHANGES).map(copyOf);
}

function mergeReply(reply, sentLists, sentItems) {
  if (reply.rev < state.rev) {
    // The server's database was replaced by an older copy. Send it everything,
    // but leave other people's lists to their owners.
    state.lists.filter(isMine).forEach(markDirty);
    state.items.forEach(markDirty);
  }
  // Deleting a list is final, even if we changed it at the same time.
  for (const incoming of reply.lists) {
    const list = findList(incoming.id);
    if (list && incoming.deleted) {
      list.dirty = '';
    }
  }
  mergeInto(state.lists, sentLists, reply.lists);
  mergeInto(state.items, sentItems, reply.items);

  // Forget what is deleted once the server knows about it, and items whose list
  // is gone.
  state.lists = state.lists.filter((list) => list.dirty || !list.deleted);
  // `mine` names all our lists. Any other list isn't shared with us any more.
  state.lists = state.lists.filter((list) => list.dirty || reply.mine.includes(list.id));
  state.items = state.items.filter((item) => item.dirty || !item.deleted);
  state.items = state.items.filter((item) => item.list === '' || findList(item.list));
  state.rev = reply.rev;
  if (findList(listToShow)) {
    state.current = listToShow;
    listToShow = '';
  }
  checkCurrent();
}

// Works on lists and on items, because both have `id` and `dirty`.
function mergeInto(ours, sent, newer) {
  // The server has what we sent, unless it changed again since.
  for (const copy of sent) {
    const thing = ours.find((other) => other.id === copy.id);
    if (thing && thing.dirty === copy.dirty) {
      thing.dirty = '';
    }
  }
  // Take the server's version of everything we haven't changed ourselves.
  for (const incoming of newer) {
    incoming.dirty = '';
    const index = ours.findIndex((thing) => thing.id === incoming.id);
    if (index === -1) {
      ours.push(incoming);
    } else if (!ours[index].dirty) {
      ours[index] = incoming;
    }
  }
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
  $('title').textContent = signedIn && list ? list.name : 'To-Do';
  if (!signedIn) {
    $('count').textContent = '';
    return;
  }

  renderListButtons();
  $('waiting').textContent = waiting === 1
    ? 'A list has been shared with you. Find it'
    : waiting + ' lists have been shared with you. Find them';
  if (list) {
    $('share-list').textContent = isMine(list) ? 'Share' : 'Sharing';
    $('shared-note').textContent = isMine(list)
      ? 'Shared with ' + list.people.join(', ')
      : 'Shared by ' + list.owner;
  }
  if (panel === 'share') {
    renderShareForm(findList(panelListId));
  }
  if (panel === 'find') {
    renderFoundLists();
  }

  const shown = state.items.filter((item) => item.list === state.current && !item.deleted);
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

// Draws the button for each list, with a line such as "3 to do, from ann".
function renderListButtons() {
  // Redrawing replaces the buttons, so the keyboard focus has to be put back.
  const focusedId = document.activeElement ? document.activeElement.dataset.list : '';
  $('list-buttons').replaceChildren();
  for (const list of shownLists()) {
    const button = makeButton(list.name, () => showList(list.id));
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
  const openItems = state.items.filter((item) => item.list === list.id && !item.done && !item.deleted);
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
  $('share-title').textContent = (mine ? 'Share ' : 'Sharing of ') + list.name;
  $('share-code').hidden = list.people.length === 0;
  const code = document.createElement('strong');
  code.textContent = list.code;
  $('share-code').replaceChildren('Code: ', code);
  $('share-add').hidden = !mine;
  $('leave-list').hidden = mine;

  $('share-people').replaceChildren();
  if (!mine) {
    $('share-people').append(makeNameRow(list.owner, 'Owner', null));
  }
  for (const name of list.people) {
    let button = null;
    if (mine) {
      button = makeButton('Remove', () => removePerson(list.id, name));
      button.setAttribute('aria-label', 'Remove ' + name);
    }
    $('share-people').append(makeNameRow(name, '', button));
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
  if (offline) {
    return hasDirty() ? 'Offline. Your changes will be sent later.' : 'Offline.';
  }
  return hasDirty() ? 'Saving\u2026' : 'Saved. Signed in as ' + state.user;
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
  remove.addEventListener('click', () => deleteItems([item.id], 'Deleted'));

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
  $('list-name').value = list ? list.name : '';
  $('rule-remove').checked = Boolean(list && list.removeDone);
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
  const removeDone = $('rule-remove').checked;
  const list = findList(panelListId);
  if (list) {
    list.name = name;
    list.removeDone = removeDone;
    markDirty(list);
  } else if (!panelListId) {
    const added = newList(name, removeDone);
    state.lists.push(added);
    state.current = added.id;
  }
  // Otherwise another device deleted the list while the form was open.
  panel = '';
  dataChanged();
  scrollToCurrentList();
  $('new-item').focus();
}

function deleteList(id) {
  const list = findList(id);
  if (!list || list.people.length > 0 || isLastOwnList(list)) {
    closePanel(); // it changed on another device while the form was open
    return;
  }
  const listCopy = copyOf(list);
  const itemCopies = state.items.filter((item) => item.list === id && !item.deleted).map(copyOf);
  list.deleted = true;
  markDirty(list);
  state.items = state.items.filter((item) => item.list !== id); // the server does the same
  checkCurrent();
  panel = '';
  dataChanged();
  offerUndo('Deleted ' + list.name, itemCopies, listCopy);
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
  if (findList(id).dirty) {
    await sync(); // a new list has to reach the server first
  }
  const list = findList(id);
  if (!list || list.dirty) {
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
  const list = findList(item.list);
  if (list && list.removeDone && !item.done) {
    deleteItems([id], 'Checked off');
    return;
  }
  item.done = !item.done;
  markDirty(item);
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

// `verb` is what the Undo bar says happened, such as 'Deleted'.
function deleteItems(ids, verb) {
  const copies = [];
  for (const id of ids) {
    const item = findItem(id);
    if (item && !item.deleted) {
      copies.push(copyOf(item));
      item.deleted = true;
      markDirty(item);
    }
  }
  if (copies.length === 0) {
    return;
  }
  dataChanged();
  offerUndo(verb + ' ' + (copies.length === 1 ? copies[0].text : copies.length + ' items'), copies, null);
}

// The ids of the checked items on the list that is showing.
function doneIds() {
  return state.items
    .filter((item) => item.list === state.current && item.done && !item.deleted)
    .map((item) => item.id);
}

function uncheckAll() {
  const copies = [];
  for (const id of doneIds()) {
    const item = findItem(id);
    copies.push(copyOf(item));
    item.done = false;
    markDirty(item);
  }
  dataChanged();
  offerUndo('Unchecked ' + (copies.length === 1 ? copies[0].text : copies.length + ' items'), copies, null);
}

// ---- Undo ----

// `items` are copies from before the change. `list` is a copy too, or null.
function offerUndo(text, items, list) {
  undoItems = items;
  undoList = list;
  $('undo-text').textContent = text;
  $('undo-bar').hidden = false;
  clearTimeout(undoTimer);
  undoTimer = setTimeout(hideUndo, UNDO_MS);
}

function hideUndo() {
  clearTimeout(undoTimer);
  undoItems = [];
  undoList = null;
  $('undo-bar').hidden = true;
}

function undo() {
  if (undoList) {
    // Deleting a list is final on the server, so it comes back under a new id.
    undoList.id = newId();
    markDirty(undoList);
    state.lists.push(undoList);
    state.current = undoList.id;
    for (const item of undoItems) {
      item.list = undoList.id;
    }
  }
  for (const item of undoItems) {
    markDirty(item);
    state.items = state.items.filter((other) => other.id !== item.id);
    state.items.push(item);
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
  if (hasDirty()) {
    await sync();
  }
  let reply = { error: 'unreachable' };
  if (!hasDirty()) {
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
  const text = $('new-item').value.trim();
  if (text) {
    state.items.push(newItem(text));
    dataChanged();
    $('new-item').value = '';
  }
  $('new-item').focus();
});

$('clear-done').addEventListener('click', () => deleteItems(doneIds(), 'Deleted'));
$('uncheck-all').addEventListener('click', uncheckAll);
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
