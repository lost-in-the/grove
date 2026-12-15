## Summary

<!-- Describe the single problem this PR solves and why. Keep unrelated cleanup out of this PR. -->

## Scope and Related Public GitHub Links

<!--
Nontrivial feature or architecture changes require maintainer scope agreement before implementation.
Small typo and straightforward documentation fixes are exempt.
Link only public GitHub issues or discussions (no private trackers, internal URLs, or chat links).
-->

- Related issue / discussion: <!-- e.g., Fixes #123, https://github.com/lost-in-the/grove/discussions/..., or "Exempt (small typo/docs fix)" -->
- Maintainer scope agreement: <!-- Link to approving public GitHub issue/discussion comment, or "Exempt (small typo/docs fix)" -->

## Type of Change

- [ ] Bug fix
- [ ] New feature
- [ ] Refactoring (no functional change)
- [ ] Documentation
- [ ] Tests
- [ ] CI / build

## Verification

<!-- Report the actual commands you ran, their results, your environment, and any limits or checks you could not run. -->

- **Commands run and results:**
  - `make test` —
  - `make lint` —
- **Environment:** <!-- e.g., macOS 15.3 (arm64), Go 1.26, git 2.48, tmux 3.5a -->
- **Limits / not tested:** <!-- e.g., live herdr server not run, Windows symlink behavior not tested locally, or "None" -->

## Checklist

- [ ] Single-problem PR with no unrelated cleanup or drive-by refactors
- [ ] Maintainer scope agreement linked above for nontrivial feature/architecture work (small typo/docs fixes exempt)
- [ ] Only public GitHub issues or discussions are referenced
- [ ] Tests added/updated and passing (`make test`)
- [ ] Linter is clean (`make lint`)
- [ ] Documentation and plugin skill impact checked and updated if applicable (see [CONTRIBUTING.md](https://github.com/lost-in-the/grove/blob/main/CONTRIBUTING.md))
- [ ] Commit messages follow conventional commits (`type(scope): description`)
