# To-do app

Small to-do list HTML/JavaScript app. Server in Go runs on Linux/Docker, phones and computers connect with a browser.

Features so far:
* A list is a ToDo item, lists can hold other lists, as deep as you like.
* Any list can be shared between users, and everyone who has it can share it further.
* Lists can have a color and an icon.
* Lists can have a title, subtitle and long note.
* Lists can have a due date.
* Each list can keep its checked items, as for packing, or delete them, as for groceries.
* Import your lists from Microsoft To Do and Google Keep, or from any text.
* Changes (check marks) show up on everyone's screen in less than a second.
* Every change is recorded in a log, future features will allow roll backs.

One Go program serves a javascript web page, handles sign-in and keeps everyone's lists in a SQLite database. Designed to be easily spun up in docker on any Linux box.

Useful Files:
| File | Description |
|---|---|
| [DOCKER.md](DOCKER.md) | Install and update it with Docker. Start here. |
| [IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md) | Bring over lists from Microsoft To Do, Google Keep or a text file |
| [CHANGELOG.md](CHANGELOG.md) | What changed in each version |
| [ROADMAP.md](ROADMAP.md) | What may come next |
| [QUICKTEST.md](QUICKTEST.md) | Make a test copy with your own lists, and update the live app. Each has a script. |
| [compose.yaml](compose.yaml) | How Docker runs it: port, folder and user |
| [source](source) | The Go and JavaScript code, and the `Dockerfile` that packs it |
| [source/WALKTHROUGH.md](source/WALKTHROUGH.md) | A tour of the code for a C or C++ programmer |
| [source/INSTALL.md](source/INSTALL.md) | Install it without Docker: download Go, build the app and start it |

## Import Feature

**Import** Supports:

* **Microsoft To Do:** choose **Email list** in the menu of a list, copy the text, and paste it.
* **Google Keep:** choose the zip file that you get from Google Takeout.
* **Text Input:** paste text, or choose a text file, with one item on each line.

[IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md) has the steps, what comes along, and the text format.

## Build it

With Go 1.27 or newer, run this in the `source` folder. [source/INSTALL.md](source/INSTALL.md) has every step, from downloading Go to signing in.

```
CGO_ENABLED=0 go build -o todo .
```

People's lists, names, setup codes and passwords stay on your server. `.gitignore` keeps them out of this repository.

## Information

### License

Copyright (C) 2026 David John Orser

This project is licensed under the GNU Affero General Public License, version 3. You may use, change and share it. If you share it, or let other people use a changed version over a network, you have to offer them its source code under the same license. [LICENSE](LICENSE) has the full terms.

For other commercial terms, contact me at davidorser [at] gmail [dot] com.

### Development timeline

The to-do app is a web app for keeping and sharing lists on any phone or computer. One Go program serves the page, handles sign-in and stores everyone's lists in a SQLite database, and the page itself is plain JavaScript with no framework. It runs in Docker on a home server, or from an ordinary Linux account without Docker. The long-run goal is one app for to-dos, notes, recipes, shopping lists and memory aids, built in small steps. This timeline covers the first week, from the first request to version 13.

All dates are in 2026 and all times are Mountain Time. Versions 2 to 13 are listed at the time they were merged into the main code. The [changelog](CHANGELOG.md) has the full details. The last two columns are estimates: David's hours come from message and commit times, and Claude's share is a percentage of one weekly usage allowance.

| Time | Work or feature | David (hours) | Claude (% of week) |
|---|---|--:|--:|
| Thu Dec 24, 10:03 AM | Project started | &lt;0.1 | ~0 |
| Thu Dec 24, 10:06 AM | First working to-do list: plain web files on Apache, with a separate list on each device | 0.1 | 0.2 |
| Thu Dec 24, 10:57 AM | Rebuilt as one Go program with a SQLite database, sign-in, and the same list on all of a person's devices | 0.9 | 0.9 |
| Thu Dec 24, 2:11 PM | Docker setup and install guide for the home server | 0.25 | 0.3 |
| Fri Dec 25, 7:34 AM | **Version 1:** code and guides put on GitHub | 0.6 | 0.3 |
| Sat Dec 26, 9:00 AM | Live on the internet with HTTPS, through a shared Caddy proxy on the home server | 1.75 | 1.2 |
| Mon Dec 28, 6:47 AM | **Version 2:** several named lists, each with its own rule for checked items | 1.25 | 0.9 |
| Mon Dec 28, 6:36 PM | **Version 3:** lists shared between people, found by name or by a unique code | 0.9 | 1.4 |
| Tue Dec 29, 10:24 PM | **Versions 4 and 5:** a list of lists in place of the buttons at the top, one structure for lists and to-dos, and a record of every change | 1.5 | 2.8 |
| Tue Dec 29, 11:31 PM | **Version 6:** lists inside lists to any depth, drag to rearrange, and scripts for test copies and updates | 1 | 1.4 |
| Wed Dec 30, 8:35 AM | **Version 7:** changes show on everyone's screen in under a second (down from every 30 seconds) | 0.5 | 0.9 |
| Wed Dec 30, 1:53 PM | **Versions 8 and 9:** import from text and Microsoft To Do, and a note on any item | 1.25 | 1.9 |
| Wed Dec 30, 2:31 PM | **Version 10:** clearer choices for checked items, arrows on the left, and an Add note button | 0.6 | 1.1 |
| Wed Dec 30, 2:59 PM | **Version 11:** import from Google Keep, with a guide to importing | 0.5 | 1.1 |
| Wed Dec 30, 3:53 PM | Load test on a cloud machine: about 180 people at once with a 1-second response | 0.1 | 0.4 |
| Wed Dec 30, 4:10 PM | **Version 12:** colors, icons, subtitles, due dates, sharing at any level, and a question before deleting | 1 | 1.7 |
| Thu Dec 31, 9:27 AM | **Version 13:** Google Keep imports of up to 25,000 items, a choice of which notes to bring, and a progress bar | 1.25 | 1.1 |
| | **Total** | **about 13.5 hrs** | **about 0.18 wk** |
