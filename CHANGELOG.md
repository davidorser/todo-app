# Changelog

What changed in each version of the to-do app, newest first. Every change to the app adds its own entry here.

The number in brackets is the git commit where that version ends. [DOCKER.md](DOCKER.md#update-it) explains how to update, and how to go back to an older version.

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
