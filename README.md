# To-do app

Small to-do list app. Runs on phones and computers. Features so far:
* Lists can hold other lists and to-dos, as deep as you like.
* Each list can keep its checked items, as for packing, or delete them, as for groceries.
* Any item can have a note, for longer text such as cooking steps.
* Import a list from pasted text or a text file, or your lists and notes from Google Keep.
* Lists are sharable between users, and everyone on a list can share it further.
* Changes show up on everyone's screen in less than a second.
* Every change is recorded, for a history that the page will show in a later version.

One Go program serves a javascript web page, handles sign-in and keeps everyone's lists in a SQLite database. Designed to be easily spun up in docker on any Linux box.

| Where | What it is |
|---|---|
| [DOCKER.md](DOCKER.md) | Install and update it with Docker. Start here. |
| [QUICKTEST.md](QUICKTEST.md) | Make a test copy with your own lists, and update the live app. Each has a script. |
| [CHANGELOG.md](CHANGELOG.md) | What changed in each version |
| [ROADMAP.md](ROADMAP.md) | What may come next |
| [compose.yaml](compose.yaml) | How Docker runs it: port, folder and user |
| [source](source) | The Go and JavaScript code, and the `Dockerfile` that packs it |
| [source/WALKTHROUGH.md](source/WALKTHROUGH.md) | A tour of the code for a C or C++ programmer |
| [source/INSTALL.md](source/INSTALL.md) | Run it without Docker or administrator rights |

## Import a list

Press **Import** and paste text such as this, or choose a text file with it:

```
# Camping trip
## Food
Marshmallows
[x] Coffee
## Gear
Tent
    Poles
    Pegs
```

| In the text | What it becomes |
|---|---|
| A line | An item. Empty lines are skipped |
| `# ` on the first line | The name of the list. Without it, the name of the file is used, or you type one |
| Spaces or a tab before a line | It goes inside the line above that is further to the left |
| `## ` | A heading: an item with no checkbox. The lines below it go inside, up to the next heading. `### ` goes inside `## `, and so on |
| `[x] ` | An item that is already checked off |
| `[ ] ` | An item with a checkbox, even in a list that you import without checkboxes |
| `- `, `* `, `+ ` or `• ` before an item | Left out |

**From Microsoft To Do:** choose **Email list** in the "..." menu of a list, copy all the text of the email, and paste it into **Import**. Steps go inside their task, and notes stay with it. Due dates and the star for important tasks stay in the text. If you choose **No Checkbox**, only the completed tasks have one.

**From Google Keep:** make an export at [takeout.google.com](https://takeout.google.com) with only Keep selected, as a zip file. Google tells you when you can download it. Choose that file in **Import**, without unpacking it. Before you create anything, the page shows which lists you will get:

* Each checklist becomes a list, with its checked items checked off. If it has no name, it gets the date you made it.
* All other notes go together in one list, **Google Keep notes**. A note without a title gets its first line as the title.
* Pictures, labels, colors and the people you share with stay behind, and so does everything in the trash. Google's file doesn't say which items were inside others, so they all come in at the same level.

To bring over only some notes, unpack the zip file and choose their `.json` files. One import can have up to 1,000 items.

This is a small part of Markdown, so lists from many other apps work as they are. The list is an ordinary one afterwards, and you can move it into another list in its settings.

## Build it

`INSTALL.md` starts from a ready-made program, which isn't in this repository. To make it yourself with Go 1.27 or newer, run this in the `source` folder, then continue from step 2 of that guide:

```
CGO_ENABLED=0 go build -o todo .
```

People's lists, names, setup codes and passwords stay on your server. `.gitignore` keeps them out of this repository.
