# Contributing to galley

Thank you for taking the time to send a patch.

galley is developed in this repository, in the open. It is a fork of [boxes and glue](https://github.com/boxesandglue/boxesandglue) that takes no upstream pull requests and keeps no API compatibility with it; see [NOTICE.md](NOTICE.md).

## Before you start

- Read [AGENTS.md](AGENTS.md): the workflow is specification first (`.specs/`), tests before code, and the target is 80% coverage on every line a change touches.
- **Open an issue first** for new exported API, a new package, a new dependency or a change of behaviour: the public API is being redesigned (`.specs/galley-public-api.md`) and a change may not fit it.
- **Send a pull request directly** for a bug fix with a test, a faster or leaner implementation that keeps the output, and documentation or tests.

## Before you push

```bash
make check    # lint and tests with the race detector
make vuln     # govulncheck
make secrets  # gitleaks and TruffleHog
```

## Licence

By contributing you agree that your work is under the [BSD 3-Clause License](LICENSE) of the repository. Do not add third-party code or data without its licence: put the licence in `licenses/` and the origin in `NOTICE.md`.
