# ccbox

> A protected Docker devbox for running a harness CLI — Claude Code, Antigravity, etc.

Run `ccbox` from a repo root to run the harness CLI in a Docker container. `ccbox exec` opens a shell in it instead; `ccbox exec <command...>` execs a command there. `ccbox run` boots the devbox and streams its logs until Ctrl-C.

- Limits harness access — unprivileged user, no root, no Docker daemon, a disposable container
- Configurable [protective host-mounts](#protective-mounts) to the container
- Full control over harness configuration, including adding your own

## Install

`brew install s12chung/tap/ccbox` (Linux amd64/arm64, macOS arm64), or a binary from the [releases](https://github.com/s12chung/ccbox/releases). Needs [Docker](https://docs.docker.com/get-started/get-docker/).

## Config

Your first run of a harness CLI will create the CLI's config folder in `~/.ccbox`.

The `ccbox` config scope hierarchy is:

- User - `~/.ccbox/ccbox.yaml` (no dot) — seeded with ccbox's defaults on first run
- Project - `project_dir/.ccbox.yaml`
- `ccbox` flags

`ccbox config` prints the effective config with its aliases expanded. `ccbox config init` creates a commented empty config. When merging configs, arrays and maps are merged.

## Protective Mounts

Protect your protect these configs:

- `tmpfs_masks` — hide directories behind a throwaway temp filesystem, or files behind an empty one: in-session reads see nothing, writes are discarded. For editor junk (`.vscode`) or throwaway build output.
- `volume_masks` — cover directories with a persistent per-project volume: the container keeps its own copy across runs. For `node_modules`-like folders.
- `read_only_globs` — block writes to glob paths (files or directories) with read-only re-mounts: the real files, never modified. For files that must never change (configs, secrets).

`ccbox` built-in LLM harness configurations prevent reads, as external container configurations can't. You can [add your own harnesses](docs/cli_SKILL.md) that do so too.

## Docs

- **[`pkg/dmap/share/admin.md`](pkg/dmap/share/admin.md)** — start here: the container the CLI runs inside (user, egress wall, what's installed), exposed to the AGENTS doc templates as `adminSection`, alongside its proxied-only `admin.proxied.md` as `proxySection`.
- **[`AGENTS.md`](AGENTS.md)** — the project layout: the `ccbox` CLI, the build inputs, and how to build/test.
