# Changelog

What changed in each version of the to-do app, newest first. Every change to the app adds its own entry here.

The number in brackets is the git commit where that version ends. The newest version may have only a link to its pull request, which shows the commit once it is merged. [DOCKER.md](DOCKER.md#update-it) explains how to update, and how to go back to an older version.

## Version 14: the right number next to an item

31 December 2026 ([PR 18](https://github.com/davidorser/todo-app/pull/18))

**Fixed**

- The number next to an item with others inside it is now always how many are still to do, at every level. When everything inside was checked off, it showed how many items there were instead, so a finished list looked unfinished. Now there is no number then.

**Changed**

- An item with only plain items inside, which have a dot and no checkbox, no longer has a number either. Open it to see how many there are.

**Before you update**

- There is no change to the database. Reload pages that are still open.

## Version 13: big imports, and choosing what to import

31 December 2026 (`5473945`, [PR 15](https://github.com/davidorser/todo-app/pull/15))

**Added**

- **Import** shows a checkbox for each note from Google Keep, so you can leave some out. One more checkbox at the top is for all of them. A note that is too long can't be checked and is shown first. Before, one such note stopped the whole import.
- A progress bar while **Import** reads files from Google Keep, and another at the top of the page while a big import is saved on the server. The second one shows for anything over 200 items.
- If your lists are too big for this browser to keep an offline copy, the line at the bottom of the page says so. The browser then also asks before you close the page while something still has to be saved. Safari on a phone never asks.

**Changed**

- One import from Google Keep can have 25,000 items. It was 1,000, which 1,500 notes would always go over. Every line of a checklist counts as an item. Pasted text and text files can still have 1,000.
- The lists from one import from Google Keep go together inside a list called **Google Keep**. With hundreds of checklists, your own lists would be hard to find between them. It also means that you can delete the whole import at once. A single list still goes straight into your lists.
- A text note from Google Keep that is written as a list becomes a list, like a checklist. That is when more than half of its lines start with a dash, star, bullet, checkbox or number. All other text stays in one piece, as the note of one item.
- A big import is saved more than twice as fast, because the page no longer pauses between requests. In a test, 9,000 items took 7 seconds instead of 19.
- **Import** reads only the notes from the zip file, and skips over the pictures. Before, it loaded the whole file into memory, which could be too much for a phone.

**Fixed**

- A list with hundreds of items was slow to open when there were thousands of items in all. In a test with a slowed-down browser, a list of 750 notes took 2.7 seconds. Now it takes about 0.1.
- If you import only one text note from Google Keep, it no longer gets a **Google Keep notes** list around it. It has its own place in your lists, with its text as the note.

**Before you update**

- There is no change to the database. Reload pages that are still open.

## Version 12: colors, due dates, and sharing anything

30 December 2026 (`9a6bad3`, [PR 14](https://github.com/davidorser/todo-app/pull/14))

**Added**

- **Color and icon** in the settings of a list. Everyone who shares the list sees the same ones, and only its owner can change them.
- **Due** in the settings of an item: a date, and a time if you like. It shows below the title, in red once it has passed.
- **Subtitle** in the settings of an item, for a smaller second line. A list shows the subtitles of its items if you switch that on in its settings. Any item shows its own when you open it.
- **Show password** on the sign-in page.
- The sign-in page says that privacy is not guaranteed, and why.
- An open item that can be checked off has its checkbox next to the title too.

**Changed**

- Anything can be shared, at any level: a list inside a list, or a single to-do. People get it with everything inside it, but nothing that it is inside.
- If someone shares something with you, you can keep it inside any list of your own. Drag it there, or choose the place in its settings. Nobody else sees where you keep it. If that place is deleted, it goes back to your lists.
- **Delete** and **Clear done** ask first. The question says how many items are inside, and who else will lose them. **Undo** still works afterwards.
- An item that is shared by itself stays under **Done** when it is checked off, even if it is set to be deleted. To delete it, stop sharing it first.
- **Import** from Google Keep keeps the color of each note, and the web addresses saved with it. It also stores labels, dates and the names of pictures out of sight, so that a later version can use them.
- **Import** from Microsoft To Do reads due dates, such as the one in "Call mom - Due Tomorrow". A date that it can't read stays in the title.

**Fixed**

- If a list was shared with you, and then also something bigger with that list in it, the page kept saying that a list was waiting.
- The help on the **Import** page has the right steps for a big list from Microsoft To Do.

**Before you update**

- The database has a new layout, with a place for colors and icons. The first start saves a copy of the old one in the `data` folder as `before-version-6-`, the date and time, then `.sqlite3`. The 6 counts database layouts, not versions of the app.
- Older versions can't open the new layout. Going back means restoring that copy, and loses what was changed since.
- Reload pages that are still open.

## Version 11: import from Google Keep

30 December 2026 (`da68704`, [PR 13](https://github.com/davidorser/todo-app/pull/13))

**Added**

- **Import** reads the zip file that Google Takeout makes of your Google Keep notes. Each checklist becomes a list, with its checked items checked off. All other notes go together in a list called **Google Keep notes**. [IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md#from-google-keep) explains how to get the file.
- Before you create the lists, the page shows which ones you will get. It also counts the pictures and the notes from the trash, which are left out.
- You can also unpack the zip file and choose some of its `.json` files.
- [IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md) has the steps for Microsoft To Do, Google Keep and other text, and what each message on the page means.

**Changed**

- The help on the **Import** page has the steps for Microsoft To Do and Google Keep, each under its own heading.

**Fixed**

- Right after signing in, Tab goes to the **Add** box again, and not to **Add note**.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 5. Reload pages that are still open.

## Version 10: clearer choices, arrows on the left, and an Add note button

30 December 2026 (`326e4d8`, [PR 11](https://github.com/davidorser/todo-app/pull/11))

**Added**

- **Add note**, below the title of any open item that you can change. The box to write in opens right there, with no need for the settings. **Edit note** now works the same way. If you go somewhere else before you press **Save**, the text is saved too.

**Changed**

- The settings now ask what happens "When this item is checked off:" and "When new items inside this item are checked off:". The choices are to keep it, to delete it, or to have no checkbox at all, each with examples. **Import** has the same choices. They do the same as before, and what you chose earlier stays.
- The arrow that unfolds an item is now at the left end of its row, before the checkbox or dot. An item with no checkbox shows its dot even when it has something inside.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 5. Reload pages that are still open.

## Version 9: notes

30 December 2026 (`ffc3098`, [PR 12](https://github.com/davidorser/todo-app/pull/12))

**Added**

- Every item and list can have a note of up to 10,000 characters, for longer text such as cooking steps. Write it in the item's **Settings**. It shows when you open the item, with its line breaks.
- An item with a note has a page icon on its row, in place of the list icon. Both open the item.
- Two people can change the same note at once. If they change different lines, both changes stay. If they change the same line, both versions stay, one below the other.

**Changed**

- After you open an item, one press of Tab goes to the **Add** box. The cursor no longer jumps there by itself when you save an item's settings or make a new list.
- The list icon is lighter on items with nothing inside. It still opens them, so that you can add things.
- **Import** keeps the notes from Microsoft To Do as notes, exactly as they were written.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 5. Reload pages that are still open to see notes.

## Version 8: import a list from text

30 December 2026 (`db967e1`, [PR 10](https://github.com/davidorser/todo-app/pull/10))

**Added**

- **Import**, below **+ New list**, makes a new list from text that you paste or take from a text file. Each line becomes an item. Before you create the list, the page says how many items it will have, and you can still change the text.
- Items can go inside others, be checked off already, or stand below headings. [IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md#from-any-other-text) shows the format, and so does the form itself.
- Import also reads the text that Microsoft To Do makes with **Email list**. Steps go inside their task, and completed tasks are checked off already.
- One import can have up to 1,000 items of up to 500 characters each. If something doesn't fit, the page says which line and imports nothing.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 5. Reload pages that are still open to get the new button.

## Version 7: changes show up at once

30 December 2026 (`7480da7`, [PR 8](https://github.com/davidorser/todo-app/pull/8))

**Changed**

- When someone adds, checks off or changes something, everyone else who has the app open sees it in less than a second. Before, it could take 30 seconds. While the page is showing, it keeps a connection to the server open, and the server uses it to say that something changed.
- After a lost connection, the page connects again by itself and gets what it missed. It also says "Offline" sooner.
- If a change from someone else arrives while you are pressing a button, the page waits until you let go before it redraws, so that your tap still counts.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 5. Reload pages that are still open, because an old page keeps checking only every 30 seconds.

## Version 6: lists inside lists

29 December 2026 (`7fb35fd`, [PR 6](https://github.com/davidorser/todo-app/pull/6))

**Added**

- Any item can hold other items, as deep as you like. The list icon on its row opens it, so that you can add things inside. The button above the title leads one level up.
- An arrow next to an item with something inside unfolds it in place. Checking off an item folds it shut and leaves what is inside as it was.
- A third choice for items: no checkbox, only a dot. It suits categories, names and recipe steps.
- The gear icon on each row opens the item's settings: what checking it off does, what new items inside it start with, and what it is inside.
- With a mouse, drag any row to another place. This also works between the lists on the left and the open list, and into the middle of another row to put it inside. On a touch screen, press **Arrange** first to get a handle on each row. The handles also work with the up and down keys. Moving something to another list can be undone.
- If moving something means that more people can see it, the settings name them before you save. After dragging, the Undo bar does.
- [QUICKTEST.md](QUICKTEST.md), called `QUICKSTART.md` at the time, with `todo-copy.sh` to make a test copy with your own lists, and `todo-update.sh` to back up and update the live app.

**Changed**

- Tapping the title above an open list edits it, as it does on the rows. **Edit list** is now called **Settings**.
- Checking off an item that goes away when checked asks first if there are unfinished items inside.
- A list's rule for checked items is now two settings. If you change what new items start with, the items that still have the old setting change too. Lists inside it keep theirs.

**Fixed**

- If you checked something off, quickly deleted its list and pressed Undo, the check mark could get lost.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 5.

## Version 5: one structure for everything

29 December 2026 (`445fcef`, [PR 4](https://github.com/davidorser/todo-app/pull/4))

This version changes how everything is stored, to make room for lists inside lists, notes, subtitles and due dates. The page looks almost the same for now.

**Added**

- Everyone on a list can share it with more people. The page shows who added whom. The owner can remove anyone, and others can remove the people they added.
- The server records every change: who made it, when, and what was there before. The page can't show this history yet, but it starts with this version.

**Changed**

- Lists and to-dos are now the same thing, an item, and an item can hold other items. The page still shows two levels.
- If two people change different things about the same item, both changes are kept. Before, renaming an item could undo someone else's check mark.
- New lists go to the top, as new items already did.
- Undo after deleting a list brings back the same list, not a copy of it.
- Deleted items stay in the history on the server. Before, their text was erased.

**Fixed**

- Pressing Enter after editing an item closes the edit box. Before, it opened again at once.

**Before you update**

- The database has a new layout. The first start saves a copy of the old one in the `data` folder as `before-version-5-`, the date and time, then `.sqlite3`. This works straight from any earlier version.
- A page that is still open from before the update says "Offline" until it is reloaded. Changes made on it are kept and sent after that.
- Older versions can't open the new layout. Going back means restoring that copy, and loses what was changed since.

## Version 4: a better way to switch lists

28 December 2026 (`8090f92`, [PR 3](https://github.com/davidorser/todo-app/pull/3))

**Changed**

- The row of list buttons at the top is gone. Lists now run down the page, so there is room for as many as you like, with their full names.
- On a phone, **All lists** above the list's name opens a screen with every list. Tap one to open it.
- On a computer, or a tablet that is wide enough, the lists stay in a column on the left.
- **New list** and **Find a list** are below the lists.

**Added**

- Each list shows how many things are left to do, whether you share it, and whose it is if someone shared it with you.

**Before you update**

- Nothing to prepare. The database layout is the same as in version 3.

## Version 3: sharing lists

28 December 2026 (`6906386`, [PR 2](https://github.com/davidorser/todo-app/pull/2))

**Added**

- **Share**, on each list. The owner types the name another person signs in with. Each list has its own separate set of people, and the owner can remove anyone at any time.
- **Find a list**, which searches the lists shared with you by name or by code. Several lists can have the same name, but every shared list has a code of its own, such as `KQ4M-X7RP`. Someone who isn't on a list can't find it, even with the code.
- A line at the top when someone has shared a list with you that you haven't added yet.
- **Leave this list**, for the people a list is shared with.
- Room on each item for details to come, such as a longer note or a link to another list. Adding one won't need a new database layout. Nothing on the page uses this yet.

**Changed**

- Only a list's owner can rename it, delete it or change its rule for checked items. Everyone on it can add, edit, check off and delete items.
- A shared list can't be deleted until its owner stops sharing it.

**Before you update**

- The database has a new layout. The first start saves a copy of the old one in the `data` folder as `before-version-3-`, the date and time, then `.sqlite3`. Lists and items stay as they are, and each list belongs to the person who has it now.
- This also works straight from version 1.
- Older versions can't open the new layout. Going back means restoring that copy.

## Version 2: named lists

28 December 2026 (`48d6f51`, [PR 1](https://github.com/davidorser/todo-app/pull/1))

**Added**

- Several named lists. Buttons at the top switch between them, and **Edit list** renames or deletes a list.
- A rule for checked items on each list. A list either keeps them under Done, as for packing, or removes them, as for groceries.
- **Uncheck all**, to use a list again from the start.

**Changed**

- Undo now also covers checking off an item in a list that removes them, **Uncheck all** and deleting a list.

**Before you update**

- The database has a new layout. The first start saves a copy of the old database in the `data` folder, then moves each person's items into a list called "To-Do".
- Version 1 can't open the new layout. Going back to it means restoring that copy.

## Version 1: one shared to-do list

25 December 2026, with the HTTPS proxy support added on 26 December (`cb533dd`)

**Added**

- One to-do list for each person, the same on all their phones and computers. Items can be added, edited, checked off and deleted, with Undo after deleting.
- Offline use. Changes are kept in the browser and sent when the connection returns. This needs HTTPS, and so does installing the app on a phone.
- Sign-in for the people named in `users.txt`. Each person chooses a password the first time, with an optional one-time setup code. A new code resets a forgotten password.
- One Go program that serves the page and keeps the lists in a SQLite file. It runs with Docker, or without it from an ordinary account.
- A backup command that is safe while the app is running.
- Support for running behind an HTTPS proxy such as Caddy, with `compose.proxy.yaml`.
