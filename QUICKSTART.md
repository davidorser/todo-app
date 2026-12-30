# Quick start: test a new version, then update

Two jobs for a server that already runs the app, each with a script:

1. **[Make a test copy](#make-a-test-copy)** of the app with your real lists, on its own port. Try a new version there first.
2. **[Update the live app](#update-the-live-app)**, with a backup made just before.

To install the app for the first time, use [DOCKER.md](DOCKER.md).

The examples assume that the live app is in `/opt/docker/todo`. The scripts work from the folder that holds your copies, so start there, as yourself and without `sudo`:

```
cd /opt/docker
```

The scripts come with the app, in its own folder. If yours is older and doesn't have them yet, download them once and use `bash /tmp/todo-copy.sh` and `bash /tmp/todo-update.sh` in the commands below:

```
curl -fsSL -o /tmp/todo-copy.sh https://raw.githubusercontent.com/davidorser/todo-app/main/todo-copy.sh
curl -fsSL -o /tmp/todo-update.sh https://raw.githubusercontent.com/davidorser/todo-app/main/todo-update.sh
```

## Make a test copy

```
todo/todo-copy.sh todo todo-test 8091
```

This makes `/opt/docker/todo-test` from the newest version, with a copy of the database and `users.txt` from `todo`. It ends by showing the address. Sign in there with your usual name and password.

To test a branch that isn't merged yet, add its name:

```
todo/todo-copy.sh todo todo-test 8091 branch-name
```

- **The live app keeps running,** and its files stay as they are. After this, changes in one copy don't show up in the other.
- **Nothing is overwritten.** The script stops if the folder, the name or the port is already in use.
- **The test copy uses plain HTTP,** even if the live app is behind an HTTPS proxy. It holds your real lists, so use it only on your home network and keep its port closed on your router.
- **Two copies at one address share a sign-in.** Browsers ignore the port for this, so signing in to one can sign you out of the other. A private window avoids that.

**Remove it** when you are done, or before you make a new one. This deletes the test copy with everything in it, so check the name first:

```
cd /opt/docker/todo-test && docker compose down
cd /opt/docker && sudo rm -rf todo-test
```

### By hand

Pick a name and port that are free. `docker compose ls --all` and `ss -ltn` show what is in use.

```
cd /opt/docker
sudo install -d -o "$(id -u)" -g "$(id -g)" todo-test
git clone https://github.com/davidorser/todo-app.git todo-test
mkdir -m 700 todo-test/data

cd /opt/docker/todo
docker compose exec todo /app/todo backup for-test.sqlite3
mv data/for-test.sqlite3 ../todo-test/data/todo.sqlite3
cp -p data/users.txt ../todo-test/data/

cd /opt/docker/todo-test
echo "TODO_USER=$(id -u):$(id -g)" > .env
echo "TODO_PORT=8091" >> .env
docker compose up -d
docker compose logs
```

For another branch, put `-b branch-name` after `git clone`. Don't copy the live app's `.env`. If that one is behind a proxy, both copies would answer to the same name.

## Update the live app

```
todo/todo-update.sh todo
```

It does four things, and stops if one of them fails:

1. **Backs up** the database and `users.txt` in `todo/data`, with the date and time in their names.
2. **Downloads** the newest version with `git pull --ff-only`. If someone changed the code in that folder, git stops here and nothing changes.
3. **Builds it.** If that fails, the app keeps running the version it had.
4. **Restarts the app,** which takes a few seconds, and checks that it runs.

Reload any page that is still open. The backups stay until you delete them. Copy one to another machine now and then, because a backup on the same drive won't survive that drive failing.

### By hand

```
cd /opt/docker/todo
docker compose exec todo /app/todo backup before-update.sqlite3
cp -p data/users.txt data/users-before-update.txt
git pull --ff-only && docker compose up -d
docker compose logs
```

Each backup needs a new file name. The log should end with `Running on port 8080`, which is the port inside the container.

### Go back

The script prints these lines with the right version and file name filled in. They put the old version and the backup in place, so every change made since the backup is lost.

```
cd /opt/docker/todo
git switch --detach 1a2b3c4
docker compose stop
cp data/backup-20270115-093000.sqlite3 data/todo.sqlite3
docker compose up -d
```

The app stays on that version. When you want the newest again, run `git switch main` and update as usual.

If `docker` answers "permission denied", put `sudo` in front of each `docker` command. The scripts do that by themselves.
