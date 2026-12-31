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
const SYNC_EVERY_MS = 30000; // in case the signals from the server don't get through
const SILENCE_MS = 12000; // the server sends something every 5 seconds, see live.go
const CHECK_STREAM_MS = 3000;
const SYNC_DELAY_MS = 300;
const ASK_LIMIT_MS = 20000; // give up on a request after this
const MAX_CHANGES = 200; // the most the server takes at once
const MAX_SEND = 700000; // the same in characters, see maxBody in server.go
const MAX_TITLE = 500; // the longest title the server takes, see items.go
const MAX_NOTE = 10000; // the longest note, also in index.html
const MAX_IMPORT = 1000; // the most items in one imported list
const MAX_KEEP = 25000; // the most items in one import from Google Keep
const MAX_IMPORT_DEPTH = 40; // a little less than maxDepth in items.go

// The colors and icons to choose from. The server stores the word or the emoji and
// doesn't know this list. style.css has what each color looks like.
const COLORS = ['red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'brown', 'gray'];
const ICONS = {
  '🛒': 'Groceries', '🍽️': 'Meals', '🍳': 'Recipes', '🏠': 'Home',
  '🧹': 'Chores', '🔧': 'Repairs', '🌱': 'Garden', '🚗': 'Car',
  '💼': 'Work', '🏫': 'School', '🤖': 'Robotics', '📚': 'Books',
  '🎬': 'Movies', '🎵': 'Music', '🎮': 'Games', '🎁': 'Gifts',
  '🎄': 'Christmas', '🎂': 'Birthdays', '✈️': 'Travel', '🧳': 'Packing',
  '⛺': 'Camping', '🏃': 'Exercise', '💊': 'Health', '🐾': 'Pets',
  '👪': 'Family', '💰': 'Money', '💡': 'Ideas', '📅': 'Dates',
  '📌': 'Important', '⭐': 'Favorites', '❤️': 'Heart',
};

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
  cannot_move: 'Only its owner can move that there.',
  no_list: 'You can\u2019t do that any more, because this list has changed.',
  not_saved: 'This list isn\u2019t saved on the server yet. Check your connection and try again.',
  no_keep_notes: 'There are no Google Keep notes in there. Choose the zip file from Google Takeout, or the .json files in its Keep folder.',
  bad_zip: 'That zip file can\u2019t be read. Unpack it, and choose the .json files in its Keep folder.',
  one_file: 'Choose one text file at a time.',
  not_text: 'That file isn\u2019t plain text, or it is too big. If it is a document, copy its text and paste it here.',
  unreachable: 'Can\u2019t reach the server. Check your connection and try again.',
};

// The app's data. `state` is the part that is saved in the browser:
//   user     the signed-in name, or '' for nobody
//   rev      the number of the newest change this browser has
//   home     the id of this person's top item, or '' before the first sync
//   current  the id of the item that is open, or '' before the first sync
//   unfolded a set of ids: { someId: true } means that item shows what is inside it
//   items    all items, lists too, in no particular order, see newItem
let state = loadState();

let needsSignIn = false;
let firstTime = false; // the sign-in form is asking for a new password
let offline = false;
let outdated = false; // the server is newer than this page
let panel = ''; // the form that covers the to-dos: 'edit', 'import', 'share', 'find' or ''
let panelItemId = ''; // the id of the item in that form, or '' for a new list
let editingId = ''; // the id of the item whose title is being edited, or ''
let noteItemId = ''; // the id of the item whose note is being written below its title, or ''
let arranging = false; // each row has a handle to move it by
let drag = null; // the row that is being dragged, see makeDraggable, or null
let choosingList = false; // a phone is showing all lists instead of one
let foundLists = null; // the lists found by the last search, or null while it runs
let foundText = ''; // what that search was for
let waiting = 0; // how many lists others have shared with us that we haven't added
let importFile = ''; // the name of the file that was chosen for an import, or ''
let importKeep = null; // what readKeep made of the chosen files, if they are from Google Keep
let importReading = 0; // counts how often files were chosen, see readImportFiles
let importName = ''; // the list name that the page filled in by itself, or ''
let listToShow = ''; // the id of a list to show as soon as the server has sent it
let undoSteps = []; // what Undo has to put back, see offerUndo
let undoShow = ''; // the id of an item that Undo should open again, or ''
let undoTimer = 0;
let copySaved = true; // the last saveState worked, so this browser has everything
let sendTotal = 0; // how many items there were to send, for the progress bar, or 0
let syncTimer = 0;
let syncing = false; // a request is on its way
let syncAgain = false; // something changed while it was
let stream = null; // the connection on which the server signals changes, or null
let lastHeard = 0; // when the last signal came, in milliseconds since 1970
let heardRev = 0; // the change number of a signal that came during a sync, or 0
let pressing = false; // a finger or mouse button is down
let pressTimer = 0; // runs for a moment after it went up, or 0
let redrawLater = false; // something changed while the page couldn't be redrawn

// Finds a part of the page by its id in index.html.
function $(id) {
  return document.getElementById(id);
}

// ---- Data ----

function emptyState() {
  return { user: '', rev: 0, home: '', current: '', unfolded: {}, items: [] };
}

function loadState() {
  // The first page of version 5 didn't save `unfolded`, so start with an empty
  // state and copy what was saved over it.
  const saved = Object.assign(emptyState(), readStorage(STORAGE_KEY));
  for (const item of saved.items) {
    item.color ??= ''; // pages before version 12 saved items without these two
    item.icon ??= '';  // `a ??= b` means: if a is undefined or null, set it to b
  }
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
    copySaved = true;
  } catch {
    // Browsers keep about 5 million characters for a page. The server still has the
    // list. Only the offline copy is missing, see savedText and warnBeforeLeaving.
    copySaved = false;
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
    color: '', // one of COLORS
    icon: '', // one of ICONS
    newItems: 'done',
    showSubtitles: false,
    extra: {},
    owner: owner,
    code: '', // the server makes one when the item is first shared
    people: [], // the others it is shared with, as { name, addedBy }
    unsent: {}, // the fields that the server doesn't have yet
    // `noteBefore` is here too while a changed note is in there. It is the note that
    // the change started from.
  };
}

// Makes an item at the top of another one. For a list, `whenDone` is 'none'.
function newItem(parent, title, whenDone, newItems) {
  const item = blankItem(newId(), state.user);
  change(item, {
    parent: parent,
    position: topOf(parent),
    title: title,
    whenDone: whenDone,
    newItems: newItems,
    created: Date.now(), // milliseconds since 1970
  });
  return item;
}

// What new items start with one level further down. The rule passes on to the next
// level, but dots stop here.
function settingBelow(setting) {
  return setting === 'none' ? 'done' : setting;
}

// The position that puts something above everything else in there.
function topOf(parent) {
  const positions = itemsIn(parent).map((item) => item.position);
  return Math.min(1, ...positions) - 1; // `...` passes each one as an argument
}

// Every change to an item goes through here, so that the server hears about it.
// Object.assign copies the fields of the second object into the first.
function change(item, fields) {
  if ('note' in fields && !('note' in item.unsent)) {
    item.noteBefore = item.note; // the server gets only the difference, see withNoteEdit
  }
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

// Drawing one list looks up thousands of items. Searching the whole array each time
// is slow when there are many, so this keeps a Map from the last call. Items are only
// ever added to the array, or it is replaced by a new one. So the Map is still right if
// it was made from the same array with the same length.
let foundIn = null; // the array that the Map was made from
let foundCount = 0; // its length at that time
let foundById = new Map();

function findItem(id) {
  if (foundIn !== state.items || foundCount !== state.items.length) {
    foundIn = state.items; // only copies the pointer, not the array
    foundCount = state.items.length;
    foundById = itemsById();
  }
  return foundById.get(id);
}

// ---- The tree ----

// Sorts all items by what they are inside. In the Map this returns, each id leads
// to an array with the items directly inside it, in their order. An item with
// nothing inside isn't in the Map at all.
function buildTree() {
  const tree = new Map();
  for (const item of state.items) {
    if (item.deleted || item.id === state.home) {
      continue;
    }
    if (!tree.has(item.parent)) {
      tree.set(item.parent, []);
    }
    tree.get(item.parent).push(item);
  }
  for (const inside of tree.values()) {
    inside.sort((a, b) => a.position - b.position || (a.id < b.id ? -1 : 1));
  }
  return tree;
}

// The items directly inside another one. Code that needs this for many items
// builds the tree once and looks in there.
function itemsIn(id) {
  return buildTree().get(id) || [];
}

// Everything inside an item, however deep. The function calls itself for each item
// that it finds, just as in C. It leaves out what others shared with us and we keep in
// there, because that isn't deleted along with it, but goes to our Home.
function branchOf(id, tree) {
  const found = [];
  for (const item of tree.get(id) || []) {
    if (!isSharedWithMe(item)) {
      found.push(item, ...branchOf(item.id, tree));
    }
  }
  return found;
}

// The item itself, the item it is inside, and so on, up to our Home. For something
// that was shared with us it ends there, because where we keep it is our business
// and not a part of the list.
function pathUp(item) {
  const path = [];
  while (item && path.length < 100) {
    path.push(item);
    item = isSharedWithMe(item) ? null : findItem(item.parent);
  }
  return path;
}

// Whether an item is somewhere inside another one, or is that one, as this page shows
// it. Unlike pathUp, this goes on past the lists that others shared with us.
function isWithin(item, outer) {
  for (let steps = 0; item && steps < 100; steps++) {
    if (item === outer) {
      return true;
    }
    item = findItem(item.parent);
  }
  return false;
}

// Finds an item that can be opened, or gives undefined.
function findShown(id) {
  const item = findItem(id);
  return item && id !== state.home && depthOf(item, itemsById()) !== -1 ? item : undefined;
}

// If the open item is gone, opens the first list.
function checkCurrent() {
  if (!findShown(state.current)) {
    const lists = itemsIn(state.home);
    state.current = lists.length > 0 ? lists[0].id : '';
  }
}

// ---- Who may do what ----

// The server has the last word on all of this, see mayChange in items.go. These
// keep the page from offering what the server would refuse.

function isMine(item) {
  return item.owner === state.user;
}

// Whether the item itself was shared with us, and not something it is inside.
function isSharedWithMe(item) {
  return item.people.some((person) => person.name === state.user);
}

// A list belongs to its owner. It is anything that is shared by itself, or that
// has no checkbox and other items inside.
function isList(item) {
  const isInside = (other) => other.parent === item.id && !other.deleted;
  return item.people.length > 0 || (item.whenDone === 'none' && state.items.some(isInside));
}

function mayEdit(item) {
  return pathUp(item).some(isMine) || !isList(item);
}

// Our last own list has to stay, so that there is always one to put things on.
function isLastOwnList(item) {
  return item.parent === state.home && isMine(item) &&
    itemsIn(state.home).filter(isMine).length === 1;
}

function mayDelete(item) {
  return mayEdit(item) && item.people.length === 0 && !isLastOwnList(item);
}

// Whether an item may go inside another one.
function mayMove(item, target) {
  const from = pathUp(item);
  const to = pathUp(target);
  if (isWithin(target, item)) {
    return false; // it would be inside itself
  }
  if (isSharedWithMe(item)) {
    return !to.some(isSharedWithMe); // we can keep it anywhere among our own
  }
  if (!mayEdit(item)) {
    return false;
  }
  // Only its owner may take something out of the list it is shared through.
  return from.some(isMine) || from[from.length - 1] === to[to.length - 1];
}

// The names of the other people who see what is inside this item.
function othersOn(item) {
  const names = new Set(); // a Set keeps only one of each
  for (const part of pathUp(item)) {
    if (part.people.length > 0) {
      names.add(part.owner);
      for (const person of part.people) {
        names.add(person.name);
      }
    }
  }
  names.delete(state.user);
  return [...names];
}

// The people who don't see an item now, but would if it were in that place. For a
// new list there is no item yet. Nobody else sees where we keep something that was
// shared with us.
function newViewers(item, place) {
  if (item && isSharedWithMe(item)) {
    return [];
  }
  const now = item ? othersOn(item) : [];
  return othersOn(place).filter((name) => !now.includes(name));
}

// ---- Saving ----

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

function syncSoon(delay = SYNC_DELAY_MS) { // a default value, as in C++
  clearTimeout(syncTimer);
  syncTimer = setTimeout(sync, delay);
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
    changes: sent.map(withNoteEdit),
  });

  // The app kept running during that await, so things may have changed.
  syncing = false;
  const missed = heardRev; // someone else's change, maybe too late for this reply
  heardRev = 0;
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

  showSending(); // even if redraw has to wait
  redraw();
  checkStream();
  if (sent.length > 0 && !reply.error && hasUnsent()) {
    syncSoon(0); // a big import takes many requests, so don't pause between them
  } else if (syncAgain || (!reply.error && (hasUnsent() || missed > state.rev))) {
    syncSoon();
  }
}

// Shows how much of a big import has reached the server. Anything that fits in one
// request is too quick for a progress bar.
function showSending() {
  const left = state.items.filter(isUnsent).length;
  sendTotal = left === 0 ? 0 : Math.max(sendTotal, left);
  const signedIn = Boolean(state.user && !needsSignIn);
  $('sending').hidden = !signedIn || sendTotal <= MAX_CHANGES;
  const sent = sendTotal - left;
  $('sending-bar').max = sendTotal || 1; // the browser draws value / max
  $('sending-bar').value = sent;
  // toLocaleString writes 9173 as 9,173, or as the browser's language has it.
  $('sending-text').textContent = offline
    ? 'No connection. ' + left.toLocaleString() + ' items still have to be saved.'
    : 'Saving ' + sent.toLocaleString() + ' of ' + sendTotal.toLocaleString() + ' items. Keep this page open.';
}

// Keeps a connection to the server open while the page is showing. On it the server
// says at once when anyone changes something. After a lost connection, an
// EventSource tries again by itself. That can fail, and a connection can also die
// without anyone noticing, so this runs every few seconds to look after it.
function checkStream() {
  const wanted = state.user !== '' && !needsSignIn && !document.hidden;
  const dead = stream !== null &&
    (stream.readyState === EventSource.CLOSED || Date.now() - lastHeard > SILENCE_MS);
  if (stream && (dead || !wanted)) {
    stream.close();
    stream = null;
  }
  if (wanted && !stream) {
    lastHeard = Date.now();
    stream = new EventSource('api/live');
    stream.addEventListener('message', hearSignal);
    // This sync finds out what is wrong: no connection, or not signed in any more.
    stream.addEventListener('error', () => {
      if (!offline) {
        sync();
      }
    });
  }
}

// A signal holds the number of the newest change on the server. The first one comes
// as soon as the connection is open, so this also catches up after a lost one.
function hearSignal(event) {
  const rev = Number(event.data);
  lastHeard = Date.now();
  if (syncing) {
    heardRev = rev; // it may be our own change, so see what the reply brings
  } else if (rev !== state.rev || offline || hasUnsent()) {
    sync();
  }
}

// Each change is an item's id and its unsent fields, but no more than fit in one
// request. An item can't arrive before the one it is inside, so outer ones go first.
function unsentChanges() {
  const byId = itemsById();
  const all = state.items
    .filter(isUnsent)
    .sort((a, b) => depthOf(a, byId) - depthOf(b, byId))
    .slice(0, MAX_CHANGES)
    .map((item) => ({ id: item.id, ...item.unsent }));
  // Long notes can make that too much. What is left goes with the next request.
  let size = 0;
  let count = 0;
  while (count < all.length && (count === 0 || size < MAX_SEND)) {
    size += JSON.stringify(all[count]).length;
    count++;
  }
  return all.slice(0, count);
}

// Puts only the changed lines of a note in a change, so that the server can keep what
// others changed in it meanwhile. An item that is new to the server has 'created' in
// its change, and sends the whole note, because there is nothing to compare it with.
function withNoteEdit(fields) {
  const before = findItem(fields.id).noteBefore;
  if (!('note' in fields) || 'created' in fields || before === undefined) {
    return fields;
  }
  const { note, ...others } = fields; // `others` gets all fields but the note
  return before === note ? others : { ...others, noteEdit: noteEdit(before, note) };
}

// Finds the lines that differ between two texts. It skips those that are equal at the
// start and at the end, but takes one more on each side, so that the server can find
// the place. The '\n' at both ends stands for the start and the end of the note.
// editBetween in notes.go does the same in Go.
function noteEdit(before, after) {
  const old = ['\n', ...before.split('\n'), '\n'];
  const now = ['\n', ...after.split('\n'), '\n'];
  let start = 0;
  while (start + 2 < Math.min(old.length, now.length) && old[start + 1] === now[start + 1]) {
    start++;
  }
  let oldEnd = old.length - 1;
  let newEnd = now.length - 1;
  while (Math.min(oldEnd, newEnd) - 1 > start && old[oldEnd - 1] === now[newEnd - 1]) {
    oldEnd--;
    newEnd--;
  }
  return { at: start, old: old.slice(start, oldEnd + 1), new: now.slice(start, newEnd + 1) };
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
    if (item && 'note' in fields) {
      if ('note' in item.unsent) {
        item.noteBefore = fields.note; // it changed again since
      } else {
        delete item.noteBefore;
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
  if (findShown(listToShow)) {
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
    const { id, owner, code, people, unsent, noteBefore, deleted, ...fields } = item;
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
  redrawLater = false;
  showSending();
  const signedIn = Boolean(state.user && !needsSignIn);
  if (panel === 'share' && !findShown(panelItemId)) {
    panel = ''; // the list was deleted, or isn't shared with us any more
  }
  $('app').hidden = !signedIn || panel !== '';
  $('edit-form').hidden = !signedIn || panel !== 'edit';
  $('import-form').hidden = !signedIn || panel !== 'import';
  $('share-form').hidden = !signedIn || panel !== 'share';
  $('find-form').hidden = !signedIn || panel !== 'find';
  $('lists').hidden = !signedIn;
  $('go-up').hidden = !signedIn || panel !== '';
  // style.css uses this class on narrow screens only.
  document.querySelector('main').classList.toggle('choosing', signedIn && choosingList);
  $('waiting').hidden = !signedIn || waiting === 0 || panel === 'find';
  $('sign-in').hidden = !needsSignIn;
  $('insecure').hidden = window.isSecureContext;
  const open = findShown(state.current);
  $('list-header').hidden = signedIn && panel !== ''; // the forms have their own titles
  $('edit-item').hidden = !signedIn || !open || !hasSettings(open);
  $('share-list').hidden = !signedIn || !open;
  $('arrange').hidden = !signedIn || !open || itemsIn(open.id).length === 0;
  $('title').replaceChildren(...(signedIn && open ? makeHeading(open) : ['To-Do']));
  const details = signedIn && open ? makeDetails(open, true) : [];
  $('details').hidden = details.length === 0;
  $('details').replaceChildren(...details);
  $('shared-note').textContent = signedIn && open ? sharedNote(open) : '';
  if (!signedIn) {
    $('count').textContent = '';
    return;
  }

  const tree = buildTree();
  renderLists(tree);
  $('waiting').textContent = waiting === 1
    ? 'A list has been shared with you. Find it'
    : waiting + ' lists have been shared with you. Find them';
  if (panel === 'share') {
    renderShareForm(findShown(panelItemId));
  }
  if (panel === 'find') {
    renderFoundLists();
  }
  if (panel === 'edit') {
    const item = findShown(panelItemId);
    $('edit-title').replaceChildren(item ? makeTitle(item) : 'New list');
  }
  $('arrange').textContent = arranging ? 'Stop arranging' : 'Arrange';
  $('arrange-lists').textContent = $('arrange').textContent;

  // The button above the title leads one level up.
  const above = open ? findShown(open.parent) : undefined;
  $('go-up').textContent = '\u2039 ' + (above ? above.title : 'All lists');
  $('go-up').classList.toggle('to-lists', !above); // see style.css

  // Below the title is the note with a button, or the box to write it in.
  const note = open ? open.note : '';
  const writing = Boolean(open) && open.id === noteItemId;
  $('note-form').hidden = !writing;
  $('note-section').hidden = writing;
  $('note-text').textContent = note;
  $('edit-note').textContent = note ? 'Edit note' : 'Add note';
  $('edit-note').hidden = !open || !mayEdit(open);

  // A form covers the rows, so there is no need to draw them then.
  const inside = (panel === '' && open && tree.get(open.id)) || [];
  const doneCount = inside.filter(isDone).length;
  $('open-list').replaceChildren();
  $('done-list').replaceChildren();
  addRows($('open-list'), inside.filter((item) => !isDone(item)), 0, tree);
  addRows($('done-list'), inside.filter(isDone), 0, tree);

  $('done-section').hidden = doneCount === 0;
  $('clear-done').hidden = panel !== '' || !doneItems().some(mayDelete);
  $('count').textContent = inside.length > 0 ? describeInside(open.id, tree) : '';
  // An item with only a note, such as a recipe, isn't empty.
  $('empty').hidden = inside.length > doneCount || (inside.length === 0 && note !== '');
  $('empty').textContent = doneCount > 0
    ? 'All done.'
    : 'Nothing here yet. Type something above and press Add.';
  $('saved').textContent = savedText();
}

// Whether redrawing the page now would interrupt someone. A tap only counts if the
// same button is still there when the finger goes up.
function isBusy() {
  return editingId !== '' || pressing || (drag !== null && drag.moved);
}

// Draws what came from elsewhere. Someone who is busy gets it when they are done.
function redraw() {
  if (isBusy() && !needsSignIn) {
    redrawLater = true;
  } else {
    render();
  }
}

function pressStarts(event) {
  if (event.button === 0) { // the left mouse button, or a finger
    clearTimeout(pressTimer);
    pressTimer = 0;
    pressing = true;
  }
}

// The click comes just after the finger goes up, so wait a moment for it.
function pressEnds() {
  if (!pressing || pressTimer) {
    return;
  }
  pressTimer = setTimeout(() => {
    pressTimer = 0;
    pressing = false;
    if (redrawLater) {
      redraw();
    }
  }, 200);
}

function isDone(item) {
  return item.whenDone !== 'none' && item.doneAt > 0;
}

// Says who else sees this item, such as "Shared with ann, as part of House". An item
// can be shared by itself and also be inside something that is shared.
function sharedNote(item) {
  const shared = pathUp(item).find((part) => part.people.length > 0);
  if (!shared) {
    return '';
  }
  const who = isSharedWithMe(shared)
    ? 'Shared by ' + shared.owner
    : 'Shared with ' + othersOn(item).join(', ');
  return who + (shared === item ? '' : ', as part of ' + shared.title);
}

// Draws the lists in Home, each with a line such as "3 to do, from ann".
function renderLists(tree) {
  // Redrawing replaces the buttons, so the keyboard focus has to be put back.
  const focusedId = document.activeElement ? document.activeElement.dataset.list : '';
  $('list-buttons').replaceChildren();
  for (const list of tree.get(state.home) || []) {
    addListRow(list, 0, tree);
  }
  // Mark the open item, or the nearest one above it that has a button.
  for (const item of pathUp(findShown(state.current))) {
    const button = listButton(item.id);
    if (button) {
      button.setAttribute('aria-current', 'true');
      break;
    }
  }
  if (focusedId && listButton(focusedId)) {
    listButton(focusedId).focus({ preventScroll: true });
  }
  $('find-list').textContent = 'Find a list' + (waiting > 0 ? ' (' + waiting + ' new)' : '');
}

// Adds the row for one list. If it is unfolded, the lists inside it get a row too.
function addListRow(list, depth, tree) {
  const lists = (tree.get(list.id) || []).filter((item) => tree.has(item.id) && !isDone(item));
  const button = makeButton('', () => showItem(list.id));
  button.dataset.list = list.id;
  const small = document.createElement('small');
  small.textContent = listDetails(list, tree);
  const words = makeSpan('words');
  words.append(list.title, small);
  button.append(...makeBadge(list), words);

  const row = document.createElement('li');
  row.dataset.id = list.id;
  row.style.paddingLeft = indent(depth);
  row.append(button);
  if (lists.length > 0) {
    row.append(makeFoldButton(list));
  }
  if (arranging) {
    row.append(makeHandle(list));
  }
  makeDraggable(row, list.id);
  $('list-buttons').append(row);
  if (state.unfolded[list.id]) {
    for (const inner of lists) {
      addListRow(inner, depth + 1, tree);
    }
  }
}

function listButton(id) {
  return document.querySelector('#list-buttons [data-list="' + id + '"]');
}

function listDetails(list, tree) {
  let count = describeInside(list.id, tree);
  if (list.whenDone !== 'none' && !tree.has(list.id)) {
    count = isDone(list) ? 'Done' : 'To do'; // a single to-do that was shared with us
  }
  if (isSharedWithMe(list)) {
    return count + ', from ' + list.owner;
  }
  return count + (list.people.length > 0 ? ', shared' : '');
}

function describeInside(id, tree) {
  const toDo = countToDo(id, tree);
  if (toDo > 0) {
    return toDo + ' to do';
  }
  const dots = (tree.get(id) || []).filter((item) => item.whenDone === 'none').length;
  return dots > 0 ? dots + ' inside' : 'Nothing to do';
}

// Counts the checkboxes that are still open, at every level. What is inside a
// finished item doesn't count.
function countToDo(id, tree) {
  let count = 0;
  for (const item of tree.get(id) || []) {
    if (!isDone(item)) {
      count += countToDo(item.id, tree) + (item.whenDone === 'none' ? 0 : 1);
    }
  }
  return count;
}

// How far to move a row to the right. A phone has no room for more than six steps.
function indent(depth) {
  return Math.min(depth, 6) * 1.25 + 'rem';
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
  const mine = pathUp(list).some(isMine);
  $('share-title').textContent = 'Share ' + list.title;
  $('share-code').hidden = list.people.length === 0;
  const code = document.createElement('strong');
  code.textContent = list.code;
  $('share-code').replaceChildren('Code: ', code);
  $('leave-list').hidden = !isSharedWithMe(list);

  $('share-people').replaceChildren();
  if (!isMine(list)) {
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
  // Those who have it as a part of something bigger.
  const outer = pathUp(list).slice(1).find((part) => part.people.length > 0);
  if (outer) {
    const names = othersOn(outer).join(', ');
    $('share-people').append(makeNameRow(names, 'Through ' + outer.title, null));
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
      ? makeButton('Open', () => showItem(found.id))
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
  if (offline && hasUnsent()) {
    return copySaved
      ? 'Offline. Your changes will be sent later.'
      : 'Offline. Keep this page open, or your last changes are lost.';
  }
  if (offline) {
    return 'Offline.';
  }
  return hasUnsent() ? 'Saving\u2026' : 'Saved. Signed in as ' + state.user +
    (copySaved ? '' : '. Your lists are too big for this browser to keep an offline copy.');
}

// Adds a row for each of these items. Below an unfolded one come the items inside
// it, a little to the right, and so on.
function addRows(list, items, depth, tree) {
  // They are all inside the same item, which decides if their subtitles show.
  const withSubtitles = items.length > 0 && findItem(items[0].parent).showSubtitles;
  for (const item of items) {
    list.append(makeRow(item, depth, tree, withSubtitles));
    if (state.unfolded[item.id]) {
      const inside = tree.get(item.id) || [];
      addRows(list, inside.filter((inner) => !isDone(inner)), depth + 1, tree);
      addRows(list, inside.filter(isDone), depth + 1, tree);
    }
  }
}

// Makes the page elements for one item: an arrow if something is inside, a checkbox
// or dot, the text, and then the buttons, or a handle to move it.
function makeRow(item, depth, tree, withSubtitles) {
  const row = document.createElement('li');
  row.dataset.id = item.id;
  row.className = isDone(item) ? 'done' : '';
  row.style.paddingLeft = indent(depth);

  // Rows without an arrow get an empty space instead, so that all checkboxes line up.
  const hasInside = tree.has(item.id);
  row.append(hasInside ? makeFoldButton(item) : makeSpan('no-fold'));
  row.append(item.whenDone === 'none' ? makeSpan('dot') : makeCheckbox(item));

  const words = makeSpan('words');
  words.append(makeTitle(item), ...makeDetails(item, withSubtitles));
  row.append(...makeBadge(item), words);

  // How many checkboxes inside are still open. With none left, there is no number.
  const toDo = countToDo(item.id, tree);
  if (toDo > 0) {
    const count = document.createElement('span');
    count.className = 'inside-count';
    count.textContent = toDo;
    count.title = toDo + ' to do';
    row.append(count);
  }
  if (arranging) {
    row.append(makeHandle(item));
  } else {
    if (hasSettings(item)) {
      row.append(makeIcon('settings', 'Settings', item, () => openEditForm(item.id)));
    }
    if (item.note) {
      row.append(makeIcon('open-note', 'Open, has a note', item, () => showItem(item.id)));
    } else if (hasInside) {
      row.append(makeIcon('open', 'Open', item, () => showItem(item.id)));
    } else {
      // Two classes. The second one makes the icon lighter.
      row.append(makeIcon('open nothing-inside', 'Open, to add items inside', item, () => showItem(item.id)));
    }
    if (mayDelete(item)) {
      row.append(makeIcon('remove', 'Delete', item, () => deleteItem(item.id)));
    }
  }
  makeDraggable(row, item.id);
  return row;
}

// What stands at the top of an open item. One that can be checked off has its checkbox
// here too, because a single to-do that was shared with us may be in no list.
function makeHeading(item) {
  const box = item.whenDone === 'none' ? [] : [makeCheckbox(item)];
  return [...box, ...makeBadge(item), makeTitle(item)];
}

// The item's icon on its color. This and makeDetails return an array, which is empty if
// there is nothing to show. `...` in front of it passes each element by itself.
function makeBadge(item) {
  if (!item.color && !item.icon) {
    return [];
  }
  const badge = makeSpan('badge');
  badge.dataset.color = item.color; // style.css looks for this
  badge.textContent = item.icon;
  badge.setAttribute('aria-hidden', 'true'); // the title says enough
  return [badge];
}

// The smaller lines below a title: the subtitle and the due date.
function makeDetails(item, withSubtitle) {
  const lines = [];
  if (withSubtitle && item.subtitle) {
    lines.push(makeSpan('detail'));
    lines[0].textContent = item.subtitle;
  }
  if (item.due) {
    const due = makeSpan(isLate(item) ? 'detail late' : 'detail');
    due.textContent = (isLate(item) ? 'Was due ' : 'Due ') + describeDue(item.due);
    lines.push(due);
  }
  return lines;
}

// Turns "2027-01-15" or "2027-01-15T17:30" into a Date. Without a time it takes the last
// minute of that day. The time is needed, because JavaScript reads a text with only a
// date as midnight in London, which is still the day before in America.
function dueTime(due) {
  return new Date(due.includes('T') ? due : due + 'T23:59');
}

function isLate(item) {
  return item.due !== '' && item.whenDone !== 'none' && !isDone(item) && dueTime(item.due) < new Date();
}

// Such as "today", "tomorrow, 5:30 PM" or "Fri, Jan 15". undefined as the language means
// the one that the browser is set to.
function describeDue(due) {
  const time = dueTime(due);
  const today = new Date();
  const tomorrow = new Date();
  tomorrow.setDate(today.getDate() + 1); // the 32nd becomes the 1st of the next month
  let day = '';
  if (time.toDateString() === today.toDateString()) {
    day = 'today';
  } else if (time.toDateString() === tomorrow.toDateString()) {
    day = 'tomorrow';
  } else {
    const parts = { weekday: 'short', month: 'short', day: 'numeric' };
    if (time.getFullYear() !== today.getFullYear()) {
      parts.year = 'numeric';
    }
    day = time.toLocaleDateString(undefined, parts);
  }
  const hour = time.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  return due.includes('T') ? day + ', ' + hour : day;
}

// An empty element. What it looks like is up to its class in style.css.
function makeSpan(className) {
  const span = document.createElement('span');
  span.className = className;
  return span;
}

// style.css has the picture for each of these classes.
function makeIcon(className, name, item, whenClicked) {
  const button = makeButton('', whenClicked);
  button.className = 'icon ' + className;
  button.title = name;
  button.setAttribute('aria-label', name + ': ' + item.title);
  return button;
}

// Makes an item's title. A click turns it into a box to edit it, here and
// everywhere else that this is used.
function makeTitle(item) {
  if (!mayEdit(item)) {
    const text = document.createElement('span');
    text.className = 'text';
    text.textContent = item.title;
    return text;
  }
  if (item.id === editingId) {
    return makeEditBox(item);
  }
  const button = makeButton(item.title, () => startEdit(item.id));
  button.className = 'text';
  button.title = 'Edit';
  button.dataset.titleOf = item.id; // see focusTitle
  return button;
}

function makeEditBox(item) {
  const box = document.createElement('input');
  box.type = 'text';
  box.className = 'edit';
  box.dataset.titleOf = item.id;
  box.value = item.title;
  box.maxLength = 500;
  box.enterKeyHint = 'done';
  box.setAttribute('aria-label', 'Title');
  box.addEventListener('keydown', (event) => {
    if (event.isComposing) {
      return; // Enter is choosing a character, as in Japanese typing
    }
    if (event.key === 'Enter' || event.key === 'Escape') {
      // Without this, the same key press also lands on the title button, which gets
      // the focus next, and that opens the box again.
      event.preventDefault();
      finishEdit(event.key === 'Enter' ? box.value : '', true);
    }
  });
  box.addEventListener('blur', () => finishEdit(box.value, false));
  return box;
}

// Puts the keyboard focus on a title, or on the box to edit it.
function focusTitle(id) {
  const element = document.querySelector('[data-title-of="' + id + '"]');
  if (element) {
    element.focus();
  }
}

function makeCheckbox(item) {
  const area = document.createElement('label');
  area.className = 'check';
  const box = document.createElement('input');
  box.type = 'checkbox';
  box.checked = isDone(item);
  box.setAttribute('aria-label', item.title);
  box.addEventListener('change', () => toggleItem(item.id));
  area.append(box);
  return area;
}

function makeFoldButton(item) {
  const button = makeButton('', (event) => foldOrUnfold(item.id, event.target.closest('ul')));
  button.className = 'fold'; // style.css draws the arrow
  button.setAttribute('aria-expanded', Boolean(state.unfolded[item.id]));
  button.setAttribute('aria-label', 'Inside ' + item.title);
  return button;
}

// Redrawing replaces the elements, so the keyboard focus has to be put back.
// `area` is the part of the page to look in, and `part` a CSS class of makeRow.
function focusRow(area, id, part) {
  for (const row of area.querySelectorAll('li')) {
    const element = row.dataset.id === id ? row.querySelector(part) : null;
    if (element) {
      element.focus({ preventScroll: true });
    }
  }
}

// ---- Editing a title ----

function startEdit(id) {
  editingId = id;
  render();
  focusTitle(id);
}

// An empty text keeps the old one.
function finishEdit(newText, keepFocus) {
  if (!editingId) {
    return; // redrawing the page also causes a blur event
  }
  const id = editingId;
  editingId = '';
  const item = findItem(id);
  const title = newText.trim();
  if (item && title && title !== item.title) {
    change(item, { title: title });
    saveState();
    syncSoon();
  }
  if (keepFocus) {
    render();
    focusTitle(id);
  } else {
    // Wait a moment, so that a tap on another button still lands on that button.
    setTimeout(redraw, 200);
  }
}

// ---- Opening an item, and its settings ----

function foldOrUnfold(id, list) {
  if (state.unfolded[id]) {
    delete state.unfolded[id];
  } else {
    state.unfolded[id] = true;
  }
  saveState();
  render();
  focusRow(list, id, '.fold');
}

function showItem(id) {
  finishNote(true);
  state.current = id;
  checkCurrent(); // in case it has gone meanwhile
  panel = '';
  choosingList = false;
  showProblem('');
  saveState();
  render();
  window.scrollTo(0, 0);
  scrollToCurrentList();
  readyToAdd();
}

// Puts the keyboard focus on the form around the Add box, but not in the box. So the
// next Tab goes into the box, and no keyboard pops up on a phone. Focusing something
// that isn't on the screen does nothing.
function readyToAdd() {
  $('add-form').focus({ preventScroll: true });
}

// Opens what the open item is inside. For a list, that is the screen with all
// lists, which only phones have, see style.css.
function goUp() {
  const open = findShown(state.current);
  const above = open ? findShown(open.parent) : undefined;
  if (above) {
    showItem(above.id);
  } else {
    chooseList();
  }
}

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
  const button = currentListButton();
  if (button) {
    button.scrollIntoView({ block: 'nearest' });
  }
}

// Whether there is anything in the settings that we may change. Of a list that someone
// shared with us, that is only where we keep it.
function hasSettings(item) {
  return mayEdit(item) || isSharedWithMe(item);
}

// Fills a part of the form with one choice for each color or icon, and one for none.
// They are radio buttons: the browser lets only one with the same name be on, and the
// arrow keys move between them. style.css hides the round buttons themselves.
function makeChoices(area, name, values, describe) {
  for (const value of ['', ...values]) {
    const label = document.createElement('label');
    label.title = value ? describe(value) : 'None';
    const button = document.createElement('input');
    button.type = 'radio';
    button.name = name;
    button.value = value;
    button.setAttribute('aria-label', label.title);
    const badge = makeSpan('badge');
    if (!value) {
      badge.textContent = '\u00d7'; // an x for none
    } else if (name === 'color') {
      badge.dataset.color = value;
    } else {
      badge.textContent = value;
    }
    label.append(button, badge);
    area.append(label);
  }
}

// The value of the choice that is on.
function chosen(name) {
  return document.querySelector('input[name="' + name + '"]:checked').value;
}

// Turns on the choice with this value, or "none" if there is no such choice.
function choose(name, value) {
  const buttons = [...document.querySelectorAll('input[name="' + name + '"]')];
  const button = buttons.find((one) => one.value === value) || buttons[0];
  button.checked = true;
}

// Opens the form for the item with this id, or for a new list if it is ''.
function openEditForm(id) {
  const item = findShown(id);
  openPanel('edit', id);
  $('name-field').hidden = Boolean(item); // an item's title is edited at the top
  $('item-name').required = !item;
  $('item-name').value = '';
  $('item-note').value = item ? item.note : '';
  $('item-note').defaultValue = $('item-note').value; // see readNote
  $('when-done').value = item ? item.whenDone : 'none';
  $('new-items').value = item ? item.newItems : 'done';
  $('item-subtitle').value = item ? item.subtitle : '';
  $('due-date').value = item ? item.due.slice(0, 10) : '';
  $('due-time').value = item ? item.due.slice(11) : '';
  dueChanged();
  $('show-subtitles').checked = Boolean(item) && item.showSubtitles;
  choose('color', item ? item.color : '');
  choose('icon', item ? item.icon : '');
  $('looks-field').open = Boolean(item) && (item.color !== '' || item.icon !== '');

  // Of someone else's list, only the place where we keep it can be changed.
  const editable = !item || mayEdit(item);
  // To-dos with nothing inside have no use for the settings of a list.
  const listLike = !item || item.whenDone === 'none' || itemsIn(id).length > 0;
  $('subtitle-field').hidden = !item || !editable;
  $('due-field').hidden = !item || !editable;
  $('note-field').hidden = !editable;
  $('new-items-field').hidden = !editable || !listLike;
  $('show-subtitles-field').hidden = !editable || !listLike;
  $('looks-field').hidden = !editable || !listLike;
  $('save-item').textContent = item ? 'Save' : 'Create list';
  $('delete-item').hidden = !item || !mayDelete(item);
  $('delete-note').hidden = !item || !editable || item.people.length === 0;
  fillPlaces(item);
  placeChanged();
  render();
  if (item && !editable) {
    $('place').focus();
  } else if (item) {
    focusTitle(id);
  } else {
    $('item-name').focus();
  }
}

// Turns the note below the title into a box to write it in.
function startNote() {
  const item = findShown(state.current);
  if (!item) {
    return;
  }
  finishNote(true); // in case another item's note is still being written
  noteItemId = item.id;
  const box = $('note-box');
  box.value = item.note;
  box.defaultValue = box.value; // see readNote
  render();
  box.focus();
  box.setSelectionRange(box.value.length, box.value.length); // at the end
}

// Closes that box. Going somewhere else also saves, so that a long text isn't lost.
function finishNote(save) {
  if (!noteItemId) {
    return;
  }
  const item = findShown(noteItemId);
  noteItemId = '';
  const fields = {};
  if (save && item) {
    readNote($('note-box'), fields);
  }
  if ('note' in fields && fields.note !== item.note) {
    changeWithNote(item, fields, $('note-box').defaultValue);
    saveState();
    syncSoon();
  }
  render();
}

// Adds the note in a box to `fields`, if it was changed. defaultValue is what was in
// the box at first. Someone else may have changed the note since then, and saving
// only other settings must not put the old one back.
function readNote(box, fields) {
  if (box.value !== box.defaultValue) {
    fields.note = box.value.trim();
  }
}

// Like `change`, for fields that can have a note. `oldNote` is the note as it was when
// the writing began.
function changeWithNote(item, fields, oldNote) {
  const noteIsNewer = item.note !== oldNote;
  change(item, fields);
  if ('note' in fields && noteIsNewer) {
    item.noteBefore = oldNote; // what we changed is the note from before that
  }
}

// Fills the menu with everything this item may go inside.
function fillPlaces(item) {
  const tree = buildTree();
  const home = findItem(state.home);
  $('place').replaceChildren();
  const addPlace = (place, title, depth) => {
    const isNow = item && item.parent === place.id;
    if (isNow || !item || mayMove(item, place)) {
      const option = document.createElement('option');
      option.value = place.id;
      option.textContent = '\u00a0\u00a0'.repeat(depth) + title; // spaces that stay
      $('place').append(option);
    }
    // To-dos with nothing inside would make the menu very long.
    for (const inner of tree.get(place.id) || []) {
      if (inner.whenDone === 'none' || tree.has(inner.id)) {
        addPlace(inner, inner.title, depth + 1);
      }
    }
  };
  if (home) {
    addPlace(home, 'All lists', 0);
  }
  $('place').value = item ? item.parent : state.home;
}

// Lists directly in Home have no checkbox. And it should be clear who will see an
// item before it moves.
function placeChanged() {
  const item = findShown(panelItemId);
  const place = findItem($('place').value);
  const inHome = !place || place.id === state.home;
  $('when-done-field').hidden = !item || !mayEdit(item) || inHome;
  // Say why a subtitle won't show, once there is one.
  $('subtitle-note').textContent = inHome || place.showSubtitles || !$('item-subtitle').value
    ? ''
    : place.title + ' doesn\u2019t show subtitles. You can switch them on in its settings.';
  const viewers = place ? newViewers(item, place) : [];
  $('place-note').textContent = viewers.length > 0
    ? 'This place is shared, so these people will see it: ' + viewers.join(', ')
    : '';
}

// A time makes no sense without a date.
function dueChanged() {
  $('due-time').disabled = !$('due-date').value;
  if ($('due-time').disabled) {
    $('due-time').value = '';
  }
}

// The due date in the form, written the way the server wants it, or '' for none.
function chosenDue() {
  const time = $('due-time').value.slice(0, 5); // some browsers add seconds
  return $('due-date').value + (time ? 'T' + time : '');
}

// Which form shows is decided in render, from `panel`.
function openPanel(name, itemId) {
  finishNote(true);
  panel = name;
  panelItemId = itemId;
  choosingList = false;
  showProblem('');
}

function closePanel() {
  panel = '';
  showProblem('');
  render();
}

function saveEditForm() {
  const item = findShown(panelItemId);
  const place = findItem($('place').value);
  if (item) {
    saveSettings(item, place);
  } else if (!panelItemId && place) {
    const title = $('item-name').value.trim();
    if (!title) {
      $('item-name').value = ''; // spaces only
      $('item-name').focus();
      return;
    }
    const added = newItem(place.id, title, 'none', $('new-items').value);
    const fields = { showSubtitles: $('show-subtitles').checked, color: chosen('color'), icon: chosen('icon') };
    readNote($('item-note'), fields);
    change(added, fields);
    state.items.push(added);
    state.current = added.id;
  }
  // Otherwise another device deleted the item while the form was open.
  panel = '';
  dataChanged();
  scrollToCurrentList();
  readyToAdd();
}

function saveSettings(item, place) {
  const fields = {};
  if (mayEdit(item)) {
    fields.whenDone = $('when-done').value;
    fields.subtitle = $('item-subtitle').value.trim();
    fields.due = chosenDue();
    fields.showSubtitles = $('show-subtitles').checked;
    fields.color = chosen('color');
    fields.icon = chosen('icon');
    readNote($('item-note'), fields);
  }
  const moves = place && place.id !== item.parent && mayMove(item, place);
  if (moves) {
    Object.assign(fields, fieldsForMove(item, place.id, topOf(place.id)));
  }
  if (mayEdit(item) && $('new-items').value !== item.newItems) {
    setNewItems(item, $('new-items').value);
  }
  for (const name in fields) {
    if (fields[name] === item[name]) {
      delete fields[name]; // send only what is different
    }
  }
  const viewers = moves ? newViewers(item, place) : [];
  const step = undoStep(item, fields);
  changeWithNote(item, fields, $('item-note').defaultValue);
  if (moves) {
    offerMoveUndo(item, step, viewers);
  }
}

// Changes what new items inside this one start with. The items that are there and
// still have the old setting follow along, but lists keep their own.
function setNewItems(item, setting) {
  for (const inside of itemsIn(item.id)) {
    if (inside.whenDone === item.newItems && !isList(inside)) {
      change(inside, { whenDone: setting });
    }
  }
  change(item, { newItems: setting });
}

// ---- Importing a list ----

// Turns text into a list. index.html explains the format to the user. This only
// reads the text and changes nothing. It returns an object with:
//   title    the name of the list, or '' if the text has none
//   lines    one object for each item, see below
//   problem  why it can't be imported, or ''
function readList(text) {
  if (/^\s*[\u2b1c\u25ef\u2705\u2714]/m.test(text)) { // m: ^ fits at every line's start
    return readMicrosoftList(text);
  }
  let title = '';
  const lines = [];
  // The lines that the next one could be inside, as positions in `lines`. This
  // array is used as a stack: push adds to its end, and pop takes that off again.
  const above = [];
  const rows = text.split('\n');
  for (let i = 0; i < rows.length; i++) {
    const line = readLine(rows[i]);
    if (!line.title) {
      continue; // an empty line, or only dashes
    }
    if (line.title.length > MAX_TITLE) {
      return { title, lines, problem: tooLong(i) };
    }
    if (line.depth === 1 && !title && lines.length === 0) {
      title = line.title;
      continue;
    }
    // Leave everything that isn't further to the left than this line.
    while (above.length > 0 && lines[above[above.length - 1]].depth >= line.depth) {
      above.pop();
    }
    if (above.length >= MAX_IMPORT_DEPTH) {
      return { title, lines, problem: 'Line ' + (i + 1) + ' is inside too many others.' };
    }
    line.parent = above.length > 0 ? above[above.length - 1] : -1;
    above.push(lines.length);
    lines.push(line);
  }
  return { title, lines, problem: tooMany(lines) };
}

function tooMany(lines) {
  return lines.length > MAX_IMPORT
    ? 'That is ' + lines.length + ' items, and one list can take ' + MAX_IMPORT + '. Split it into smaller ones.'
    : '';
}

// Reads the text that Microsoft To Do makes with "Email list". It returns the same
// as readList. Every task starts with an empty square or a check mark, and its steps
// are the same but further to the right:
//
//	Drinks
//
//	[] Huapala
//	        [] Add ice
//	        Notes: 1 oz gin
//	Lemon twist
//
//	Completed
//	[x] Cider
//
// Only the first line of a note is moved to the right. So a line without a mark
// belongs to whatever came before it: a note, or a step of several lines. Those lines
// become steps of their own.
function readMicrosoftList(text) {
  let title = '';
  const lines = [];
  let task = -1; // the position in `lines` of the last task
  let inStep = false; // the last mark was a step's, and no note has started since
  let completed = false; // the heading for the completed tasks has been found
  const rows = text.split('\n');
  for (let i = 0; i < rows.length; i++) {
    const words = rows[i].trim();
    // Some of the marks are followed by \ufe0f, which asks for the colored picture.
    const mark = words.match(/^([\u2b1c\u25ef\u2705\u2714])\ufe0f?\s*/);
    if (mark) {
      const line = {
        title: withoutBullet(words.slice(mark[0].length)),
        note: '',
        parent: -1,
        dot: false,
        box: '\u2705\u2714'.includes(mark[1]) ? '[x]' : '',
      };
      if (!line.title) {
        continue;
      }
      if (line.title.length > MAX_TITLE) {
        return { title, lines, problem: tooLong(i) };
      }
      inStep = task !== -1 && /^\s/.test(rows[i]);
      if (inStep) {
        line.parent = task;
      } else {
        task = lines.length;
        readDue(line);
      }
      lines.push(line);
    } else if (task === -1) {
      title = title || words; // the first line that isn't empty
    } else if (!completed && isCompletedHeading(rows, i)) {
      completed = true;
    } else if (inStep && !/^\s+Notes:/.test(rows[i])) {
      if (words.length > MAX_TITLE) {
        return { title, lines, problem: tooLong(i) };
      }
      if (withoutBullet(words)) {
        lines.push({ title: withoutBullet(words), note: '', parent: task, dot: false, box: '' });
      }
    } else {
      inStep = false;
      lines[task].note += rows[i].replace(/^\s+Notes:\s*/, '') + '\n';
    }
  }
  for (const line of lines) {
    line.note = line.note.trim(); // without the empty lines around it
    if (line.note.length > MAX_NOTE) {
      return { title, lines, problem: 'The note of ' + line.title + ' is too long. A note can have ' + MAX_NOTE + ' characters.' };
    }
  }
  if (title.length > MAX_TITLE) {
    title = '';
  }
  return { title, lines, problem: tooMany(lines) };
}

// Characters that take no space and can't be seen. Programs put them around dates, for
// example to keep them in order next to Arabic or Hebrew, and they get copied along. A
// pattern does see them, and then "Due" isn't followed by "Tomorrow". \u200c and \u200d aren't
// here, because some emoji and languages need them.
const INVISIBLE = /[\u0000-\u0008\u000e-\u001f\u007f-\u009f\u00ad\u034f\u061c\u180e\u200b\u200e\u200f\u202a-\u202e\u2060-\u206f\ufeff]/g;

// Microsoft To Do puts the due date at the end of the title: "Call mom - Due Tomorrow".
// This moves it from there to line.more.due. If it can't read the date, the title stays
// as it is, so nothing is lost. `line` is an object, so this changes the caller's one,
// as with a pointer in C.
function readDue(line) {
  const title = line.title.replaceAll(INVISIBLE, '');
  // [-\u2010-\u2015\u2212] is any kind of dash. .+? takes as little as possible, so that a
  // star at the end is left for the last part.
  const parts = title.match(/^(.*\S)\s+[-\u2010-\u2015\u2212]\s*(?:Due|Overdue)[,:]?\s+(.+?)(\s*\u2605)?$/i);
  if (!parts) {
    return;
  }
  const words = parts[2].toLowerCase().replaceAll(/\s+/g, ' ');
  const nearby = ['yesterday', 'today', 'tomorrow'].indexOf(words); // -1 if it is none of them
  let day = null;
  if (nearby !== -1) {
    day = new Date();
    day.setDate(day.getDate() + nearby - 1);
    line.fromToday = true;
  } else {
    day = readDay(words);
  }
  if (day) {
    line.title = parts[1] + (parts[3] || ''); // parts[3] is undefined without a star
    line.more = { due: dayText(day) };
  }
}

const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec'];

// Turns "fri, january 15, 2027" or "fri 15 jan" into a Date, or returns null. It doesn't
// try 1/5/2027, which is January 5 in America and May 1 in most of Europe.
function readDay(words) {
  const text = words.replace(/^(mon|tue|wed|thu|fri|sat|sun)[a-z]*[.,]*\s+/, '');
  // (?<month>...) gives a part of the pattern a name, to find it in `groups`.
  const parts = text.match(/^(?<month>[a-z]{3,})\.?\s+(?<day>\d{1,2})(,?\s+(?<year>\d{4}))?$/) ||
    text.match(/^(?<day>\d{1,2})\.?\s+(?<month>[a-z]{3,})\.?(,?\s+(?<year>\d{4}))?$/);
  if (!parts) {
    return null;
  }
  const month = MONTHS.indexOf(parts.groups.month.slice(0, 3)); // January is 0, as in C
  const today = new Date();
  let year = Number(parts.groups.year || today.getFullYear());
  if (!parts.groups.year) {
    // Take the closest one: in December, "jan 5" is next year.
    const ahead = month - today.getMonth();
    year += ahead < -6 ? 1 : ahead > 6 ? -1 : 0;
  }
  const day = new Date(year, month, Number(parts.groups.day));
  // February 30 would become March 2, so check that the month is still the same.
  return month !== -1 && day.getMonth() === month ? day : null;
}

// Such as "2027-01-15", the way that item.due has it.
function dayText(day) {
  const twoDigits = (number) => String(number).padStart(2, '0'); // like %02d
  return day.getFullYear() + '-' + twoDigits(day.getMonth() + 1) + '-' + twoDigits(day.getDate());
}

// Whether this is the word "Completed", in any language: a line by itself between an
// empty one and the first task that is done.
function isCompletedHeading(rows, i) {
  return rows[i - 1].trim() === '' && /^\u2705/.test(rows[i + 1] || '');
}

function tooLong(row) {
  return 'Line ' + (row + 1) + ' is too long. An item can have ' + MAX_TITLE + ' characters.';
}

// Takes off a dash, star or round bullet (\u2022) at the start. A line of nothing but
// dashes and the like becomes ''. \u0085 is a rare line break that only the server
// counts as a space, and it refuses a title of only spaces.
function withoutBullet(text) {
  return /^[-*+=_#\u2022\u0085\s]*$/.test(text) ? '' : text.replace(/^[-*+\u2022]\s+/, '');
}

// Reads one line of the text. The patterns between slashes are regular expressions.
// In them, ^ is the start of the line, \s a space or tab, + "one or more" and
// {1,6} "one to six". `match` gives null if the text doesn't fit the pattern.
function readLine(row) {
  const line = {
    title: row.trim(), // without the spaces around it
    note: '', // only readMicrosoftList finds any
    depth: 0, // how far to the right it is
    parent: -1, // the position in `lines` of the line it is inside, or -1
    dot: false, // it gets no checkbox, whatever the others get
    box: '', // '[ ]', '[x]' or '' for neither
  };
  const hashes = line.title.match(/^(#{1,6})\s+/);
  if (hashes) {
    // hashes[0] is all that fits the pattern, and hashes[1] the part in brackets.
    line.title = line.title.slice(hashes[0].length);
    line.dot = true;
    line.depth = hashes[1].length;
  } else {
    // At least 10, so that it is further to the right than any heading.
    line.depth = 10 + row.replaceAll('\t', '    ').search(/\S/); // the first non-space
    line.title = withoutBullet(line.title);
    const box = line.title.match(/^\[([ xX]?)\](\s+|$)/);
    if (box) {
      line.title = line.title.slice(box[0].length);
      line.box = box[1].toLowerCase() === 'x' ? '[x]' : '[ ]';
    }
  }
  line.title = withoutBullet(line.title); // "- [ ] -" is nothing either
  return line;
}

function openImportForm() {
  openPanel('import', '');
  importFile = '';
  importName = '';
  importKeep = null;
  importReading++; // files that are still being read are for the last time
  $('import-progress').hidden = true;
  $('import-text').value = '';
  $('import-file').value = '';
  $('import-name').value = '';
  $('import-items').value = 'done';
  importChanged();
  render();
  $('import-text').focus();
}

// Says what the text would become, and fills in the name unless someone typed one.
function importChanged() {
  const isKeep = importKeep !== null;
  $('import-form').classList.toggle('from-keep', isKeep); // see style.css
  $('import-text').disabled = isKeep; // a disabled box may stay empty
  $('import-name').disabled = isKeep;
  $('import-lists').hidden = !isKeep;
  $('import-all-row').hidden = !isKeep;
  $('save-import').textContent = 'Create list';
  if (isKeep) {
    describeKeep();
    return;
  }
  const text = $('import-text').value;
  const list = readList(text);
  const name = list.title || importFile;
  if ($('import-name').value === importName) {
    $('import-name').value = name;
    importName = name;
  }
  const notes = list.lines.filter((line) => line.note).length;
  const dues = list.lines.filter((line) => line.more?.due).length; // ?. allows for no `more`
  const note = 'This makes ' + countOf(list.lines.length, 'item') +
    (notes > 0 ? ', ' + notes + ' with a note' : '') +
    (dues > 0 ? ', ' + dues + ' with a due date' : '') + '.' +
    (list.lines.some((line) => line.fromToday) ? ' “Today” and “Tomorrow” in the text count from now. ' +
      'If you copied it on another day, correct those dates afterwards.' : '');
  $('import-note').textContent = list.problem || (text ? note : '');
}

// Makes a row with a checkbox for each note from Google Keep. Those that can't be
// imported come first, and the rest is in the order of the alphabet.
function showKeepNotes() {
  const { notes } = importKeep;
  // Number(true) is 1. toSorted leaves `notes` itself in the order that it had.
  const sorted = notes.toSorted((a, b) =>
    Number(b.problem !== '') - Number(a.problem !== '') || a.title.localeCompare(b.title));
  $('import-lists').replaceChildren();
  for (const note of sorted) {
    const box = document.createElement('input');
    box.type = 'checkbox';
    box.checked = note.isChosen;
    box.disabled = note.problem !== '';
    box.addEventListener('change', () => {
      note.isChosen = box.checked;
      describeKeep();
    });
    const small = document.createElement('small');
    small.textContent = note.problem || (note.isNotes ? 'Note' : countOf(note.lines.length, 'item'));
    const words = makeSpan('words');
    words.append(note.title, small);
    const label = document.createElement('label'); // a click on the words counts too
    label.className = 'switch';
    label.append(box, words);
    const row = document.createElement('li');
    row.append(label);
    $('import-lists').append(row);
  }
}

// Checks or unchecks all notes at once, except those that can't be imported.
function chooseAllNotes() {
  for (const note of importKeep.notes) {
    note.isChosen = $('import-all').checked && !note.problem;
  }
  showKeepNotes();
  describeKeep();
}

// Says what the checked notes would become, and what is left out.
function describeKeep() {
  const { notes, trashed, lostPictures } = importKeep;
  const chosen = notes.filter((note) => note.isChosen);
  const possible = notes.filter((note) => !note.problem);
  const lists = keepLists(chosen);
  $('import-all').checked = chosen.length > 0 && chosen.length === possible.length;
  // A checkbox can also show a dash, for "some of them".
  $('import-all').indeterminate = chosen.length > 0 && chosen.length < possible.length;
  $('import-all').disabled = possible.length === 0;
  $('import-all-text').textContent =
    chosen.length.toLocaleString() + ' of ' + notes.length.toLocaleString() + ' notes checked';
  $('save-import').textContent = lists.length > 1 ? 'Create lists' : 'Create list';

  const left = [];
  let pictures = lostPictures;
  for (const note of chosen) {
    pictures += note.pictures;
  }
  if (pictures > 0) {
    left.push(countOf(pictures, 'picture'));
  }
  if (trashed > 0) {
    left.push(countOf(trashed, 'note') + ' from the trash');
  }
  if (possible.length < notes.length) {
    left.push(countOf(notes.length - possible.length, 'note') + ' that can\u2019t be imported, at the top');
  }
  $('import-note').textContent = keepProblem(chosen) || 'This makes ' + countOf(lists.length, 'list') +
    (lists.length > 1 ? ', together inside one called Google Keep.' : '.') +
    (left.length > 0 ? ' Left out: ' + left.join(' and ') + '.' : '');
}

function countOf(number, word) {
  return number + ' ' + word + (number === 1 ? '' : 's');
}

// Reads the chosen files. They are not sent anywhere: the browser reads them.
async function readImportFiles() {
  const files = [...$('import-file').files]; // a real array, which has more functions
  if (files.length === 0) {
    return;
  }
  showProblem('');
  importKeep = null;
  importChanged();
  importReading++;
  const reading = importReading;
  const isKeep = files.some((file) => /\.(zip|json)$/i.test(file.name));
  if (!isKeep && files.length === 1) {
    await readTextFile(files[0]);
    return;
  }
  let problem = isKeep ? '' : 'one_file';
  let keep = null;
  if (isKeep) {
    // The page keeps running during each await, so it can draw the progress. But
    // someone may also have chosen other files by then, or pressed Cancel.
    const showProgress = (done, total) => {
      if (reading === importReading) {
        showReading(done, total);
      }
    };
    try {
      keep = readKeep(await keepNotes(files, showProgress));
      problem = keep.notes.length === 0 ? 'no_keep_notes' : '';
    } catch {
      problem = 'bad_zip';
    }
    if (reading !== importReading) {
      return;
    }
    $('import-progress').hidden = true;
    if (!problem) {
      importKeep = keep;
      showKeepNotes();
    }
  }
  if (problem) {
    $('import-file').value = '';
    showProblem(problem);
  }
  importChanged();
}

function showReading(done, total) {
  $('import-progress').hidden = false;
  $('import-progress').max = total;
  $('import-progress').value = done;
  $('import-note').textContent =
    'Reading ' + done.toLocaleString() + ' of ' + total.toLocaleString() + ' files.';
}

// Puts the text of a file in the box, where it can still be changed.
async function readTextFile(file) {
  let text = '';
  try {
    // Don't even open something huge, such as a video.
    text = file.size > 1000000 ? '\0' : await file.text();
  } catch {
    text = '\0';
  }
  // Text has no zero bytes, but pictures and Word documents do.
  if (text.includes('\0')) {
    $('import-file').value = '';
    showProblem('not_text');
    return;
  }
  importFile = file.name.replace(/\.[^.]*$/, ''); // without .txt at the end
  $('import-text').value = text;
  importChanged();
}

function saveImport() {
  if (importKeep) {
    saveKeep();
    return;
  }
  const list = readList($('import-text').value);
  const name = $('import-name').value.trim();
  if (list.problem || list.lines.length === 0) {
    $('import-text').focus(); // the note below it says what is wrong
    return;
  }
  if (!name) {
    $('import-name').value = ''; // spaces only
    $('import-name').focus();
    return;
  }
  state.current = addImported(state.home, name, $('import-items').value, list.lines, {});
  importDone();
}

function importDone() {
  panel = '';
  dataChanged();
  scrollToCurrentList();
  window.scrollTo(0, 0);
}

// Makes the list and its items, and returns the id of the list. `parent` is the id of
// what the list goes in, and `setting` is the whenDone for its items. `more` has other fields for the list, such as its color.
function addImported(parent, name, setting, lines, more) {
  const list = newItem(parent, name, 'none', setting);
  change(list, more);
  state.items.push(list);
  const ids = []; // the id of the item made from each line
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    let whenDone = setting;
    if (line.dot) {
      whenDone = 'none';
    } else if (line.box && setting === 'none') {
      whenDone = 'done';
    }
    const item = blankItem(newId(), state.user);
    change(item, {
      parent: line.parent === -1 ? list.id : ids[line.parent],
      position: i,
      title: line.title,
      note: line.note,
      whenDone: whenDone,
      doneAt: line.box === '[x]' ? Date.now() : 0,
      newItems: line.dot ? setting : settingBelow(setting),
      created: Date.now(),
      ...line.more, // what else the import knows about it, see readDue and keepFields
    });
    ids.push(item.id);
    state.items.push(item);
  }
  return list.id;
}

// ---- Importing from Google Keep ----

// Google Takeout gives a zip file with a .json file for each note, such as:
//
//	{ "title": "Shopping", "isTrashed": false,
//	  "listContent": [{ "text": "onions", "isChecked": false }] }
//
// A note that isn't a checklist has "textContent" instead, with all of its text.

// Finds the notes in the chosen files, and returns them as an array of objects. It
// calls `showProgress` with the number of files read so far, and how many there are. A
// function can be passed like any other value, like a function pointer in C.
async function keepNotes(files, showProgress) {
  const texts = [];
  for (let i = 0; i < files.length; i++) {
    if (/\.zip$/i.test(files[i].name)) {
      texts.push(...await unzip(files[i], showProgress)); // adds every text in the array
    } else if (/\.json$/i.test(files[i].name)) {
      showProgress(i, files.length);
      texts.push(await files[i].text());
    }
  }
  const notes = [];
  for (const text of texts) {
    let note = null;
    try {
      note = JSON.parse(text); // turns JSON into objects and arrays
    } catch {
      // Not JSON after all.
    }
    // Every note from Keep has isTrashed, and other .json files don't.
    if (note && typeof note.isTrashed === 'boolean') {
      notes.push(note);
    }
  }
  return notes;
}

// Reads a part of a file, like fseek and then fread in C. A DataView reads numbers from
// bytes, like casting a pointer.
async function readBytes(file, start, end) {
  return new DataView(await file.slice(start, end).arrayBuffer());
}

// Takes the text of every .json file out of a zip file.
//
// A zip file is read from its end. There is a small record, which says where the table
// of contents starts and how many files it has. Each entry in that table says where its
// file is. `true` means that the lowest byte of a number comes first.
//
// This never reads the whole zip file, because the pictures in it can make it bigger
// than the memory of a phone.
async function unzip(file, showProgress) {
  // The record has 22 bytes. A comment of at most 65535 may come after it.
  const last = await readBytes(file, Math.max(0, file.size - 22 - 65535), file.size);
  let end = last.byteLength - 22;
  while (last.getUint32(end, true) !== 0x06054b50) { // its first 4 bytes
    end--; // below 0, getUint32 throws an error
  }
  const count = last.getUint16(end + 10, true);
  const tableSize = last.getUint32(end + 12, true);
  const tableStart = last.getUint32(end + 16, true);
  const table = await readBytes(file, tableStart, tableStart + tableSize);
  let entry = 0; // where in the table the entry of the next file starts
  const texts = [];
  for (let i = 0; i < count; i++) {
    const isPacked = table.getUint16(entry + 10, true) !== 0;
    const size = table.getUint32(entry + 20, true);
    const nameLength = table.getUint16(entry + 28, true);
    const name = new TextDecoder().decode(new Uint8Array(table.buffer, entry + 46, nameLength));
    if (/\.json$/i.test(name)) {
      showProgress(i, count);
      // Right before the file are 30 bytes, and then its name and some more again.
      const start = table.getUint32(entry + 42, true);
      const before = await readBytes(file, start, start + 30);
      const data = start + 30 + before.getUint16(26, true) + before.getUint16(28, true);
      let stream = file.slice(data, data + size).stream();
      if (isPacked) {
        stream = stream.pipeThrough(new DecompressionStream('deflate-raw'));
      }
      texts.push(await new Response(stream).text()); // reads the stream to its end
    }
    entry += 46 + nameLength + table.getUint16(entry + 30, true) + table.getUint16(entry + 32, true);
  }
  return texts;
}

// The items of a checklist, without the empty ones.
function checklistLines(note) {
  return note.listContent
    .map((entry) => keepLine(entry.text, entry.isChecked))
    .filter((line) => line.title);
}

// Finds out what each note can become. This changes nothing yet. It returns an object
// with `trashed`, which counts the notes in the trash, `lostPictures`, which counts the
// pictures of notes with nothing else in them, and `notes`, with for each other note:
//   title     its title, or something to take its place
//   isNotes   true if it stays one piece of text, false if it becomes a list
//   lines     the items of that list, the same as in readList
//   more      other fields, see addImported. The text of a note is in more.note
//   pictures  how many it has
//   problem   why it can't be imported, or ''
//   isChosen  whether its checkbox is on
function readKeep(files) {
  const notes = [];
  let trashed = 0;
  let lostPictures = 0;
  for (const file of files) {
    if (file.isTrashed) {
      trashed++;
      continue;
    }
    const list = file.listContent
      ? { title: '', lines: checklistLines(file) }
      : readWrittenList(file.textContent || '');
    const note = { title: '', isNotes: !list, lines: [], more: keepFields(file) };
    if (list) {
      const ownTitle = keepLine(file.title, false).title;
      note.lines = list.lines;
      note.title = list.lines.length > 0 ? ownTitle || list.title || keepDate(file) : '';
      // If the note has a title and its text starts with a heading, keep both.
      note.more.note = [ownTitle ? list.title : '', ...missingLinks(file)].join('\n').trim();
    } else {
      // Without a title, the first line of the text takes its place.
      const text = [file.title || '', file.textContent || '', ...missingLinks(file)].join('\n');
      const line = keepLine(text, false);
      note.title = line.title;
      note.more.note = line.note;
    }
    const pictures = (file.attachments || []).length;
    if (!note.title) {
      lostPictures += pictures; // it has no text at all
    } else {
      note.pictures = pictures;
      note.problem = noteProblem(note);
      note.isChosen = !note.problem;
      notes.push(note);
    }
  }
  return { notes, trashed, lostPictures };
}

// Why this note can't be imported, or ''.
function noteProblem(note) {
  const texts = [note.more.note, ...note.lines.map((line) => line.note)];
  const longest = Math.max(...texts.map((text) => text.length));
  return longest > MAX_NOTE
    ? 'Too long: ' + longest.toLocaleString() + ' characters. The most is ' + MAX_NOTE.toLocaleString() + '.'
    : '';
}

// Turns the chosen notes into the lists to make: one for each checklist or text that is
// written as a list, and one with all others. If there is only one other note, it needs
// no list around it.
function keepLists(chosen) {
  const lists = chosen.filter((note) => !note.isNotes);
  const others = chosen.filter((note) => note.isNotes);
  if (others.length === 1) {
    lists.push(others[0]);
  } else if (others.length > 1) {
    const lines = others.map((note) =>
      ({ title: note.title, note: note.more.note, parent: -1, dot: true, box: '', more: note.more }));
    lists.push({ title: 'Google Keep notes', isNotes: true, lines: lines, more: {} });
  }
  return lists;
}

// What an item in a list that someone typed starts with: a dash, star, plus or bullet, a
// checkbox, or a number such as "2." or "2)". Without a space, a dash or star only counts
// before a letter (\p{L}), because +1 612 is a phone number and -5 a temperature.
const ITEM_MARK = /^\s*([-*+\u2022\u2013](\s+\S|\p{L})|\[[ xX]?\]|[\u2610\u2611\u2b1c\u25ef\u2705\u2714]|\d+[.)]\s)/u;

// Reads the text of a note as a list, if more than half of its lines start with a mark.
// Otherwise it returns null, and the text should stay in one piece. A few stars can also
// mean favorites, so one mark isn't enough.
function readWrittenList(text) {
  const rows = text.split('\n').filter((row) => row.trim());
  const marked = rows.filter((row) => ITEM_MARK.test(row)).length;
  if (marked * 2 <= rows.length) {
    return null;
  }
  // Write all marks in the way that readList knows. $1 is the part in round brackets.
  const list = readList(rows.map((row) => row
    .replace(/^(\s*)[-*+\u2022\u2013](\s+|(?=\p{L}))/u, '$1- ')
    .replace(/^(\s*)[\u2610\u2b1c\u25ef]\ufe0f?\s*/, '$1[ ] ')
    .replace(/^(\s*)[\u2611\u2705\u2714]\ufe0f?\s*/, '$1[x] ')).join('\n'));
  // If a line is too long for an item, nothing gets lost in one piece of text.
  return list.problem || list.lines.length === 0 ? null : list;
}

// Google's names for the colors of a note, and the nearest ones here.
const KEEP_COLORS = {
  RED: 'red', ORANGE: 'orange', YELLOW: 'yellow', GREEN: 'green', TEAL: 'teal', BLUE: 'blue',
  CERULEAN: 'blue', PURPLE: 'purple', PINK: 'pink', BROWN: 'brown', GRAY: 'gray',
};
const MAX_EXTRA = 9000; // bytes, a little less than maxExtra in items.go

// What else the file says about a note. The page has no place yet for labels, pictures
// and the like. They go in `extra`, so that a later version can still use them.
function keepFields(note) {
  const keep = {
    color: note.color,
    labels: (note.labels || []).map((label) => label.name),
    pictures: (note.attachments || []).map((picture) => picture.filePath),
    pinned: note.isPinned,
    archived: note.isArchived,
    created: keepTime(note.createdTimestampUsec),
    edited: keepTime(note.userEditedTimestampUsec),
  };
  const fields = { color: KEEP_COLORS[note.color] || '', created: keep.created || Date.now() };
  // A Blob is a piece of memory. Its size is in bytes, which is what the server counts.
  if (new Blob([JSON.stringify({ keep })]).size <= MAX_EXTRA) {
    fields.extra = { keep }; // short for { keep: keep }
  }
  return fields;
}

// Keep counts in millionths of a second since 1970, and this app in thousandths.
function keepTime(micros) {
  return micros > 0 ? Math.floor(micros / 1000) : 0;
}

// The addresses of web pages that were saved with a note, if its text doesn't have them.
function missingLinks(note) {
  return (note.annotations || [])
    .map((link) => link.url || '')
    .filter((url) => /^https?:/.test(url) && !(note.textContent || '').includes(url));
}

// Why the checked notes can't be imported together, or ''.
function keepProblem(chosen) {
  if (chosen.length === 0) {
    return 'Check at least one note to import.';
  }
  let count = 0;
  for (const note of chosen) {
    count += note.lines.length + 1; // the list or note is an item too
  }
  return count > MAX_KEEP
    ? 'That is ' + count.toLocaleString() + ' items, and one import can take ' + MAX_KEEP.toLocaleString() +
      '. Uncheck some notes, and import those afterwards.'
    : '';
}

// Makes an item of some text. The first line is its title and the rest its note. If
// that line is too long for a title, the note has all of it.
function keepLine(text, isChecked) {
  // \u0085 is a space for the server, but not for trim, see withoutBullet.
  const all = String(text || '').replace(/^[\s\u0085]+|[\s\u0085]+$/g, '');
  const end = all.indexOf('\n');
  let title = (end === -1 ? all : all.slice(0, end)).trim();
  let note = end === -1 ? '' : all.slice(end).trim();
  if (title.length > MAX_TITLE) {
    title = title.slice(0, MAX_TITLE - 1) + '\u2026';
    note = all;
  }
  return { title, note, parent: -1, dot: false, box: isChecked ? '[x]' : '' };
}

// A name for a checklist without one.
function keepDate(note) {
  return 'List from ' + new Date(keepTime(note.createdTimestampUsec)).toLocaleDateString();
}

function saveKeep() {
  const chosen = importKeep.notes.filter((note) => note.isChosen);
  if (keepProblem(chosen)) {
    $('import-all').focus(); // the text above it says what is wrong
    return;
  }
  const lists = keepLists(chosen);
  // Several lists go inside one, so that hundreds of them don't bury the others, and
  // all of them can be deleted at once.
  let parent = state.home;
  if (lists.length > 1) {
    parent = addImported(state.home, 'Google Keep', 'none', [], {}); // an empty list
  }
  let made = '';
  // A new list goes above the others, so the last one is made first.
  for (const list of lists.toReversed()) {
    const setting = list.isNotes ? 'none' : $('import-items').value;
    made = addImported(parent, list.title, setting, list.lines, list.more);
  }
  state.current = lists.length > 1 ? parent : made;
  importDone();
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
  const id = panelItemId;
  const name = $('share-name').value.trim();
  if (!name) {
    $('share-name').focus();
    return;
  }
  if (isUnsent(findShown(id))) {
    await sync(); // a new list has to reach the server first
  }
  const list = findShown(id);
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
  if (await askAndSync('unshare', { list: panelItemId, name: state.user })) {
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
  // One that is shared by itself stays, under Done. It can only be deleted once it isn't
  // shared any more, and by its owner.
  if (item.whenDone === 'delete' && !item.doneAt && item.people.length === 0) {
    const unfinished = countToDo(id, buildTree());
    const question = 'This also deletes what is inside, with ' + unfinished + ' still to do. Delete it all?';
    if (unfinished > 0 && !window.confirm(question)) {
      render(); // takes the check mark off again
      return;
    }
    const wasOpen = state.current === id;
    if (wasOpen) {
      state.current = item.parent;
    }
    changeAll('Checked off', [item], { doneAt: Date.now(), deleted: true });
    undoShow = wasOpen ? id : '';
    return;
  }
  change(item, { doneAt: item.doneAt ? 0 : Date.now() });
  if (item.doneAt) {
    delete state.unfolded[id]; // fold it shut
  }
  dataChanged();
  if (state.current === id) {
    document.querySelector('#title .check input').focus();
  } else {
    focusRow($('app'), id, '.check input');
  }
}

function deleteItem(id) {
  const item = findShown(id);
  if (!item || !mayDelete(item)) {
    closePanel(); // it changed on another device while the form was open
    return;
  }
  if (!window.confirm(deleteQuestion(item))) {
    return;
  }
  const wasOpen = state.current === id;
  if (wasOpen) {
    state.current = item.parent;
  }
  panel = '';
  changeAll('Deleted', [item], { deleted: true });
  undoShow = wasOpen ? id : '';
}

// Such as: Delete “House” and the 12 items inside it? ann will lose it too.
function deleteQuestion(item) {
  const inside = branchOf(item.id, buildTree());
  let question = 'Delete \u201c' + item.title + '\u201d';
  if (inside.length > 0) {
    question += ' and the ' + countOf(inside.length, 'item') + ' inside it';
  }
  // Those who see it, and those who have only something inside it.
  const names = new Set([item, ...inside].flatMap(othersOn));
  return question + '?' + (names.size > 0 ? ' ' + [...names].join(', ') + ' will lose it too.' : '');
}

// Deletes the checked items, but not what is still shared.
function clearDone() {
  const items = doneItems().filter(mayDelete);
  if (items.length > 0 && window.confirm('Delete ' + countOf(items.length, 'checked item') + '?')) {
    changeAll('Deleted', items, { deleted: true });
  }
}

// The checked items directly inside the open one.
function doneItems() {
  return itemsIn(state.current).filter(isDone);
}

// Changes some items in the same way, and offers Undo. `verb` is what the Undo bar
// says happened, such as 'Deleted'.
function changeAll(verb, items, fields) {
  const steps = items.map((item) => undoStep(item, fields));
  if (fields.deleted) {
    // Only the items themselves are marked as deleted. What is inside goes along
    // and comes back with them, so Undo needs copies of that too.
    const tree = buildTree();
    for (const item of items) {
      for (const inside of branchOf(item.id, tree)) {
        steps.push(undoStep(inside, {}));
      }
    }
  }
  for (const item of items) {
    change(item, fields);
  }
  checkCurrent();
  dataChanged();
  offerUndo(verb + ' ' + (items.length === 1 ? items[0].title : items.length + ' items'), steps, '');
}

// ---- Moving items ----

// What changes about an item when it goes somewhere else. Right inside Home it
// becomes a list, which can't be checked off. For something that was shared with us, only
// the place is ours to change.
function fieldsForMove(item, parent, position) {
  const fields = { parent: parent, position: position };
  if (parent === state.home && item.parent !== state.home && !isSharedWithMe(item)) {
    fields.whenDone = 'none';
    fields.doneAt = 0;
  }
  return fields;
}

// Puts an item next to another one, or inside it. `where` is 'above', 'below' or
// 'inside'.
function placeItem(id, otherId, where) {
  const item = findShown(id);
  const other = findShown(otherId);
  if (!item || !other || isWithin(other, item)) {
    return;
  }
  // Right below an unfolded item is the first place inside it.
  const isUnfolded = state.unfolded[otherId] && itemsIn(otherId).length > 0;
  const goesInside = where === 'inside' || (where === 'below' && isUnfolded);
  const parent = goesInside ? otherId : other.parent;
  if (parent !== item.parent && !mayMove(item, findItem(parent))) {
    showProblem('cannot_move');
    return;
  }

  // Positions are fractions, so there is always room between two of them.
  let position = topOf(parent);
  if (!goesInside) {
    const inside = itemsIn(parent).filter((sibling) => sibling !== item);
    const index = inside.indexOf(other) + (where === 'below' ? 1 : 0);
    if (index > 0) {
      const above = inside[index - 1].position;
      position = index < inside.length ? (above + inside[index].position) / 2 : above + 1;
    }
  }

  const fields = fieldsForMove(item, parent, position);
  const step = undoStep(item, fields);
  const moved = parent !== item.parent;
  const viewers = newViewers(item, findItem(parent));
  change(item, fields);
  dataChanged();
  if (moved) {
    offerMoveUndo(item, step, viewers);
  }
}

function offerMoveUndo(item, step, viewers) {
  const place = item.parent === state.home ? 'your lists' : findItem(item.parent).title;
  const seen = viewers.length > 0 ? '. Now also seen by ' + viewers.join(', ') : '';
  offerUndo('Moved ' + item.title + ' to ' + place + seen, [step], '');
}

// A mouse can drag a row by any part of it. A finger needs the handle, because
// anywhere else it scrolls the page. "Pointer" events are the browser's name for
// mouse, finger and pen together.
function makeDraggable(row, id) {
  row.addEventListener('pointerdown', (event) => {
    const byMouse = event.pointerType === 'mouse' && event.button === 0;
    if ((byMouse && !event.target.closest('input')) || event.target.closest('.handle')) {
      drag = { id: id, row: row, x: event.clientX, y: event.clientY, moved: false, over: null, where: '' };
    }
  });
}

function makeHandle(item) {
  const handle = makeButton('\u2261', () => {});
  handle.className = 'handle';
  handle.setAttribute('aria-label', 'Move ' + item.title + ' with the up and down keys');
  handle.addEventListener('keydown', (event) => {
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      event.preventDefault(); // don't scroll the page
      moveOneRow(item.id, event.target.closest('ul'), event.key === 'ArrowDown');
    }
  });
  return handle;
}

// Runs for every movement anywhere on the page. It marks where the row would land.
function moveDrag(event) {
  if (!drag) {
    return;
  }
  if (event.buttons === 0) {
    endDrag(false); // the mouse button was let go outside the window
    return;
  }
  if (!drag.moved) {
    // A click can shake a little, so it only becomes a drag after 6 pixels.
    if (Math.hypot(event.clientX - drag.x, event.clientY - drag.y) < 6) {
      return;
    }
    if (!drag.row.isConnected) {
      drag = null; // the page was redrawn since the mouse button went down
      return;
    }
    drag.moved = true;
    drag.row.classList.add('dragged');
    document.body.classList.add('dragging');
  }
  if (event.clientY < 60 || event.clientY > window.innerHeight - 60) {
    window.scrollBy(0, event.clientY < 60 ? -12 : 12);
  }
  markPlace(document.elementFromPoint(event.clientX, event.clientY), event.clientY);
}

// The outer quarters of a row mean above and below it, and the middle means inside.
// Anywhere else next to the lists means inside the open item.
function markPlace(under, y) {
  clearMark();
  const row = under ? under.closest('li[data-id]') : null;
  const area = under ? under.closest('#app') : null;
  if (row && row.dataset.id !== drag.id) {
    const box = row.getBoundingClientRect();
    const part = (y - box.top) / box.height; // 0 at the top, 1 at the bottom
    drag.over = row;
    drag.where = 'inside';
    if (part < 0.25) {
      drag.where = 'above';
    } else if (part > 0.75) {
      drag.where = 'below';
    }
  } else if (area && !row && findItem(drag.id).parent !== state.current) {
    drag.over = area;
    drag.where = 'inside';
  }
  if (drag.over) {
    drag.over.classList.add('drop-' + drag.where);
  }
}

function clearMark() {
  if (drag.over) {
    drag.over.classList.remove('drop-above', 'drop-below', 'drop-inside');
    drag.over = null;
  }
}

function endDrag(drop) {
  if (!drag) {
    return;
  }
  // This takes some fields out of the object, into variables with the same names.
  const { id, moved, over, where } = drag;
  if (moved) {
    clearMark();
    document.body.classList.remove('dragging');
  }
  drag = null;
  if (!moved) {
    return; // it was a click, and the button that was clicked hears about it next
  }
  if (drop && over) {
    placeItem(id, over.dataset.id || state.current, where);
  }
  render();
}

function moveOneRow(id, list, down) {
  const rows = [...list.children]; // makes an array, which has findIndex
  const index = rows.findIndex((row) => row.dataset.id === id);
  let other = rows[index - 1];
  if (down) {
    // Skip the rows of what is inside this item, because they move along.
    const isOutside = (row) => !pathUp(findItem(row.dataset.id)).includes(findItem(id));
    other = rows.slice(index).find(isOutside);
  }
  if (other) {
    placeItem(id, other.dataset.id, down ? 'below' : 'above');
    focusRow(list, id, '.handle');
  }
}

function toggleArranging() {
  arranging = !arranging;
  render();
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

// `show` is the id of an item to open again after Undo, or ''.
function offerUndo(text, steps, show) {
  undoSteps = steps;
  undoShow = show;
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
      // The copy's `unsent` goes out once more. The server refuses changes to what
      // is inside something deleted, so it may not have taken them the first time.
      item = step.copy;
      state.items.push(item);
    }
    change(item, step.back);
  }
  if (undoShow) {
    state.current = undoShow;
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
  showPassword(false);
  $('code').value = '';
  showProblem('');
}

// The server has a setup code for this person that they haven't used yet.
function askForCode(name) {
  setFirstTime(true, true);
  $('name').value = name;
  showProblem('new_code');
}

// Shows what was typed as a password, or dots.
function showPassword(on) {
  $('password').type = on ? 'text' : 'password';
  $('password-again').type = $('password').type;
  $('show-password').textContent = on ? 'Hide password' : 'Show password';
}

async function submitSignIn() {
  showPassword(false); // so that the browser knows it as one, and offers to save it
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
  readyToAdd();
  sync();
}

async function signOut() {
  finishNote(true);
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
  arranging = false;
  choosingList = false;
  waiting = 0;
  state = emptyState(); // leave no copy of the lists in this browser
  needsSignIn = true;
  checkStream(); // closes it
  saveState();
  render();
  $('name').focus();
}

// ---- Setup: say which function runs for which event ----

$('add-form').addEventListener('submit', (event) => {
  event.preventDefault(); // stop the browser from loading a new page
  const title = $('new-item').value.trim();
  const open = findShown(state.current);
  if (title && open) {
    state.items.push(newItem(open.id, title, open.newItems, settingBelow(open.newItems)));
    dataChanged();
    $('new-item').value = '';
  }
  $('new-item').focus();
});

$('clear-done').addEventListener('click', clearDone);
$('uncheck-all').addEventListener('click', () => changeAll('Unchecked', doneItems(), { doneAt: 0 }));
$('undo').addEventListener('click', undo);

$('go-up').addEventListener('click', goUp);
$('new-list').addEventListener('click', () => openEditForm(''));
$('find-list').addEventListener('click', openFindForm);
document.addEventListener('pointerdown', pressStarts);
document.addEventListener('pointerup', pressEnds);
document.addEventListener('pointercancel', pressEnds);
document.addEventListener('pointermove', (event) => {
  if (event.buttons === 0) {
    pressEnds(); // the mouse button was let go where the page couldn't see it
  }
});
document.addEventListener('pointermove', moveDrag);
document.addEventListener('pointerup', () => endDrag(true));
document.addEventListener('pointercancel', () => endDrag(false));
$('arrange').addEventListener('click', toggleArranging);
$('arrange-lists').addEventListener('click', toggleArranging);
$('edit-item').addEventListener('click', () => openEditForm(state.current));
$('cancel-edit').addEventListener('click', closePanel);
$('delete-item').addEventListener('click', () => deleteItem(panelItemId));
$('edit-note').addEventListener('click', startNote);
$('note-form').addEventListener('submit', (event) => {
  event.preventDefault();
  finishNote(true);
  $('edit-note').focus();
});
$('cancel-note').addEventListener('click', () => {
  finishNote(false);
  $('edit-note').focus();
});
$('place').addEventListener('change', placeChanged);
$('item-subtitle').addEventListener('input', placeChanged);
$('due-date').addEventListener('input', dueChanged);
$('clear-due').addEventListener('click', () => {
  $('due-date').value = '';
  dueChanged();
});
makeChoices($('colors'), 'color', COLORS, (color) => color);
makeChoices($('icons'), 'icon', Object.keys(ICONS), (icon) => ICONS[icon]);
$('edit-form').addEventListener('submit', (event) => {
  event.preventDefault();
  saveEditForm();
});

$('import-list').addEventListener('click', openImportForm);
$('cancel-import').addEventListener('click', closePanel);
$('import-text').addEventListener('input', importChanged);
$('import-file').addEventListener('change', readImportFiles);
$('import-all').addEventListener('change', chooseAllNotes);
$('import-form').addEventListener('submit', (event) => {
  event.preventDefault();
  saveImport();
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

$('show-password').addEventListener('click', () => showPassword($('password').type === 'password'));

$('sign-out').addEventListener('click', signOut);

// Another tab of this browser saved the state, so take it over.
window.addEventListener('storage', (event) => {
  if (event.key !== STORAGE_KEY && event.key !== null) {
    return;
  }
  const oldUser = state.user;
  const oldCurrent = state.current;
  state = loadState();
  if (findShown(oldCurrent)) {
    state.current = oldCurrent; // each tab can show a different list
  }
  if (state.user !== oldUser) {
    needsSignIn = !state.user;
    arranging = false;
    editingId = '';
    noteItemId = '';
    drag = null;
    panel = '';
    choosingList = false;
    waiting = 0;
    hideUndo();
  }
  redraw();
});

// Sync when the connection returns, when the app is looked at, and regularly. The
// signals from the server come on top of that, see checkStream.
function syncIfVisible() {
  if (!document.hidden) {
    sync();
  }
}
window.addEventListener('online', sync);

// Closing the page is safe while this browser has a copy of what still has to be sent:
// it is sent next time. Without a copy, the browser asks first. It has its own words for
// that. Safari on a phone never asks.
function warnBeforeLeaving(event) {
  if (!copySaved && hasUnsent()) {
    event.preventDefault();
  }
}
window.addEventListener('beforeunload', warnBeforeLeaving);
document.addEventListener('visibilitychange', syncIfVisible);
document.addEventListener('visibilitychange', checkStream);
setInterval(syncIfVisible, SYNC_EVERY_MS);
setInterval(checkStream, CHECK_STREAM_MS);

render();
readyToAdd();
sync();
checkStream();

// Offline use and "install" need https. On plain http the app still works as a page.
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('sw.js').catch(() => {});
}
