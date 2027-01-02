# SessionBay

Read [README.md](README.md) for what it does, [docs/architecture.md](docs/architecture.md) for how the parts fit together and
[CONTRIBUTING.md](CONTRIBUTING.md) for how to build and test it. `AGENTS.md` is a link to this file.

## Rules

- Read [docs/design.md](docs/design.md) before you change anything that is seen.
- The core knows no skill, ticket prefix, branch name or company. Such things belong in the configuration.
- Nothing starts work by itself, nothing answers an agent for the user, and no feature makes the agents use more tokens.
- Tests use a private folder, a private tmux socket and a free port. Never touch an installed SessionBay, its data or the
  user's own tmux server and agent settings.
- Stop only processes you started, by PID.
- Never print the environment. Never commit keys, tokens, personal paths, private domains or real conversations. Test data is
  made up.
- Never log a secret or the text of a conversation.
- Database migrations only go forward. Do not edit one that was released.

## Workflow

- `develop` is the default branch. Work on a branch of it and open a pull request against it. The maintainer merges.
- Commit messages start with a type: `feat`, `fix`, `refactor`, `docs`, `test`, `chore`, `perf` or `ci`.
- Add tests for what you change and run those of the parts you touched. Check pages at desktop and phone size.
- A tag `vX.Y.Z` on `develop` makes the draft of a release. Only the maintainer pushes one, and signs the draft on their own
  computer: never make, ask for or touch a private release key. See [docs/releasing.md](docs/releasing.md).
- A pull request can be merged when the check `ci` is green. A new skipped test needs a reason in
  `.github/expected-skips.txt`, and coverage floors only go up.
