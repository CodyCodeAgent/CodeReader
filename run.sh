#!/usr/bin/env bash
set -euo pipefail
root="${CODE_READER_ROOT:-$PWD}"
if [[ "$root" != /* ]]; then root="$PWD/$root"; fi
here=$(cd "$(dirname "$0")" && pwd -P)
if [[ ! -x "$here/code-reader" ]]; then
  make -C "$here" build
fi
if ! command -v rg >/dev/null; then
  export PATH="$HOME/.local/bin:$PATH"
fi
exec "$here/code-reader" -root "$root" -port "${PORT:-8787}" "$@"
