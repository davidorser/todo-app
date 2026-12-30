#!/bin/bash
# Sets up a separate copy of the to-do app, or backs one up. Each copy has its
# own folder, port, people and lists. QUICKSTART.md has the same steps by hand.
#
#   ./todo-copy.sh new FOLDER PORT [BRANCH]
#   ./todo-copy.sh backup FOLDER
#
# FOLDER is only a name. The copy goes next to this script, so with the script
# in /opt/docker, "todo-test" means /opt/docker/todo-test.

# Stop at the first command that fails, and at any variable that was never set.
set -eu

repository=https://github.com/davidorser/todo-app.git
base=$(cd "$(dirname "$0")" && pwd) # the folder this script is in

# $1, $2 and so on are the arguments, like argv in C. Inside a function they are
# the function's own arguments.
fail() {
	echo "todo-copy: $1" >&2
	exit 1
}

usage() {
	echo "Usage: $0 new FOLDER PORT [BRANCH]" >&2
	echo "       $0 backup FOLDER" >&2
	exit 1
}

new_copy() {
	local folder=$1 port=$2 branch=$3
	local target=$base/$folder

	# Never touch something that is already there. Docker Compose names a copy
	# after its folder, so the name must also be unused in every other place.
	[ ! -e "$target" ] || fail "$target already exists. Pick another name."
	if $docker compose ls --all --quiet | grep -qx -- "$folder"; then
		fail "Docker already runs something called $folder. Pick another name."
	fi
	if ss -ltn "sport = :$port" | grep -q LISTEN; then
		fail "port $port is already in use. Pick another number."
	fi

	git ls-remote --exit-code --heads "$repository" "$branch" >/dev/null ||
		fail "can't find the branch $branch in $repository"

	# Make the folder, with sudo only if this account may not write here.
	if [ -w "$base" ]; then
		mkdir "$target"
	else
		sudo install -d -o "$(id -u)" -g "$(id -g)" "$target"
	fi

	git clone --branch "$branch" "$repository" "$target"
	cd "$target"
	mkdir -m 700 data
	echo "TODO_USER=$(id -u):$(id -g)" >.env # run the app as you, not as root
	echo "TODO_PORT=$port" >>.env
	$docker compose up -d

	# The app writes users.txt when it starts. Give it up to 10 seconds. -s means
	# "exists and isn't empty".
	local tries=0
	while [ ! -s data/users.txt ]; do
		tries=$((tries + 1))
		[ $tries -le 10 ] || fail "the app didn't start. Look at: cd $target && docker compose logs"
		sleep 1
	done

	# Add you, with a random setup code: 5 random bytes written as 10 hex digits.
	local name code
	name=$(id -un)
	code=$(od -An -N5 -tx1 /dev/urandom | tr -d ' \n')
	echo "$name  $code" >>data/users.txt

	echo
	echo "Ready: http://$(hostname -I | cut -d ' ' -f 1):$port/"
	echo "Press \"First time here?\" and use the name $name with the setup code $code"
	echo "To add people or change the name, edit $target/data/users.txt"
}

backup_copy() {
	local folder=$1
	local stamp
	stamp=$(date +%Y-%m-%d-%H%M%S)

	[ -f "$base/$folder/compose.yaml" ] || fail "there is no copy in $base/$folder"
	cd "$base/$folder"
	# -T means "no terminal", so this also works from cron.
	$docker compose exec -T todo /app/todo backup "backup-$stamp.sqlite3"
	cp -p data/users.txt "data/users-$stamp.txt"

	echo "Saved in $base/$folder/data:"
	echo "  backup-$stamp.sqlite3   lists and accounts"
	echo "  users-$stamp.txt        who may sign in"
	echo "Keep a copy of both on another machine too."
}

# The script starts here. ${1:-} is the first argument, or nothing if it's missing.
command=${1:-}
folder=${2:-}

# The app runs as whoever runs this script, and that shouldn't be root.
[ "$(id -u)" -ne 0 ] || fail "run this without sudo. It asks for sudo itself if it needs it."

# Small letters, digits, - and _ only: Docker Compose allows nothing else, and it
# keeps things like ../ out of the path.
if [ -n "$folder" ] && [[ ! $folder =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
	fail "use only small letters, digits, - and _ in the folder name"
fi

# Some servers let only administrators use Docker.
docker=docker
docker info >/dev/null 2>&1 || docker="sudo docker"

case "$command" in
new)
	[ $# -eq 3 ] || [ $# -eq 4 ] || usage
	if [[ ! $3 =~ ^[1-9][0-9]{3,4}$ ]] || [ "$3" -lt 1024 ] || [ "$3" -gt 65535 ]; then
		fail "the port must be a number from 1024 to 65535"
	fi
	new_copy "$folder" "$3" "${4:-main}"
	;;
backup)
	[ $# -eq 2 ] || usage
	backup_copy "$folder"
	;;
*)
	usage
	;;
esac
