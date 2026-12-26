# To-Do: install guide

The app is one program for Linux. It serves the web pages, handles sign-in and keeps everyone's lists in one SQLite file. It needs no other software: no Apache, PHP, Python or packages.

## Run it without administrator rights

Everything here is done from your own account on the server. No `sudo` is needed.

**1. Unpack it in your home folder.** Most servers use the `amd64` file. If `uname -m` prints `aarch64`, use the `arm64` file instead.

```
cd ~
tar -xzf todo-linux-amd64.tar.gz
cd todo
```

**2. Start it.**

```
nohup ./todo serve >/dev/null 2>>todo.log &
```

It keeps running after you log out. Messages go to `todo.log`. The first start also makes `users.txt`.

**3. List who may use it.** Open `users.txt` in any text editor and add one name on each line. After a name you can put a one-time setup code, without spaces:

```
sam    maple-river-4827
ann    copper-lamp-9035
```

Make up your own codes. Changes take effect as soon as you save the file.

**4. Open it.** Go to `http://your-server:8080/` and press **First time here?** to enter your setup code and choose a password.

Without HTTPS, passwords and lists cross the network unencrypted. Until you set up HTTPS, use a password you use nowhere else, or use the private connection below.

### If the page doesn't open

- **Port 8080 is blocked by a firewall.** You can still use the app from your own computer through a private, encrypted connection. Run this on your computer, leave it open, and go to `http://localhost:8080/`:

  ```
  ssh -L 8080:localhost:8080 yourname@your-server
  ```

- **Port 8080 is already used by something else.** `todo.log` will say so. Pick any other number above 1023: `./todo serve -addr :8090`

## People and passwords

- **Setup codes:** a code is needed only the first time, together with a new password. Without a code, anyone who guesses a listed name could sign in first and take the account.
- **Remove someone:** delete their line in `users.txt`. They are locked out at once. Their list stays in the database and comes back if you add the name again.
- **Forgotten password, or a new one needed:** put a different setup code after the name in `users.txt`, or add one if there was none. The old password stops working and the person is signed out on every device. The app then asks them for the new code and a new password. Their list is kept.
- **Used codes:** you can leave a used code in the file or take it out. Neither changes anything.

## Stop, update and back up

- **Stop:** `./todo stop`
- **Update:** run the two commands below from your home folder, then start it again as in step 2. Your `users.txt` and lists are kept.

  ```
  ~/todo/todo stop
  tar -xzf todo-linux-amd64.tar.gz
  ```

- **Back up:** `./todo backup my-backup.sqlite3`. This is safe while the app is running. To restore, stop the app, copy that file over `data/todo.sqlite3`, and start again.

## Optional: start again after a reboot or crash

This normally needs no administrator either. Run `crontab -e` and add this line:

```
* * * * * $HOME/todo/todo serve >/dev/null 2>>$HOME/todo/todo.log
```

Every minute it starts the app if it isn't running. If you used other settings after `serve`, put them here too. With this line in place, the app starts again within a minute of `./todo stop`, so remove the line to stop it for good.

## Optional: HTTPS

HTTPS protects passwords, and phones need it to install the app and use it offline. You need a domain name whose DNS records you can edit.

**The short way, if the program can use port 443.** Point a name at the server in your DNS settings, let port 443 through the firewall, and start the app with `./todo serve -addr :443 -domain todo.example.com`. It gets a free certificate from Let's Encrypt on the first visit and renews it by itself. Linux normally keeps port 443 for administrators. Forwarding port 443 on a router to a higher port, such as 8443, works too: then use `-addr :8443`.

**The other way, with any port.** Port 443 and administrator rights are not needed.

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

## Put it on a phone or computer like an app

This needs HTTPS.

- iPhone or iPad: in Safari, Share, then Add to Home Screen.
- Android: in Chrome, the menu, then Install app or Add to Home screen.
- Computer: in Chrome or Edge, the install icon in the address bar.

## Build it yourself

With Go 1.27 or newer, in the source folder: `CGO_ENABLED=0 go build -o todo .` The source folder also has `WALKTHROUGH.md`, a tour of the code.
