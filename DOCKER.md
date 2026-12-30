# Run the to-do app with Docker

These steps are for a Linux server with git, Docker and Docker Compose. If `docker` answers "permission denied", put `sudo` in front of each `docker` command.

## Set it up

**1. Download the code.** This makes a folder called `todo`:

```
git clone https://github.com/davidorser/todo-app.git todo
cd todo
```

**2. Make the data folder and the settings file.**

```
mkdir -m 700 data
echo "TODO_USER=$(id -u):$(id -g)" > .env
```

The second line stores your user and group numbers. The app runs as you instead of as root, and you can edit its files.

The app uses port 8090. For another port, also run `echo "TODO_PORT=8091" >> .env` with the number you want.

**3. Build and start it.**

```
docker compose up -d
docker compose logs
```

The first time, this downloads the Go compiler, which uses about 2 GB of disk. The log should say `Running on port 8080`. That is the port inside the container. From outside it is 8090.

**4. List who may use it.** Open `data/users.txt` in a text editor and add one name on each line, followed by a one-time setup code. Make up your own code instead of using this one:

```
sam  maple-river-4827
```

**5. Open it.** Go to `http://your-server:8090/` and press **First time here?**

## Before you open it to the internet

On its own, this setup has no HTTPS, so passwords and lists cross the network unencrypted. Use it on a home network only, keep port 8090 closed on your router, and choose a password you use nowhere else. Phones also can't install the app or open it offline without HTTPS.

If the server uses the `ufw` firewall, it doesn't protect this port, because Docker's ports [go around it](https://docs.docker.com/engine/network/packet-filtering-firewalls/).

## Put it behind an HTTPS proxy

A proxy is a web server that receives every visit first, handles HTTPS, and passes the visit on to the right app. One proxy can serve many apps and many domains. [Caddy](https://caddyserver.com/docs/) is a simple one that also gets and renews the certificates.

`compose.proxy.yaml` prepares the app for a proxy that runs in a container on the same server. The app then opens no port at all, and the two talk over a Docker network called `web`.

**1. Make the network** and connect your proxy's container to it as well.

```
docker network create web
```

**2. Switch the app over.** Add this line to `.env`. It tells Docker Compose to read both files every time, so all other commands in this guide stay the same. Then run `docker compose up -d`.

```
COMPOSE_FILE=compose.yaml:compose.proxy.yaml
```

**3. Send visits to `todo:8080`.** In Caddy's settings file, the whole site is:

```
todo.example.com {
	reverse_proxy todo:8080
}
```

`http://your-server:8090/` stops working. To go back, remove the line from `.env` and run `docker compose up -d`.

With another proxy, make sure it keeps the original `Host` header and adds the visitor's address to `X-Forwarded-For`. The app uses that address to limit password guessing. The proxy must also pass on the replies from `/api/live` bit by bit, without collecting them first. Caddy does this by itself. If a proxy doesn't, the app still works, but changes from other people take up to 30 seconds to show up.

## Everyday jobs

Run these in the `todo` folder.

| Job | Command |
|---|---|
| Is it running? | `docker compose ps` |
| Read its messages | `docker compose logs` |
| Stop | `docker compose stop` |
| Start | `docker compose start` |
| Apply a change to `.env` | `docker compose up -d` |
| Back up | `docker compose exec todo /app/todo backup my-backup.sqlite3` |

It starts by itself after a crash or a reboot, unless you stopped it. Don't use the app's own `todo stop` command here, because Docker is in charge of stopping and starting it.

Edits to `data/users.txt` work at once, with no restart. [source/INSTALL.md](source/INSTALL.md) explains names, codes and forgotten passwords.

## Update it

```
git pull --ff-only && docker compose up -d
```

[QUICKTEST.md](QUICKTEST.md) has a script that also makes a backup first, and another one that makes a test copy with your own lists.

`git pull` downloads what changed, and `docker compose up -d` rebuilds the app and replaces the container. If the new code doesn't compile, the old version keeps running. `data` and `.env` aren't in the repository, so an update doesn't touch them.

Make code changes in another copy and push them to GitHub. Edits made in this folder can stop `git pull` from working.

**Go back to an older version:** find its number in the list, then switch to it.

```
git log --oneline
git switch --detach 1a2b3c4
docker compose up -d
```

`git switch main` followed by `docker compose up -d` returns to the newest. If a version changes how the database is laid out, going back also needs a backup from before that update, so make one before you update.

Versions 2, 3, 5 and 12 in the [changelog](CHANGELOG.md) changed the layout. The first time a version like that starts, it saves the old database in `data`. The copy's name is `before-lists-` for version 2, `before-version-3-` for version 3, `before-version-5-` for version 5 and `before-version-6-` for version 12, followed by the date and time and `.sqlite3`. To go back past that version, run `git switch` first, then restore that file as described under Backups, but end with `docker compose up -d` in place of `docker compose start`. Changes made since the update are lost.

**Update automatically (optional):** run `crontab -e` and add this line, with your own path to the folder. It checks GitHub every night at 05:30.

```
30 5 * * * cd $HOME/todo && (date; git pull --ff-only && docker compose up -d) >>update.log 2>&1
```

Whatever is on the `main` branch then goes live without anyone looking at it first. It also starts the app again if you had stopped it.

## Backups

Everything worth keeping is in the `data` folder. The backup command is safe while the app is running, and puts the copy in that same folder. Copy it to another machine too, because a copy on the same drive won't survive that drive failing. Each backup needs a new file name.

To copy the whole folder instead, run `docker compose stop` first and `docker compose start` afterwards.

The app writes every change to `todo.sqlite3` before it says **Saved**, and no other file is needed once it has stopped. While it runs, and if you only pause the container, there can be a `todo.sqlite3-journal` for a moment. A backup program that copies `data` then has to take both files.

To restore:

```
docker compose stop
cp data/my-backup.sqlite3 data/todo.sqlite3
docker compose start
```

## What Docker is doing

- **An image** is a packed set of files, like a compiled program ready to ship. `source/Dockerfile` is the recipe for making it, a bit like a makefile.
- **A container** is a running copy of an image. It sees only its own files and has its own network ports. It is not a virtual machine: the app is an ordinary process on the server, walled off from the rest.
- **`compose.yaml`** says how to run the container: which port, which folder, which user.

Anything a container writes inside itself is lost when it is replaced. That is why `compose.yaml` connects the `data` folder on the server to `/app/data` in the container. They are the same folder seen from two places.

The Go program is the same as the one you can run without Docker. Go puts its libraries into the program itself, much like static linking in C, so the image holds just one file.

`docker compose stop` sends the app the signal `SIGTERM`. In `main.go`, `serve` waits for that signal, finishes the requests in progress and closes the database.

## Remove it

`docker compose down` removes the container and keeps your data. Deleting the `todo` folder afterwards deletes the lists too.

Don't run `git clean -x` in this folder. It deletes everything git ignores, which includes your lists.
