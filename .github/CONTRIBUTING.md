# Contributing to GoSpot

**EN** | [RU](CONTRIBUTING.ru.md)

Thank you for helping. GoSpot is a small spare-time project, so a focused
change with a clear reason is the easiest to review and merge.

## Before you start

- **Bugs and features** live in [Issues](https://github.com/shaposhnikoff/gospot-radio/issues);
  the issue forms ask for what is needed to reproduce a problem. Search first:
  the backlog is kept there.
- **Questions and ideas** go to [Discussions](https://github.com/shaposhnikoff/gospot-radio/discussions);
  guides are in the [Wiki](https://github.com/shaposhnikoff/gospot-radio/wiki).
- **Security problems** are reported privately, never in a public issue:
  see [SECURITY.md](SECURITY.md).
- For anything larger than a small fix, open or comment on an issue first, so
  that the approach is agreed before you spend time on it.

## Project rules

These rules come from the project instructions in
[`dashboard/AGENTS.md`](../dashboard/AGENTS.md); a change that breaks one of
them is not merged.

- **One settings file.** Every path, port, unit name, service account and
  limit is a setting in [`dashboard/gospot.conf`](../dashboard/gospot.conf)
  (installed as `/etc/gospot/gospot.conf`). Code, helpers, packaging and tests
  read it; nothing hard-codes a path.
- **Documentation in English and Russian.** `README.md` and `README.ru.md`,
  `docs/<name>.md` and `docs/<name>.ru.md` are changed together, with the same
  headings. A change to one language only is not finished.
- **GoSpot names.** New packages, units, paths, helpers and accounts are
  `gospot` / `gospot-*`. The reference project's name appears only in the
  agreed "Pi-Star compatible" wording and the exceptions listed in the project
  instructions.
- **Classic layout and behaviour.** The pages keep the classic dashboard's
  layout, labels, colours and behaviour; deviations are for safety or for
  things that would not work otherwise. The on-disk layout of the radio
  configuration stays compatible.
- **No PHP**, no nginx, nothing proxied to an old dashboard.
- **Safe writes.** Every configuration write goes through a restricted helper,
  is validated, checked against the form revision and rolled back if the
  service fails to restart.
- **Secrets** (passwords, API keys, tokens, Wi-Fi keys) never appear on a
  command line, in logs, in test evidence or in screenshots.

## Development setup

You need Go (the version in [`panel/go.mod`](../panel/go.mod)), Node.js 22
with npm, and Python 3.11 or newer. The same commands run in CI:

```sh
cd dashboard
npm ci
npm test                                   # UI unit tests
go -C ../panel test ./...                  # Go backend
python3 -B -m unittest discover -s ../panel/helper
python3 -B -m unittest discover -s ../radio -p 'test_gospot_*.py'
debian/test-gospot-conf-merge.sh
debian/test-gospot-apt-source.sh
../radio/test_seed_configs.sh
```

The browser scenarios on an isolated stand are `dashboard/qa/real-write/run.sh`;
the image checks are described in [docs/IMAGE-TESTING.md](../docs/IMAGE-TESTING.md).
How the pieces fit together: [docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md)
and [docs/BUILD.md](../docs/BUILD.md).

## Commits and pull requests

- Work on a branch and open a pull request against `main`; fill in the
  template.
- Commit messages are in English: a short imperative subject ("Fix the DMR
  master signal with Type=Direct"), then a body that says why.
- Keep one logical change per pull request and keep the tests green. Add or
  update tests for the behaviour you change.
- Screenshots of the pages are welcome for UI changes; remove callsigns,
  addresses and keys you do not want to publish.

## Licence

GoSpot is licensed under the GNU General Public License, version 2 or (at
your option) any later version ([LICENSE](../LICENSE)). By contributing you
agree that your contribution is published under the same licence.

Everyone taking part is expected to follow the
[Code of Conduct](CODE_OF_CONDUCT.md).
