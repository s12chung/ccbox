---
name: create-user-provider
description: Add or override an LLM API provider in ccbox's user provider dir (~/.ccbox/config/providers/<name>.yaml)
---

# Create a Provider

`~/.ccbox/config/providers/your_provider_name.yaml` — one key, `domains`: the domains the provider's API talks to, each a lowercase hostname that covers its subdomains too — never a URL or a bare TLD. Fields are strict.

```yaml
domains:
  - api.myprovider.dev
  - auth.myprovider.dev
```

More examples are [implemented in golang as built-ins](https://github.com/s12chung/ccbox/blob/main/pkg/models/provider/provider.go).

The name of the provider is `your_provider_name` (lowercase). A user provider overrides built-ins with the same name. Each provider gets an allowlist alias of `ccbox-your_provider_name-provider`.

After, run `ccbox doctor providers` to report load errors. Then run `ccbox config defaults` to see the alias expand — fix and rerun; nothing needs to be rebuilt.
