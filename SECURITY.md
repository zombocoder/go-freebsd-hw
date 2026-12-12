# Security Policy

## Supported versions

Security fixes are made on the `main` branch and released as a new version
of the latest release (currently 0.x).

## Reporting a vulnerability

Please **do not open a public issue** for security problems. Report them
privately through GitHub:
[Report a vulnerability](https://github.com/zombocoder/go-freebsd-hw/security/advisories/new).

Please include what you can of the following:

- the affected function and the commit you tested;
- the FreeBSD version (`freebsd-version -ku`) and the architecture;
- a minimal program or the steps that reproduce the problem;
- the expected impact, for example a value misdecoded from a kernel
  reply, an unbounded allocation, a crash on unusual hardware, or a disk
  serial or MAC address leaking into output that should not contain it.

You should get a first response within a week. When a fix is available,
the advisory is published with credit to the reporter unless you prefer
otherwise.

## Scope

The library, its ioctl and system call wrappers, its parsing of kernel
replies (`/dev/pci`, ifmib, GEOM and topology XML) and `hwctl`. Wrong data
reported by drivers belongs to
[FreeBSD](https://bugs.freebsd.org/). See [docs/security.md](docs/security.md)
for the threat model.
