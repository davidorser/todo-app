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

## Install with Docker

Docker is the easiest way to run the app on your own Linux server. It builds the app from the source code and starts it again after a crash or a reboot. You need git, Docker and Docker Compose on the server, but not Go.

**[DOCKER.md](DOCKER.md) has every step:** first setup, HTTPS, updates and backups.

To run it without Docker, follow [source/INSTALL.md](source/INSTALL.md) instead.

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

The [development timeline](https://docs.google.com/document/d/1d54iiLT3OPG2zap7Hdg1JkDeCZ_IUwlSI-1IYS3Ilis/edit) lists what was built when, with estimates of the time spent on each step.
