#!/bin/sh
set -eu

case "${4:-}" in
    --bump)
        mkdir -p .mise/locks/npm
        echo dependencies > .mise/locks/npm/node.lock
        ;;
    --no-sidecars) ;;
    --dry-run) exit 0 ;;
    --fail) echo 'resolution failed' >&2; exit 1 ;;
    --no-lock) echo 'nothing written'; exit 0 ;;
    *) echo "unexpected arguments: $*" >&2; exit 1 ;;
esac

{
    echo 'argv:'
    printf '%s\n' "$@"
    echo "cwd: $PWD"
    echo "MISE_TRUSTED_CONFIG_PATHS: $MISE_TRUSTED_CONFIG_PATHS"
    echo 'mise.toml:'
    cat mise.toml
} > mise.lock
