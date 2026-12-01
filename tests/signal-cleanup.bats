#!/usr/bin/env bats
# Catchable termination during boot must remove the partially booted devbox.

load test_helper

image="s12chung/ccbox:latest"
lock_name=""
devbox_name=""
exec_pid=""

setup_file() {
    require_docker
    local out="$BATS_FILE_TMPDIR/build.out"
    if ! "${BIN:-dist/ccbox}" build >"$out" 2>&1; then
        cat "$out"
        return 1
    fi
}

teardown() {
    if [ -n "$exec_pid" ]; then
        kill -KILL "$exec_pid" >/dev/null 2>&1 || true
        wait "$exec_pid" >/dev/null 2>&1 || true
    fi
    if [ -n "$devbox_name" ]; then
        docker rm -f "$devbox_name" >/dev/null 2>&1 || true
    fi
    if [ -n "$lock_name" ]; then
        docker rm -f "$lock_name" >/dev/null 2>&1 || true
    fi
}

@test "SIGTERM during boot removes the devbox" {
    require_docker
    local bin="${BIN:-dist/ccbox}" project_dir cli out status
    project_dir="$(pwd -P)"
    cli="$("$bin" config | awk '$1 == "cli:" { split($2, ref, "@"); print ref[1]; exit }')"
    [ -n "$cli" ]

    # Hold a flock inside the shared CLI volume so the devbox can't become ready
    lock_name="ccbox-test-boot-lock-$BATS_TEST_NUMBER-$$"
    docker run -d --name "$lock_name" --volume ccbox-clis:/opt/ccbox/clis \
        --entrypoint sh "$image" -c \
        "exec flock /opt/ccbox/clis/$cli.lock -c 'echo locked; sleep 120'" >/dev/null
    for _ in $(seq 1 100); do
        [ "$(docker logs "$lock_name" 2>&1)" = "locked" ] && break
        sleep 0.05
    done
    [ "$(docker logs "$lock_name" 2>&1)" = "locked" ]

    # Kill all dev boxes for clean slate
    docker ps -aq --filter "label=ccbox.project=$project_dir" | xargs -r docker rm -f >/dev/null

    # ccbox exec, the state we are testing
    out="$BATS_TEST_TMPDIR/exec.out"
    "$bin" exec --no-proxy -- true >"$out" 2>&1 &
    exec_pid=$!

    # Wait until Docker reports the blocked, not-yet-ready devbox as running (running is default for docker ps)
    for _ in $(seq 1 400); do
        devbox_name="$(docker ps --filter "label=ccbox.project=$project_dir" --format '{{.Names}}' | head -1)"
        [ -n "$devbox_name" ] && break
        kill -0 "$exec_pid" 2>/dev/null || break
        sleep 0.05
    done
    if [ -z "$devbox_name" ]; then
        cat "$out"
        return 1
    fi

    # Sending SIGTERM to see if the stray is handled
    kill -TERM "$exec_pid"
    status=0
    wait "$exec_pid" || status=$?
    exec_pid=""
    [ "$status" -eq 0 ] || [ "$status" -eq 143 ]

    # See if the devbox is cleaned up after SIGTERM
    for _ in $(seq 1 200); do
        ! docker inspect "$devbox_name" >/dev/null 2>&1 && return 0
        sleep 0.05
    done

    echo "devbox remained after SIGTERM during boot: $devbox_name"
    docker inspect --format 'running={{.State.Running}} status={{.State.Status}}' "$devbox_name"
    return 1
}
