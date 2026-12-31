# To-Do: install guide

The app is one program for Linux. It serves the web pages, handles sign-in and keeps everyone's lists in one SQLite file. Once it is built it needs no other software: no Apache, PHP, Python or packages.

This guide starts with a server that has nothing on it yet, and builds the app from its source code. To use Docker instead, follow [DOCKER.md](../DOCKER.md).

## Install it from source

Everything here is done from your own account on the server, without `sudo`. You need `git`, `curl` and about 1 GB of free disk space. If `git` or `curl` is missing, installing it is the one step that needs an administrator. On Debian or Ubuntu that is `sudo apt install git curl`.

**1. Download Go,** the compiler. If `go version` already prints 1.27 or newer, skip this step, and type `go` wherever this guide has `~/.local/go/bin/go`.

```
cd ~
curl -fLO https://go.dev/dl/go1.27.5.linux-amd64.tar.gz
mkdir -p ~/.local
tar -C ~/.local -xzf go1.27.5.linux-amd64.tar.gz
~/.local/go/bin/go version
```

The last line should print `go version go1.27.5 linux/amd64`.

- **Which file:** most servers use the `amd64` file. If `uname -m` prints `aarch64`, as on a Raspberry Pi with a 64-bit system, write `arm64` instead of `amd64` in both file names.
- **Newer versions** are on [go.dev/dl](https://go.dev/dl/). Any from 1.27 on will do.
- **Why `~/.local`:** Go's own instructions use `/usr/local`, which needs `sudo`. Don't unpack it straight into your home folder. That would make `~/go`, the folder where Go keeps the libraries it downloads.

**2. Download the app and build it.**

```
git clone https://github.com/davidorser/todo-app.git ~/todo
cd ~/todo/source
CGO_ENABLED=0 ~/.local/go/bin/go build -o ../todo .
```

The first build also downloads the libraries, and can take a few minutes on a small server. It prints nothing more when it is done. The result is one file, `~/todo/todo`.

If you know C: `go build` does the work of `make`, the compiler and the linker. The `.` means "the program in this folder", so there is no makefile that lists the files. `-o` names the result, as in `gcc`. `CGO_ENABLED=0` leaves out C code, so you need no C compiler, and the program needs no system libraries.

**3. Start it.**

```
cd ~/todo
nohup ./todo serve >/dev/null 2>>todo.log &
cat todo.log
```

The log should say `Running on port 8080`. If it is still empty, wait a second and run `cat todo.log` again. The app keeps running after you log out. The first start also makes `users.txt` and the `data` folder, which holds the lists.

**4. List who may use it.** Open `~/todo/users.txt` in any text editor and add one name on each line. After a name you can put a one-time setup code, without spaces:

```
sam    maple-river-4827
ann    copper-lamp-9035
```

Make up your own codes. Changes take effect as soon as you save the file.

**5. Open it.** Go to `http://your-server:8080/` and press **First time here?** to enter your setup code and choose a password.

Without HTTPS, passwords and lists cross the network unencrypted. Until you set up HTTPS, use a password you use nowhere else, or use the private connection below.

### If the page doesn't open

- **Port 8080 is blocked by a firewall.** You can still use the app from your own computer through a private, encrypted connection. Run this on your computer, leave it open, and go to `http://localhost:8080/`:

  ```
  ssh -L 8080:localhost:8080 yourname@your-server
  ```

- **Port 8080 is already used by something else.** `todo.log` will say so. Pick any other number above 1023: `./todo serve -addr :8090`

## People and passwords

- **Setup codes:** a code is needed only the first time, together with a new password. Without a code, anyone who guesses a listed name could sign in first and take the account.
- **Remove someone:** delete their line in `users.txt`. They are locked out at once. Their lists stay in the database and come back if you add the name again. Lists they shared keep working for the others.
- **Sharing a list:** both people need a line in `users.txt`, and the other person must have signed in once before a list can be shared with them.
- **Forgotten password, or a new one needed:** put a different setup code after the name in `users.txt`, or add one if there was none. The old password stops working and the person is signed out on every device. The app then asks them for the new code and a new password. Their list is kept.
- **Used codes:** you can leave a used code in the file or take it out. Neither changes anything.

## Stop, update and back up

Run these in the `~/todo` folder.

- **Stop:** `./todo stop`
- **Start:** the same command as in step 3.
- **Back up:** `./todo backup my-backup.sqlite3`. This is safe while the app is running. Each backup needs a new file name. To restore, stop the app, copy that file over `data/todo.sqlite3`, and start again.

**Update:** make a backup first, then download and build the newest version. The app keeps running while you do this.

```
cd ~/todo
./todo backup before-update-$(date +%Y%m%d-%H%M%S).sqlite3
git pull --ff-only
cd source
CGO_ENABLED=0 ~/.local/go/bin/go build -o ../todo .
```

If that worked, restart the app. Your `users.txt` and lists are kept.

```
cd ~/todo
./todo stop
nohup ./todo serve >/dev/null 2>>todo.log &
```

If you start the app with other settings after `serve`, use them here too. The [changelog](../CHANGELOG.md) says what is new, and what to know before you update.

**Update Go:** you normally don't have to. If the app ever needs a newer Go, the build downloads it by itself. To replace it anyway, delete the old one with `rm -rf ~/.local/go`, then do step 1 again with the new version number. Go doesn't work properly if you unpack one version over another.

## Optional: start again after a reboot or crash

This normally needs no administrator either. Run `crontab -e` and add this line:

```
* * * * * $HOME/todo/todo serve >/dev/null 2>>$HOME/todo/todo.log
```

Every minute it starts the app if it isn't running. If you used other settings after `serve`, put them here too. With this line in place, the app starts again within a minute of `./todo stop`, so remove the line to stop it for good.

## Optional: HTTPS

HTTPS protects passwords, and phones need it to install the app and use it offline. You need a domain name whose DNS records you can edit. Port 80 and administrator rights are not needed.

1. In your DNS settings, point a name such as `todo.example.com` at the server.
2. Install [acme.sh](https://github.com/acmesh-official/acme.sh), a free tool that gets certificates from Let's Encrypt and renews them from your own account's `crontab`.
3. Find your DNS provider in [its list](https://github.com/acmesh-official/acme.sh/wiki/dnsapi) and set the access key it describes. acme.sh uses that key to prove you own the name, each time it renews.
4. Get the certificate. Replace `dns_cf`, which is for Cloudflare, with your provider's code:

   ```
   ~/.acme.sh/acme.sh --issue --server letsencrypt --dns dns_cf -d todo.example.com
   ~/.acme.sh/acme.sh --install-cert -d todo.example.com \
     --key-file ~/todo/key.pem --fullchain-file ~/todo/cert.pem
   ```

5. Stop the app and start it with the certificate. Use the same settings in the `crontab` line if you added one:

   ```
   ~/todo/todo stop
   cd ~/todo
   nohup ./todo serve -addr :8443 -cert ~/todo/cert.pem -key ~/todo/key.pem >/dev/null 2>>todo.log &
   ```

Open `https://todo.example.com:8443/`. The app picks up renewed certificates by itself.

If another web server, such as Apache or Caddy, already handles HTTPS on this machine, it can pass visits on to the app instead. Then start the app with `-addr 127.0.0.1:8080 -behind-proxy`, so that only programs on this machine can reach it.

## Put it on a phone or computer like an app

This needs HTTPS.

- iPhone or iPad: in Safari, Share, then Add to Home Screen.
- Android: in Chrome, the menu, then Install app or Add to Home screen.
- Computer: in Chrome or Edge, the install icon in the address bar.

## Look at the code

[WALKTHROUGH.md](WALKTHROUGH.md) is a tour of the code, with a few small changes to try.
