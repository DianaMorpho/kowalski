#!/bin/sh
# Fails when a tracked file has something that should not be published: a real-looking chat id or app id, an email
# address, a user's home path, or a line of the private pattern file, which stays outside the repository.
set -eu

repo=$(cd "$(dirname "$0")/.." && pwd)
patterns="${KOWALSKI_LEAK_PATTERNS:-$HOME/.config/kowalski/leak-patterns}"
cd "$repo"

files=$(git ls-files | grep -v -e '^internal/dashboard/ui/dist/' -e '^web/package-lock.json$')
found=0

check() {
	label=$1
	regex=$2
	hits=$(printf '%s\n' "$files" | xargs grep -n -I -E -i -e "$regex" 2>/dev/null | grep -v -E -i "${3:-^$}" || true)
	if [ -n "$hits" ]; then
		printf '%s:\n%s\n\n' "$label" "$hits"
		found=1
	fi
}

check "chat ids and app ids" '\b(ou|oc|on|om)_[0-9a-f]{20,}\b|\bcli_[0-9a-f]{16}\b'
check "email addresses" '[a-z0-9._%+-]+@[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}' '@example\.(com|org)|@users\.noreply\.github\.com|@anthropic\.com|git@github\.com'
check "home paths" '/Users/[a-z0-9._-]+/' '/Users/test/'
if [ -f "$patterns" ]; then
	while IFS= read -r regex; do
		case "$regex" in '' | '#'*) continue ;; esac
		check "private pattern $regex" "$regex"
	done <"$patterns"
else
	echo "no private pattern file at $patterns; checked only the built-in patterns" >&2
fi

if [ "$found" -ne 0 ]; then
	echo "lint-leaks: found text that should not be published" >&2
	exit 1
fi
echo "lint-leaks: clean"
