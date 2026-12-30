#!/bin/bash
# Makes a separate copy of the to-do app for testing. It starts with the lists,
# people and passwords of a copy that is already running, and doesn't change that
# one. QUICKSTART.md has the same steps by hand.
#
# Run it in the folder that holds your copies, such as /opt/docker:
#
#   todo/todo-copy.sh FROM NEW PORT [BRANCH]
#   todo/todo-copy.sh todo todo-test 8091
#
# FROM and NEW are names of folders in there. BRANCH is main if you leave it out.

# Stop at the first command that fails, and at any variable that was never set.
set -eu

repository=https://github.com/davidorser/todo-app.git

# $1, $2 and so on are the arguments, like argv in C. Inside a function they are
# the function's own arguments.
fail() {
	echo "todo-copy: $1" >&2
	exit 1
}

if [ $# -lt 3 ] || [ $# -gt 4 ]; then
	echo "Usage: $0 FROM NEW PORT [BRANCH]" >&2
	exit 1
fi
base=$PWD # the folder you are in
from=$base/$1
name=$2
new=$base/$name
port=$3
branch=${4:-main} # main if there is no fourth argument

# The app runs as whoever runs this script, and that shouldn't be root.
[ "$(id -u)" -ne 0 ] || fail "run this without sudo. It asks for sudo itself if it needs it."

# Some servers let only administrators use Docker.
docker=docker
docker info >/dev/null 2>&1 || docker="sudo docker"

# These would win over what is in a copy's own .env file.
unset COMPOSE_FILE COMPOSE_PROJECT_NAME TODO_PORT TODO_USER

# Check everything first, so that a mistake changes nothing.
[ -f "$from/compose.yaml" ] || fail "there is no to-do app in $from. Run this in the folder that holds it."
[ -r "$from/data/users.txt" ] || fail "can't read $from/data/users.txt. Run this as the person who owns it."
cd "$from"
[ -n "$($docker compose ps --quiet --status running)" ] || fail "the app in $from isn't running"
[[ $name =~ ^[a-z0-9][a-z0-9_-]*$ ]] || fail "use only small letters, digits, - and _ in the new name"
[ ! -e "$new" ] || fail "$new already exists. Pick another name, or remove it first."
[[ $port =~ ^[1-9][0-9]{3,4}$ ]] && [ "$port" -ge 1024 ] && [ "$port" -le 65535 ] ||
	fail "the port must be a number from 1024 to 65535"
# Docker Compose names a copy after its folder, wherever that is.
if $docker compose ls --all --quiet | grep -qx -- "$name"; then
	fail "Docker already runs something called $name. Pick another name."
fi
if ss -ltn "sport = :$port" | grep -q LISTEN; then
	fail "port $port is already in use. Pick another number."
fi
git ls-remote --exit-code --heads "$repository" "refs/heads/$branch" >/dev/null ||
	fail "can't find the branch $branch in $repository"

# Make the folder, with sudo only if this account may not write here.
if [ -w "$base" ]; then
	mkdir "$new"
else
	sudo install -d -o "$(id -u)" -g "$(id -g)" "$new"
fi
git clone --branch "$branch" "$repository" "$new"
mkdir -m 700 "$new/data"

# Copy the database with the app's own backup command, which is safe while people
# use it. It can only write in its own data folder, so move the file from there.
# -T means "no terminal", which lets this run from other scripts too.
file=for-$name-$(date +%Y%m%d-%H%M%S).sqlite3
cd "$from"
$docker compose exec -T todo /app/todo backup "$file" ||
	fail "couldn't copy the lists. Remove $new before you try again."
mv "data/$file" "$new/data/todo.sqlite3"
cp -p data/users.txt "$new/data/users.txt"

# The copy gets settings of its own. If the other one is behind an HTTPS proxy,
# this one must not be, or both would answer to the same name.
cd "$new"
echo "TODO_USER=$(id -u):$(id -g)" >.env # run the app as you, not as root
echo "TODO_PORT=$port" >>.env
$docker compose up -d

# Give it 30 seconds to start. A new version may have to convert the lists first.
tries=0
until $docker compose logs 2>/dev/null | grep -q "Running on port"; do
	tries=$((tries + 1))
	[ $tries -le 30 ] || fail "the copy didn't start. Look at: cd $new && docker compose logs"
	sleep 1
done

echo
echo "Ready: http://$(hostname -I | cut -d ' ' -f 1):$port/"
echo "Sign in with the same name and password as before."
echo "It has a copy of the lists in $from. Changes in one don't show up in the other."
