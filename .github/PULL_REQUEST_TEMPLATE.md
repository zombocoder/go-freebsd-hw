## What and why

<!-- What does this change do, and what problem does it solve? Link issues with "Fixes #123". -->

## How it was tested

<!-- CI runs the unit tests with -race on Linux and macOS and the native oracle tests in FreeBSD 14.x and 15.x VMs. If you also tested on real hardware, say which, e.g.:
     make remote TEST_HOST=myhost T=test-unit on FreeBSD 15.1, Intel X710 (ixl) -->

## Checklist

- [ ] New behavior is covered by tests (a failing test first, then the fix)
- [ ] Every kernel constant or reply format comes from the FreeBSD headers or source and is checked by `TestHeaderLayout` or a native test; nothing is guessed
- [ ] Raw system calls stay in `internal/native`; the rest is pure Go and builds on any OS
- [ ] No cgo, no `os/exec`, no shell in library code (`TestNoExecNoCgo`)
- [ ] Every exported identifier has a doc comment (`TestAllExportedHaveDocs`)
- [ ] The library only reads: no ioctl, sysctl write or file write that changes the system
- [ ] Unknown facts are reported as `unknown`/`unavailable` with a reason, never as a guessed value
- [ ] Public API changes are documented (doc comments, README, examples) and listed in `CHANGELOG.md`; support changes update `FEATURES.md` and `docs/compatibility.md`
- [ ] `gofmt -l .` prints nothing
