# go-freebsd-hw

[![CI](https://github.com/zombocoder/go-freebsd-hw/actions/workflows/ci.yml/badge.svg)](https://github.com/zombocoder/go-freebsd-hw/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/zombocoder/go-freebsd-hw.svg)](https://pkg.go.dev/github.com/zombocoder/go-freebsd-hw)
[![Go Report Card](https://goreportcard.com/badge/github.com/zombocoder/go-freebsd-hw)](https://goreportcard.com/report/github.com/zombocoder/go-freebsd-hw)
[![License](https://img.shields.io/badge/license-BSD--2--Clause-green.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-%3E%3D1.25-00ADD8.svg)](https://golang.org/)

Read-only hardware discovery for FreeBSD, from Go.

The library gives installers, capacity planners and diagnostic tools a
typed, versioned inventory of the machine. It reads the kernel directly:
sysctl (through [go-freebsd-sysctl](https://github.com/zombocoder/go-freebsd-sysctl)),
the `/dev/pci` ioctl, interface ioctls and `cpuset_getaffinity(2)`. It
does not use cgo, does not run `pciconf`, `ifconfig` or `geom`, and needs
no privileges.

- **System:** kernel and userland release, architecture, physical or
  virtual (`kern.vm_guest`), boot firmware.
- **CPU:** model, vendor, cores, threads, the CPUs this process may
  actually use (cpuset), scheduler topology with caches and SMT, NUMA
  domains, instruction-set features.
- **Memory:** physical and installed RAM, an available estimate with its
  source, page size, free memory per NUMA domain.
- **PCI:** every function with IDs, class, driver and unit, NUMA domain;
  falls back to the device tree when `/dev/pci` is not readable.
- **Network:** each interface classified as device, loopback, VLAN,
  bridge, lagg, tunnel or virtual; PCI association and a stable ID; link,
  media and speed from `SIOCGIFMEDIA`; supported and enabled offloads;
  RX/TX queues and their CPUs for iflib(4) drivers and vtnet(4).
- **Storage:** GEOM disks with size, sector and stripe sizes, model;
  serial numbers only on request. Partitions and layers are not counted.
- **Interrupts:** sources, counts and CPU affinity.
- **Crypto:** CPU instructions, kernel crypto drivers, kernel TLS.
- **Requirements:** check an inventory against what a product needs;
  anything unknown makes the result indeterminate, never a pass.

Facts that may be missing are `Observation`s: a value with its source,
or a state (`unavailable`, `denied`, `unsupported`, `unknown`) that says
why there is none. Nothing is inferred from interface names, and a
virtual NIC's speed is marked as nominal.

## Requirements

- FreeBSD 15.1 or 14.x, amd64 (tested on 15.1-RELEASE-p8; CI runs 14.5
  and 15.1 in VMs). arm64 builds but is not qualified yet; see
  [docs/compatibility.md](docs/compatibility.md).
- Go 1.25 or later. No C compiler is needed.
- No privileges. In a jail, domains the jail cannot see are reported as
  not collected or `denied`, and the rest is still returned.

## Installation

```sh
go get github.com/zombocoder/go-freebsd-hw
```

## Quick start

```go
ctx := context.Background()

c, err := hw.New()
if err != nil {
	return err
}
defer c.Close()

inv, err := c.Discover(ctx, hw.DiscoverOptions{})
if err != nil {
	return err // only cancellation or a closed client
}
for _, d := range inv.Domains {
	if !d.Collected {
		log.Printf("%s: %s", d.Domain, d.Error)
	}
}
for _, n := range inv.Network {
	if n.Kind != hw.KindDevice {
		continue
	}
	speed, ok := n.SpeedMbps.Get()
	fmt.Println(n.Name, n.StableID, n.PCIAddress, speed, ok, n.Capabilities.Enabled)
}
```

Checking requirements:

```go
v := hw.ValidateRequirements(inv, hw.Requirements{
	MinUsableCPUs:   2,
	MinMemoryBytes:  2 << 30,
	MinDeviceNICs:   2,
	MinNICSpeedMbps: 1000,
	CPUFeatures:     []string{"aes"},
})
switch v.Verdict {
case hw.Pass:
case hw.Fail, hw.Indeterminate:
	for _, is := range v.Issues {
		fmt.Println(is.Verdict, is.Path, is.Message)
	}
}
```

Single domains: `CPU`, `Memory`, `PCI`, `Network`, `Storage`,
`Interrupts`. More: [examples/inventory](examples/inventory).

## API overview

| Area | API |
|---|---|
| Lifecycle | `New`, `Close`, options `WithSysctl`, `WithQueueAdapters` |
| Discovery | `Discover` with `DiscoverOptions{Domains, IncludeSerials, MaxDevices}`; `CPU`, `Memory`, `PCI`, `Network`, `Storage`, `Interrupts` |
| Result | `Inventory` (schema version, timestamp, per-domain status, warnings), `Observation[T]`, `State` |
| Queues | `QueueAdapter`, `DefaultQueueAdapters`, `IflibAdapter`, `VtnetAdapter` |
| Policy | `ValidateRequirements`, `Requirements`, `Validation`, `Issue` |
| Sharing | `Inventory.Redacted` |

The JSON form of `Inventory` is stable within a schema version
(`schema_version`), and two discoveries of an unchanged machine produce
identical JSON apart from `collected_at`.

## Command-line tool

`hwctl` is a thin diagnostic client of the library:

```sh
hwctl discover                     # summary
hwctl discover --json --redact     # full inventory, safe to paste in an issue
hwctl cpu --topology
hwctl network --interface em0
hwctl pci
hwctl storage
hwctl validate --requirements req.json        # exit 0 pass, 1 fail, 3 indeterminate
```

## How it works

See [docs/architecture.md](docs/architecture.md). Every ioctl number,
struct size and field offset is compared with the installed headers by a
C probe in the test suite, and the native tests compare the inventory
with `pciconf -l`, `ifconfig -m`, `cpuset -g`, `vmstat -i` and
`kern.disks` on the machine they run on.

## Development

```sh
make fmt-check vet test-unit test-race   # test-race: Linux/macOS
make test-fuzz FUZZTIME=30s
make remote TEST_HOST=myhost T=test-unit
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

BSD 2-Clause. See [LICENSE](LICENSE).
