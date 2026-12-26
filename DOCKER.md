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

## Turn on HTTPS

Until you do this, passwords and lists cross the network unencrypted. Use the app on a home network only, and keep the port closed on your router. Phones also need HTTPS to install the app or open it offline.

The app gets a free certificate from [Let's Encrypt](https://letsencrypt.org/) and renews it by itself. To prove the name is yours, Let's Encrypt connects to port 443 of that name and expects an answer from the app. So port 443 has to stay reachable from the internet, for renewals too.

**1. Point a name at the server.** In your DNS settings, add an A record, such as `todo` in `example.com`, with the server's public IP address.

**2. Let port 443 through.** On a home network, forward TCP port 443 on the router to port 443 on the server.

**3. Protect accounts nobody has claimed yet.** In `data/users.txt`, give a setup code to everyone who hasn't signed in so far.

**4. Add two lines to `.env`,** with your own name. If there is already a `TODO_PORT` line, change that one.

```
TODO_DOMAIN=todo.example.com
TODO_PORT=443
```

**5. Restart it and open it.** Run `docker compose up -d`, then go to `https://todo.example.com/`. The first visit takes a few seconds, because that is when the app asks for its certificate.

The old `http://` address stops working. To go back, remove the two lines and run `docker compose up -d` again.

**If it doesn't open,** run `docker compose logs --tail 20`.

| The log says | Meaning |
|---|---|
| `no viable challenge type found` | Let's Encrypt couldn't reach the app. Check the DNS record and port 443. |
| `host "..." not configured` or `missing server name` | Someone used another name or the bare IP address. Harmless. |
| nothing new | Your visit didn't reach the server. Check the DNS record and port 443. |

Let's Encrypt [limits failed tries](https://letsencrypt.org/docs/rate-limits/), and each visit can be one. Fix the cause before trying again, and wait an hour if you have tried many times.

If it opens on mobile data but not at home, the router can't lead you back to your own public address. Look for a router setting called NAT loopback or hairpin NAT, or have your home DNS answer that name with the server's home address.

If the server uses the `ufw` firewall, it doesn't protect the app's port, because Docker's ports [go around it](https://docs.docker.com/engine/network/packet-filtering-firewalls/).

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

`git pull` downloads what changed, and `docker compose up -d` rebuilds the app and replaces the container. If the new code doesn't compile, the old version keeps running. `data` and `.env` aren't in the repository, so an update doesn't touch them.

Make code changes in another copy and push them to GitHub. Edits made in this folder can stop `git pull` from working.

**Go back to an older version:** find its number in the list, then switch to it.

```
git log --oneline
git switch --detach 1a2b3c4
docker compose up -d
```

`git switch main` followed by `docker compose up -d` returns to the newest. If a version changes how the database is laid out, going back also needs a backup from before that update, so make one before you update.

**Update automatically (optional):** run `crontab -e` and add this line, with your own path to the folder. It checks GitHub every night at 05:30.

```
30 5 * * * cd $HOME/todo && (date; git pull --ff-only && docker compose up -d) >>update.log 2>&1
```

Whatever is on the `main` branch then goes live without anyone looking at it first. It also starts the app again if you had stopped it.

## Backups

Everything worth keeping is in the `data` folder. The backup command is safe while the app is running, and puts the copy in that same folder. Copy it to another machine too, because a copy on the same drive won't survive that drive failing. Each backup needs a new file name.

To copy the whole folder instead, run `docker compose stop` first and `docker compose start` afterwards.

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
