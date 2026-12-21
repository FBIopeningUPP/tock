#!/usr/bin/env bash
# Build tock and install it with shell completions.
set -euo pipefail

src="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
bin_dir="${BIN_DIR:-$HOME/.local/bin}"

command -v go >/dev/null || { echo "tock: go is required to build" >&2; exit 1; }

echo "building…"
(cd "$src" && go build -trimpath -ldflags "-s -w" -o "$bin_dir/tock" ./cmd/tock)
echo "installed $bin_dir/tock"

if [ -d "$HOME/.config/fish" ]; then
  mkdir -p "$HOME/.config/fish/completions"
  cp "$src/completions/tock.fish" "$HOME/.config/fish/completions/tock.fish"
  echo "fish completions installed"
fi

case ":$PATH:" in
  *":$bin_dir:"*) ;;
  *) echo "note: $bin_dir is not on PATH; add it in ~/.config/fish/config.fish" ;;
esac

echo "try: tock doctor && tock"
