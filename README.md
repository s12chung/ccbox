# ccbox

> A mise-managed, hardened, egress-restricted devbox CLI for LLM harnesses.

- Simple configurations, user and project scoped:
  - A [mise.toml][mise_config] to install anything — really, anything — from npm to apt, and
  - A [config file][config] for everything else for your project
- Pluggable CLIs, providers, and runtimes - built in, or bring your own:
  - LLM harness CLIs ([skill][cli_skill]) - Antigravity, Claude Code, Codex, OpenCode, and Pi are built in with defaults and safeguards
  - Model providers ([skill][provider_skill]) - [a bunch][providers] are built in
  - Runtimes ([skill][runtime_skill]) - NodeJS, Python, Golang, C/C++, and Rust are built in with optional lint tooling; only NodeJS is required
- Hardened:
  - Unprivileged user, no root, disposable container (key [identity src][identity] and [seccomp src][seccomp])
  - Configurable filesystem and ENV var access (see [config file][config])
  - Configurable allowlist egress firewall under a netns through [tinyproxy][tinyproxy] (key [networking src][networking])
- Seamless container management - `ccbox` with no args is enough for most workflows, even across multiple terminals. It builds, runs, and execs into your project container, then cleans up when your last session exits

## Quickstart

- Install and run [Docker Desktop][docker]
- Install `ccbox` from the [releases][releases], or:

```bash
brew install s12chung/tap/ccbox
```

macOS arm64 and Linux amd64/arm64 only.

```bash
cd ~/my-project
# opens Terminal UI to create config file and mise.toml pinned to the latest versions
# then once accepted, it builds and execs you in the devbox
ccbox
```

The container is usually headless, so OAuth login is tricky. API keys or Device Codes (OpenAI Codex) are recommended.

This is the onboarding [Terminal UI][tui]. `ccbox --help` lists available commands.

## Devboxes

Once the container is running, you can open another terminal in the same project directory:

```bash
ccbox          # Start another harness CLI session in the same devbox
ccbox exec     # Open a shell in the devbox
ccbox exec pwd # Run a command in the devbox
```

`ccbox`/`ccbox exec` create one container per project, per variant (like proxy/no-proxy) and `docker exec` inside. Repeated calls will only `docker exec`. When the last `ccbox` process disconnects, the container is deleted.

Container creation can be foregrounded via `ccbox run`, streaming its logs.

The host can access container ports via `port_bindings`. The container can access host ports via `host_gateway`. Conflicts error out.

Use `tmpfs_masks`, `volume_masks`, `read_only_globs` and `read_only_binds` for filesystem control, and `share.*` to share ENV vars, clipboard images, or URI handling. See the documented [config file][config] for more.

See the [`adminSection`][agents_admin] of `AGENTS.tmpl.md` for notes on persistence.

We lock down as much as possible, but trust anything you mount/share and your egress wall allowlist. Raw `docker exec` will bypass session isolation and will run as root.

## Egress Wall (Proxy)

`ccbox exec` run in a netns through [tinyproxy][tinyproxy], which forwards only to an allowlist of domains. Runtimes, providers, and harnesses have allowlists too, which are accessible via `ccbox-*` aliases. `ccbox config aliases` prints expansions for these aliases.

Allowlists are project scoped.

To disable the proxy, flag with `--no-proxy` or set the config. The proxy is reloadable via `ccbox proxy reload`.

## Configuration

ccbox's user dir is `~/.ccbox`, where you can control:

- The user-level [mise.toml][mise_config] and `mise.lock`, which are overridden by project-level files of the same name
- The [ccbox.yaml][config] file, which is merged with the project's `.ccbox.yaml` (with leading dot)
- Global [LLM harness CLIs][cli_skill], [model providers][provider_skill], and [runtimes][runtime_skill] -- just read or use the skills in the links
- `AGENTS.md` and `skills` both shared with each CLI if none exist in the CLI's native harness config directory

By default, a dynamic `AGENTS.tmpl.md` is provided, which renders to `AGENTS.md` if none exist. CLI `AGENTS.md` always takes precedence.

`AGENTS.tmpl.md` is a golang template file, where template code is markdown comments. `sharedAgentsMd` (returns `~/.ccbox/AGENTS[.tmpl].md`), [`adminSection`][agents_admin], [`proxySection`][proxied_admin], and `IsProxied` (bool) are provided.

## Harness CLIs

Each CLI's native config directory, `~/.ccbox/harness-config/<cli>`, is bind-mounted to the harness's `~/<config_dir>`. Use the [skill][cli_skill] to add new harness CLIs.

Some harnesses, like Codex, use bubblewrap for isolation. ccbox enforces stronger container isolation and blocks the unprivileged user namespaces that bubblewrap requires.

## License

[Mozilla Public License 2.0][license].

[mise_config]: https://mise.jdx.dev/configuration.html
[config]: docs/config_commented.yaml
[cli_skill]: docs/cli_SKILL.md
[provider_skill]: docs/provider_SKILL.md
[providers]: pkg/models/provider/provider.go
[runtime_skill]: docs/runtime_SKILL.md

[identity]: tools/ccboxtools/pkg/security/identity/identity.go
[seccomp]: tools/ccboxtools/pkg/util/seccomputil/seccomputil.go
[tinyproxy]: https://tinyproxy.github.io
[networking]: tools/ccboxtools/pkg/security/proxy/network.go

[docker]: https://docs.docker.com/get-docker/desktop/
[releases]: https://github.com/s12chung/ccbox/releases
[tui]: pkg/prompt/testdata/TestPickTUISnapshots_Seed.txt

[agents_admin]: pkg/dmap/share/admin.md
[proxied_admin]: pkg/dmap/share/admin.proxied.md
[license]: LICENSE