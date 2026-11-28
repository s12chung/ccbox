---
name: create-user-runtime
description: Add or override a language runtime in ccbox's user runtime dir (~/.ccbox/config/runtimes/<name>.yaml)
---

# Create a Runtime

Start by copying [ruby's example](https://github.com/s12chung/ccbox/blob/main/docs/runtimes/ruby.yaml) — the most complicated runtime — into `~/.ccbox/config/runtimes/`. Only `domains` is required: the domains the runtime's toolchain talks to. Every other key is the image state `ccbox build` composes the mise config, Dockerfile, and cache volumes from. Fields are strict.

More examples are [implemented in golang as built-ins](https://github.com/s12chung/ccbox/blob/main/pkg/models/runtime/runtime.go).

The name of the runtime is `your_runtime_name` (lowercase). A user runtime overrides built-ins with the same name. Each runtime gets an allowlist alias of `ccbox-your_runtime_name-runtime`.

After, run `ccbox doctor runtimes` to report load errors. Then pick it with `ccbox mise update` and rebuild: `ccbox build` — fix and rerun.
