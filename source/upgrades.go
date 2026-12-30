package main

// The database remembers its version, and migrate runs the steps it hasn't had.
// A new database gets all of them. Never edit a step that is already in use: add
// another one instead.
var upgrades = []string{
	createVersion1, upgradeToVersion2, upgradeToVersion3, upgradeToVersion4, upgradeToVersion5,
	upgradeToVersion6,
}

// Version 1: one list for each person.
const createVersion1 = `
CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password TEXT NOT NULL,
	code_hash TEXT NOT NULL -- the last setup code used, empty if none was
);
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id),
	expires INTEGER NOT NULL
);
CREATE TABLE items (
	user_id INTEGER NOT NULL REFERENCES users(id),
	id TEXT NOT NULL,
	text TEXT NOT NULL,
	done INTEGER NOT NULL,
	deleted INTEGER NOT NULL,
	created INTEGER NOT NULL,
	rev INTEGER NOT NULL,
	PRIMARY KEY (user_id, id)
) WITHOUT ROWID;
CREATE INDEX items_rev ON items (user_id, rev);
PRAGMA user_version = 1;
`

// Version 2: many lists. An item belongs to a list, and `members` says who can
// see which list. Everyone's old items move into a first list called "To-Do".
//
// Revisions are now counted for the whole database and not for each person, so
// that a list can have several members later. Everything gets a revision above
// all the old ones, which makes every browser fetch it again.
const upgradeToVersion2 = `
CREATE TABLE lists (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	remove_done INTEGER NOT NULL, -- 1 if checking an item off removes it
	deleted INTEGER NOT NULL,
	created INTEGER NOT NULL,
	rev INTEGER NOT NULL
) WITHOUT ROWID;
CREATE TABLE members (
	user_id INTEGER NOT NULL REFERENCES users(id),
	list_id TEXT NOT NULL REFERENCES lists(id),
	PRIMARY KEY (user_id, list_id)
) WITHOUT ROWID;
CREATE TABLE new_items (
	list_id TEXT NOT NULL REFERENCES lists(id),
	id TEXT NOT NULL,
	text TEXT NOT NULL,
	done INTEGER NOT NULL,
	deleted INTEGER NOT NULL,
	created INTEGER NOT NULL,
	rev INTEGER NOT NULL,
	PRIMARY KEY (list_id, id)
) WITHOUT ROWID;

INSERT INTO lists (id, name, remove_done, deleted, created, rev)
	SELECT 'first-' || id, 'To-Do', 0, 0, 0, (SELECT coalesce(max(rev), 0) + 1 FROM items) FROM users;
INSERT INTO members (user_id, list_id)
	SELECT id, 'first-' || id FROM users;
INSERT INTO new_items (list_id, id, text, done, deleted, created, rev)
	SELECT 'first-' || user_id, id, text, done, deleted, created, (SELECT max(rev) + 1 FROM items) FROM items;

DROP TABLE items;
ALTER TABLE new_items RENAME TO items;
CREATE INDEX items_rev ON items (rev);
CREATE INDEX lists_rev ON lists (rev);
PRAGMA user_version = 2;
`

// Version 3: lists can be shared. Every list had one member, who becomes its owner.
//
//	role 'owner'    made the list, and decides who else is on it
//	role 'member'   uses the list
//	role 'invited'  may find the list, but hasn't added it yet
//
// A list gets its code when it is first shared, and until then code is NULL. The
// unique index makes the database refuse a second list with the same code.
//
// `extra` is a JSON object with everything about an item that has no column of
// its own, so a new kind of detail needs no change to the database.
//
// The lists get a new revision, which makes every browser fetch them again.
const upgradeToVersion3 = `
CREATE TABLE new_members (
	user_id INTEGER NOT NULL REFERENCES users(id),
	list_id TEXT NOT NULL REFERENCES lists(id),
	role TEXT NOT NULL,
	rev INTEGER NOT NULL, -- when this person added the list
	PRIMARY KEY (user_id, list_id)
) WITHOUT ROWID;
INSERT INTO new_members (user_id, list_id, role, rev)
	SELECT user_id, list_id, 'owner', 0 FROM members;
DROP TABLE members;
ALTER TABLE new_members RENAME TO members;
CREATE INDEX members_list ON members (list_id);

ALTER TABLE lists ADD COLUMN code TEXT;
CREATE UNIQUE INDEX lists_code ON lists (code);
UPDATE lists SET rev = 1 + max(
	(SELECT coalesce(max(rev), 0) FROM lists),
	(SELECT coalesce(max(rev), 0) FROM items));

ALTER TABLE items ADD COLUMN extra TEXT NOT NULL DEFAULT '{}';
PRAGMA user_version = 3;
`

// Version 4 changed only the page. This step keeps the database's number the same
// as the app's.
const upgradeToVersion4 = `
PRAGMA user_version = 4;
`

// Version 5: everything is an item. A list is an item with other items inside it,
// and each person has one item at the very top, called Home, which holds the rest.
//
//	items    one row for each item. `parent` is the item it is inside, and only a
//	         Home has none. `changed` is the number of its last change.
//	shares   who may see an item, with everything inside it. The owner's row is on
//	         their Home. For a member, `parent` and `position` say where they keep
//	         the item among their own.
//	changes  the history: what each change replaced, and with what. Rows are only
//	         ever added.
//
// `users.start_over` is for changes that can't be told item by item, such as
// losing a list: a browser with an older number gets everything again.
//
// An id used to be unique only within one list, so any repeats get a new one.
// Deleted rows had lost their text already, and are left behind.
const upgradeToVersion5 = `
CREATE TABLE next_items (
	id TEXT PRIMARY KEY,
	parent TEXT REFERENCES next_items(id),
	position REAL NOT NULL,
	owner INTEGER NOT NULL REFERENCES users(id),
	title TEXT NOT NULL,
	subtitle TEXT NOT NULL,
	note TEXT NOT NULL,
	when_done TEXT NOT NULL CHECK (when_done IN ('delete', 'done', 'none')),
	done_at INTEGER NOT NULL,
	due TEXT NOT NULL,
	created INTEGER NOT NULL,
	deleted INTEGER NOT NULL,
	new_items TEXT NOT NULL CHECK (new_items IN ('delete', 'done', 'none')),
	show_subtitles INTEGER NOT NULL,
	extra TEXT NOT NULL,
	code TEXT UNIQUE,
	changed INTEGER NOT NULL
) WITHOUT ROWID;
CREATE TABLE shares (
	user_id INTEGER NOT NULL REFERENCES users(id),
	item_id TEXT NOT NULL REFERENCES next_items(id),
	role TEXT NOT NULL,
	added_by INTEGER NOT NULL REFERENCES users(id),
	parent TEXT REFERENCES next_items(id),
	position REAL NOT NULL,
	PRIMARY KEY (user_id, item_id)
) WITHOUT ROWID;
CREATE TABLE changes (
	number INTEGER PRIMARY KEY,
	item_id TEXT NOT NULL,
	user_id INTEGER NOT NULL REFERENCES users(id),
	at INTEGER NOT NULL,
	before TEXT NOT NULL,
	after TEXT NOT NULL
);
ALTER TABLE users ADD COLUMN start_over INTEGER NOT NULL DEFAULT 0;
UPDATE users SET start_over = 1 + max(
	(SELECT coalesce(max(rev), 0) FROM lists),
	(SELECT coalesce(max(rev), 0) FROM items),
	(SELECT coalesce(max(rev), 0) FROM members));

-- Everyone's Home.
CREATE TEMP TABLE homes AS SELECT id AS user_id, lower(hex(randomblob(10))) AS id FROM users;
INSERT INTO next_items
	SELECT homes.id, NULL, 0, user_id, 'Home', '', '', 'none', 0, '', 0, 0, 'none', 0, '{}', NULL, start_over
	FROM homes JOIN users ON users.id = user_id;
INSERT INTO shares SELECT user_id, id, 'owner', user_id, NULL, 0 FROM homes;

-- The lists, in the order in which each person saw them.
CREATE TEMP TABLE places AS
	SELECT members.user_id, list_id, role, homes.id AS home,
		row_number() OVER (PARTITION BY members.user_id ORDER BY created, lists.id) AS position
	FROM members JOIN lists ON lists.id = list_id JOIN homes ON homes.user_id = members.user_id
	WHERE NOT deleted;
INSERT INTO next_items
	SELECT lists.id, home, position, user_id, lists.name, '', '', 'none', 0, '', created, 0,
		CASE WHEN remove_done THEN 'delete' ELSE 'done' END, 0, '{}', code, start_over
	FROM lists JOIN places ON list_id = lists.id JOIN users ON users.id = user_id
	WHERE role = 'owner';
INSERT INTO shares
	SELECT places.user_id, places.list_id, places.role, owners.user_id,
		CASE WHEN places.role = 'member' THEN places.home END, places.position
	FROM places JOIN places AS owners ON owners.list_id = places.list_id AND owners.role = 'owner'
	WHERE places.role != 'owner';

-- The to-dos, newest first. Nobody knows when the finished ones were done, so they
-- get the time of this upgrade.
INSERT INTO next_items
	SELECT CASE WHEN row_number() OVER (PARTITION BY items.id ORDER BY list_id) = 1
			AND NOT EXISTS (SELECT 1 FROM next_items WHERE next_items.id = items.id)
			THEN items.id ELSE lower(hex(randomblob(10))) END,
		list_id, row_number() OVER (PARTITION BY list_id ORDER BY items.created DESC, items.id),
		lists.owner, text, '', '', lists.new_items,
		CASE WHEN done THEN unixepoch() * 1000 ELSE 0 END, '', items.created, 0, 'done', 0, items.extra, NULL, lists.changed
	FROM items JOIN next_items AS lists ON lists.id = list_id
	WHERE NOT items.deleted;

DROP TABLE homes;
DROP TABLE places;
DROP TABLE items;
DROP TABLE members;
DROP TABLE lists;
ALTER TABLE next_items RENAME TO items;
CREATE INDEX items_parent ON items (parent);
CREATE INDEX items_changed ON items (changed);
CREATE INDEX shares_item ON shares (item_id);
CREATE INDEX changes_item ON changes (item_id);
PRAGMA user_version = 5;
`

// Version 6: an item can have a color and an icon. The versions of the app from 6 to
// 11 left the database alone, so from here on the two numbers are not the same: this
// step came with version 12 of the app.
const upgradeToVersion6 = `
ALTER TABLE items ADD COLUMN color TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN icon TEXT NOT NULL DEFAULT '';
PRAGMA user_version = 6;
`
