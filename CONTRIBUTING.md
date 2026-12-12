# Contributing

Thanks for your interest in improving go-freebsd-hw.

## Ground rules

- **Read only.** The library must never change the system: no write
  ioctls, no sysctl writes, no files written. It runs unprivileged.
- **Never guess a kernel constant, layout or reply format.** Every fact
  must come from the FreeBSD headers or source (`sys/sys/pciio.h`,
  `sys/net/if.h`, `sys/net/if_media.h`, `sys/net/if_mib.h`,
  `sys/sys/cpuset.h`) and be checked: constants and layouts by
  `TestHeaderLayout`, behavior by a native test that compares with
  `pciconf(8)`, `ifconfig(8)`, `cpuset(1)`, `vmstat(8)` or `kern.disks`.
- **Unknown is an answer.** If a fact cannot be read, report it as
  `unknown`, `unavailable`, `denied` or `unsupported` with a source; never
  fill in a plausible value. Never infer hardware from an interface name.
- **Raw system calls belong to `internal/native` and nowhere else.** The
  other packages are pure Go and must build and test on any OS.
- **No cgo, no shell, no `os/exec`** in library code. `TestNoExecNoCgo`
  enforces this. Tests may run base utilities as oracles.
- **Every exported identifier has a GoDoc comment.**
  `TestAllExportedHaveDocs` enforces this.
- **Write the test first.** The fake platform and `sysctltest` tree in
  `hw_test.go` reproduce almost any machine; add sanitized real output to
  `testdata/` (remove serial numbers and UUIDs).

## Running the tests

```sh
make fmt-check vet test-unit test-race   # test-race: Linux/macOS only
make test-fuzz FUZZTIME=30s
```

On FreeBSD, `make test-unit` also runs the native oracle tests and the
ABI gate (it needs `cc` from the base system). They need no privileges.

From a non-FreeBSD workstation, `make remote T=<target> TEST_HOST=<host>`
runs a target on a FreeBSD host over ssh.

## Adding a queue adapter

Queue counts are driver-specific. A new `QueueAdapter` must read only
sysctls the driver registers, must say in `Supports` exactly which driver
it handles, and needs a native test result from real hardware or a VM in
the pull request.

## Supporting a new FreeBSD release

Run the native tests on the release, add its evidence under
`tests/results/<release>/<arch>/`, and update
[docs/compatibility.md](docs/compatibility.md). If `TestHeaderLayout`
fails, the release changed the ABI: add per-release handling rather than
editing a constant in place.

## Continuous integration

`.github/workflows/ci.yml` runs on every push to `main` and every pull
request:

- **Linux and macOS:** `gofmt`, `go mod tidy -diff`, `go vet` for the host
  and FreeBSD amd64/arm64, a cgo-free cross-build, unit tests with `-race`
  and a short fuzz run.
- **FreeBSD 14.5 and 15.1 VMs:** unit, native oracle and ABI gate tests,
  as an ordinary user and as root. The VMs have virtio NICs and disks.

## Pull requests

Keep changes focused. Update `CHANGELOG.md` and, when you change what is
supported, `FEATURES.md` and `docs/compatibility.md`. The pull request
template has a short checklist; CI must be green.
