#!/bin/sh
set -eu

resources=$(cd "$(/usr/bin/dirname "$0")" && pwd -P)
demo=$(cd "$resources/../../.." && pwd -P)
if [ ! -f "$demo/.aims-usage-demo" ] || [ ! -d "$demo/data" ] || [ ! -d "$demo/home" ]; then
  echo "Open the demo from the folder created by scripts/demo-app.sh." >&2
  exit 1
fi

case "${1:-}" in
  ''|--help|--version|help|init|setup|add|login|logout|rm|use|hold|order|clear|failover|status|ls|usage|sessions|doctor|keepalive|shell-init) ;;
  *) echo "This command is unavailable in the demo." >&2; exit 2 ;;
esac

cd "$demo/home"
# The demo PATH has its own provider and launchctl stubs, with no real keychain command.
exec /usr/bin/env -i HOME="$demo/home" AIMS_HOME="$demo/data" TMPDIR="$demo/tmp" \
  PATH="$demo/bin:$resources" SHELL=/bin/zsh TERM="${TERM:-xterm-256color}" \
  AIMS_USAGE_DEMO=1 AIMS_NO_UPDATE_CHECK=1 AIMS_NO_APP_UPDATE=1 \
  "$resources/aims-native" "$@"
