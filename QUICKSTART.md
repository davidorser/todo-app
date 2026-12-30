# Quick start: a separate copy on its own port

This sets up a fresh copy of the app in its own folder, for trying things out. It has its own people and lists, so it doesn't touch any other copy on the same server. It uses plain HTTP, so keep it on your home network.

You need a Linux server with git, Docker and Docker Compose. If `docker` answers "permission denied", put `sudo` in front of each `docker` command. [DOCKER.md](DOCKER.md) has the full guide, including updates and HTTPS.

The examples use the folder `todo-test` and port 8091. Change them as you like.

## With the script

[todo-copy.sh](todo-copy.sh) does all the steps below. It makes each copy next to itself, so put it in the folder that should hold your copies. For `/opt/docker`:

```
sudo curl -fsSL -o /opt/docker/todo-copy.sh https://raw.githubusercontent.com/davidorser/todo-app/main/todo-copy.sh
sudo chmod 755 /opt/docker/todo-copy.sh
cd /opt/docker
```

Then run it as yourself, without `sudo`:

| Job | Command |
|---|---|
| Make a copy | `./todo-copy.sh new todo-test 8091` |
| Make a copy of another branch | `./todo-copy.sh new todo-test 8091 branch-name` |
| Back up a copy | `./todo-copy.sh backup todo-test` |

`new` ends by showing the address, your name and a setup code. It stops without changing anything if the folder, the name or the port is already in use. `backup` works for any copy next to the script, including one you set up by hand.

## By hand

**1. Check that the port is free.** This should print only a heading line:

```
ss -ltn 'sport = :8091'
```

**2. Download the app** into a new folder:

```
git clone https://github.com/davidorser/todo-app.git ~/todo-test
cd ~/todo-test
```

Docker Compose names each copy after its folder, without the path. Two folders with the same name count as one copy, even in different places, so give each its own name.

To try another branch, add `-b` and its name. Use the plain repository address, because git can't clone a `/tree/...` web link:

```
git clone -b branch-name https://github.com/davidorser/todo-app.git ~/todo-test
```

**3. Make the data folder and the settings file.**

```
mkdir -m 700 data
echo "TODO_USER=$(id -u):$(id -g)" > .env
echo "TODO_PORT=8091" >> .env
```

**4. Build and start it.**

```
docker compose up -d
docker compose logs
```

The log should say `Running on port 8080`. That is the port inside the container. From outside it is 8091.

**5. Add yourself.** Run `nano data/users.txt` and add a line with your name and a setup code you make up:

```
sam  maple-river-4827
```

**6. Open it.** Go to `http://your-server:8091/` and press **First time here?**

Nothing is encrypted without HTTPS, so keep the port closed on your router and choose a password you use nowhere else.

If you use two copies at the same address with different ports, signing in to one signs you out of the other. Browsers keep one sign-in cookie for the whole address and ignore the port. A private window avoids that.

## Back up and restore

Run these in the copy's folder. The backup is safe while the app is running, and each one needs a new file name:

```
docker compose exec todo /app/todo backup my-backup.sqlite3
```

The file lands in the `data` folder. It holds the lists and accounts but not `data/users.txt`, so copy that file too, and keep both on another machine as well.

To restore, which replaces the lists that are there now:

```
docker compose stop
cp data/my-backup.sqlite3 data/todo.sqlite3
docker compose start
```

## Remove a copy

This deletes the copy's lists for good. Check that you are in the right folder first.

```
cd ~/todo-test
docker compose down
cd ..
rm -rf todo-test
```

If the copy is in a folder that belongs to root, such as `/opt/docker`, the last command needs `sudo` in front.
