#!/bin/sh
# Installs kow into ~/.local/bin (or --dir): builds it from this checkout, or copies the binary --from names.
set -eu

usage() {
	cat <<'USAGE'
Usage: scripts/install.sh [--from <url or file>] [--dir <directory>]

  --from  install this kow binary (an https URL or a local file) instead of building this checkout
  --dir   directory to install kow into (default: ~/.local/bin)

Then run: kow setup plan, kow setup install
USAGE
}

dir="$HOME/.local/bin"
from=""
while [ $# -gt 0 ]; do
	case "$1" in
	--from) from="${2:?--from needs a URL or a file}"; shift 2 ;;
	--dir) dir="${2:?--dir needs a directory}"; shift 2 ;;
	-h | --help) usage; exit 0 ;;
	*) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
	esac
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

case "$from" in
"")
	command -v go >/dev/null 2>&1 || { echo "go is not installed: install Go, or pass --from with a kow binary" >&2; exit 1; }
	repo=$(cd "$(dirname "$0")/.." && pwd)
	(cd "$repo" && go build -o "$work/kow" ./cmd/kow)
	;;
http://* | https://*)
	curl -fsSL "$from" -o "$work/kow"
	;;
*)
	cp "$from" "$work/kow"
	;;
esac

chmod 755 "$work/kow"
mkdir -p "$dir"
mv -f "$work/kow" "$dir/kow"
echo "installed $dir/kow"

case ":$PATH:" in
*":$dir:"*) ;;
*) echo "$dir is not on PATH; add it, for example: echo 'export PATH=\"$dir:\$PATH\"' >> ~/.zshrc" ;;
esac
echo "next: kow setup plan, then kow setup install"
echo "if kow setup install ran before, run it again to restart kow run with this binary"
