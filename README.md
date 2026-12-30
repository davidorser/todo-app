# To-do app

Small to-do list app. Runs on phones and computers. Features so far:
* Lists can hold other lists and to-dos, as deep as you like.
* Each list can keep its checked items, as for packing, or delete them, as for groceries.
* Lists are sharable between users, and everyone on a list can share it further.
* Changes show up on everyone's screen in less than a second.
* Every change is recorded, for a history that the page will show in a later version.

One Go program serves a javascript web page, handles sign-in and keeps everyone's lists in a SQLite database. Designed to be easily spun up in docker on any Linux box.

| Where | What it is |
|---|---|
| [DOCKER.md](DOCKER.md) | Install and update it with Docker. Start here. |
| [QUICKSTART.md](QUICKSTART.md) | Make a test copy with your own lists, and update the live app. Each has a script. |
| [CHANGELOG.md](CHANGELOG.md) | What changed in each version |
| [ROADMAP.md](ROADMAP.md) | What may come next |
| [compose.yaml](compose.yaml) | How Docker runs it: port, folder and user |
| [source](source) | The Go and JavaScript code, and the `Dockerfile` that packs it |
| [source/WALKTHROUGH.md](source/WALKTHROUGH.md) | A tour of the code for a C or C++ programmer |
| [source/INSTALL.md](source/INSTALL.md) | Run it without Docker or administrator rights |

`INSTALL.md` starts from a ready-made program, which isn't in this repository. To make it yourself with Go 1.27 or newer, run this in the `source` folder, then continue from step 2 of that guide:

```
CGO_ENABLED=0 go build -o todo .
```

People's lists, names, setup codes and passwords stay on your server. `.gitignore` keeps them out of this repository.
