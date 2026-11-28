---
name: create-user-cli
description: Add or override a coding CLI in ccbox's user CLI dir (~/.ccbox/config/clis/<name>/)
---

# Create a CLI

Start by using [claude's](https://github.com/s12chung/ccbox/tree/main/pkg/models/cli/clitmpl/clis/claude) as a reference, the most complete built-in CLI. Use it to fill in this specification:

1. Required: `~/.ccbox/config/clis/your_cli_name/CLI.yaml` — fields are strict.
2. Optional: `~/.ccbox/config/clis/your_cli_name/config/` with seed files written into the CLI's config dir

The name of the CLI is `your_cli_name` (lowercase). A user CLI overrides built-ins with the same name.

After, run `ccbox doctor clis` to report load errors. Then run it: `ccbox --cli your_cli_name` — fix and rerun; nothing needs to be rebuilt.
