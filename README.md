# To-do app

Small to-do list app. Runs on phones and computers. Features so far:
* Lists can hold other lists and to-dos, as deep as you like.
* Each list can keep its checked items, as for packing, or delete them, as for groceries.
* Any item can have a note, for longer text such as cooking steps, and a due date.
* Lists can have a color and an icon.
* Import your lists from Microsoft To Do and Google Keep, or from any text.
* Any list or item can be shared between users, and everyone who has it can share it further.
* Changes show up on everyone's screen in less than a second.
* Every change is recorded, for a history that the page will show in a later version.

One Go program serves a javascript web page, handles sign-in and keeps everyone's lists in a SQLite database. Designed to be easily spun up in docker on any Linux box.

| Where | What it is |
|---|---|
| [DOCKER.md](DOCKER.md) | Install and update it with Docker. Start here. |
| [QUICKTEST.md](QUICKTEST.md) | Make a test copy with your own lists, and update the live app. Each has a script. |
| [IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md) | Bring over lists from Microsoft To Do, Google Keep or a text file |
| [CHANGELOG.md](CHANGELOG.md) | What changed in each version |
| [ROADMAP.md](ROADMAP.md) | What may come next |
| [compose.yaml](compose.yaml) | How Docker runs it: port, folder and user |
| [source](source) | The Go and JavaScript code, and the `Dockerfile` that packs it |
| [source/WALKTHROUGH.md](source/WALKTHROUGH.md) | A tour of the code for a C or C++ programmer |
| [source/INSTALL.md](source/INSTALL.md) | Run it without Docker or administrator rights |

## Import a list

**Import** makes lists from what you already have in another app:

* **Microsoft To Do:** choose **Email list** in the menu of a list, copy the text, and paste it.
* **Google Keep:** choose the zip file that you get from Google Takeout.
* **Anything else:** paste text, or choose a text file, with one item on each line.

[IMPORT_INSTRUCTIONS.md](IMPORT_INSTRUCTIONS.md) has the steps, what comes along, and the text format.

## Build it

`INSTALL.md` starts from a ready-made program, which isn't in this repository. To make it yourself with Go 1.27 or newer, run this in the `source` folder, then continue from step 2 of that guide:

```
CGO_ENABLED=0 go build -o todo .
```

People's lists, names, setup codes and passwords stay on your server. `.gitignore` keeps them out of this repository.
