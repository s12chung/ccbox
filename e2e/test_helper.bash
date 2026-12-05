# shellcheck shell=bash
# Shared helpers for the ccbox test suite. No external bats libraries.

# Assert that `command -v <cmd>` resolves to a path under <prefix>/.
assert_on_path_under() {
    local cmd="$1" prefix="$2" resolved
    resolved="$(command -v "$cmd")" || {
        echo "not on PATH: $cmd"
        return 1
    }
    case "$resolved" in
        "$prefix"/*) return 0 ;;
        *)
            echo "expected '$cmd' under '$prefix', got '$resolved'"
            return 1
            ;;
    esac
}

require_docker() {
    command -v docker >/dev/null || skip "no docker CLI — run on the host"
    docker info >/dev/null 2>&1 || skip "no docker daemon"
}

setup_docker_file() {
    require_docker
    local out="$BATS_FILE_TMPDIR/build.out" bin="${BIN:-dist/ccbox}"
    # Warm both variant images before any test boots.
    if ! "$bin" build >"$out" 2>&1 ||
        ! "$bin" build --vnc >>"$out" 2>&1 ||
        # Seed the CLI volume
        ! "$bin" exec --vnc -- true >>"$out" 2>&1; then
        cat "$out"
        return 1
    fi
}
