# Security policy

**EN** | [RU](SECURITY.ru.md)

## Reporting a vulnerability

Please **do not** open a public issue, discussion or pull request for a
security problem. Report it privately through GitHub:

1. Open [**Report a vulnerability**](https://github.com/shaposhnikoff/gospot-radio/security/advisories/new)
   (the *Security* tab of this repository → *Report a vulnerability*).
2. Describe the problem, the GoSpot version (`gospot version`), the board and
   the OS, and how to reproduce it. A proof of concept helps; keep real
   passwords, API keys and tokens out of it.

Only the maintainers see the report. You will get an answer in the advisory;
this is a spare-time project, so please allow a few days. When a fix is
released, the advisory is published with credit to you unless you prefer
otherwise.

## Supported versions

Security fixes go into the **latest release** in
[Releases](https://github.com/shaposhnikoff/gospot-radio/releases) and the
[apt repository](https://shaposhnikoff.github.io/gospot-repo/). Older releases
are not patched; upgrade with `sudo apt update && sudo apt upgrade`.

## Scope

In scope: everything in this repository — the operator panel, the HTTPS
administration, the `gospot` command line, the root helpers and their sudo
rules, the `gospot` and `gospot-radio` packages, and the OS image.

The radio programs themselves (MMDVMHost, the gateways, the D-Star daemons)
are upstream software by their authors; please report their bugs upstream.
If the way GoSpot packages, configures or exposes them makes a problem worse,
that is in scope here.

The signed apt repository and the host files have their own policies:
[gospot-repo](https://github.com/shaposhnikoff/gospot-repo/security/policy) and
[gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles/security/policy).

## Hardening already in place

The design choices that a report may touch are documented in
[docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md): the administration listens on
HTTPS with a password, every write goes through a restricted helper, secrets
are masked in logs and in the CLI, and radio services are installed
disabled.
