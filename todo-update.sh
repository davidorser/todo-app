#!/bin/bash
# Updates a copy of the to-do app to the newest version, after backing it up.
# QUICKSTART.md has the same steps by hand.
#
# Run it in the folder that holds your copies, such as /opt/docker:
#
#   todo/todo-update.sh FOLDER
#   todo/todo-update.sh todo

# Stop at the first command that fails, and at any variable that was never set.
set -eu

fail() {
	echo "todo-update: $1" >&2
	exit 1
}

# git pull may replace this file while it runs. Bash reads a whole function before
# it starts it, so with everything in here that does no harm.
main() {
	if [ $# -ne 1 ]; then
		echo "Usage: $0 FOLDER" >&2
		exit 1
	fi
	local folder=$PWD/$1
	local stamp
	stamp=$(date +%Y%m%d-%H%M%S)

	[ "$(id -u)" -ne 0 ] || fail "run this without sudo. It asks for sudo itself if it needs it."
	[ -f "$folder/compose.yaml" ] || fail "there is no to-do app in $folder. Run this in the folder that holds it."
	[ -w "$folder/data" ] || fail "can't write in $folder/data. Run this as the person who owns it."
	cd "$folder"

	# Some servers let only administrators use Docker.
	local docker=docker
	docker info >/dev/null 2>&1 || docker="sudo docker"

	# These would win over what is in the .env file.
	unset COMPOSE_FILE COMPOSE_PROJECT_NAME TODO_PORT TODO_USER

	[ -n "$($docker compose ps --quiet --status running)" ] ||
		fail "the app isn't running, so it can't be backed up. Try: cd $folder && docker compose up -d"
	[ "$(git branch --show-current)" = main ] ||
		fail "this copy isn't on the main branch. Run this first: cd $folder && git switch main"

	# 1. Back up. This is safe while people use the app.
	$docker compose exec -T todo /app/todo backup "backup-$stamp.sqlite3" ||
		fail "couldn't back up, so nothing was updated"
	cp -p data/users.txt "data/users-$stamp.txt"

	# 2. Download. --ff-only stops if someone changed the code in this folder.
	local before after
	before=$(git rev-parse --short HEAD)
	git pull --ff-only || fail "the download failed. The app still runs the version it had."
	after=$(git rev-parse --short HEAD)

	# 3. Build it. If that doesn't work, go back to the code that is running.
	if ! $docker compose build; then
		git reset --keep "$before"
		fail "the new version doesn't build. The app still runs the version it had."
	fi

	# 4. Replace the running one.
	$docker compose up -d

	# Give it 30 seconds to start. A new version may have to convert the lists first.
	local tries=0
	until $docker compose logs 2>/dev/null | grep -q "Running on port"; do
		tries=$((tries + 1))
		[ $tries -le 30 ] || fail "the new version didn't start. Look at: cd $folder && docker compose logs
$(how_to_go_back)"
		sleep 1
	done

	echo
	if [ "$before" = "$after" ]; then
		echo "There was nothing new. The app runs version $after."
	else
		echo "Updated from $before to $after, and it is running. Reload any page that is still open."
		how_to_go_back
	fi
	echo "The backup is in $folder/data, as backup-$stamp.sqlite3 and users-$stamp.txt."
}

# This uses the variables of main. In bash, a function sees the local variables of
# the function that called it, which C doesn't allow.
how_to_go_back() {
	echo "To go back, and lose every change made since this backup:"
	echo "  cd $folder"
	echo "  git switch --detach $before"
	echo "  docker compose stop"
	echo "  cp data/backup-$stamp.sqlite3 data/todo.sqlite3"
	echo "  docker compose up -d"
	echo "It stays on that version until you run git switch main and update again."
}

main "$@"
