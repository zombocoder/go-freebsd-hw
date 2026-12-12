# go-freebsd-hw Features

Every feature, the requirement it covers from the P0 specification
(HW-xx), and its qualification status. "Qualified" means a native test on
the named release passed; see [docs/compatibility.md](docs/compatibility.md).

| Feature | API | Spec | Status (15.1 amd64) |
|---|---|---|---|
| Kernel/userland release, arch, physical/virtual, boot method | `SystemInfo` | HW-01 | qualified |
| CPU model, vendor, cores, threads, usable cpuset, topology, NUMA | `CPUInfo`, `CPUGroup` | HW-02 | qualified (incl. restricted cpuset) |
| Physical/installed RAM, available estimate with source, per-domain free | `MemoryInfo` | HW-03 | qualified |
| PCI functions via `/dev/pci`: paginated, restart on list change, bounded | `PCIDevice` | HW-04 | qualified (matches `pciconf -l`) |
| PCI fallback from the device tree when `/dev/pci` is denied | `PCIDevice.Source` | HW-04 | unit-tested |
| NIC classification, stable ID, PCI association, MAC, MTU | `NIC` | HW-05 | qualified (matches `ifconfig -l`) |
| Link, media, speed (`SIOCGIFMEDIA`, `if_data` fallback; nominal marked) | `NIC.Link`, `Media`, `SpeedMbps` | HW-05 | qualified (em, tap) |
| Supported/enabled offloads | `NIC.Capabilities` | HW-05 | qualified (matches `ifconfig -m`) |
| RX/TX queues and RX CPUs; pluggable adapters | `Queues`, `QueueAdapter` | HW-06 | qualified for iflib (em); vtnet in CI |
| Interrupt sources, counts, CPU affinity | `Interrupt` | HW-06 | qualified (matches `vmstat -i`) |
| GEOM disks: size, sector/stripe size, model, serial opt-in; no layers | `Disk` | HW-07 | qualified (matches `kern.disks`) |
| CPU crypto instructions vs kernel drivers vs kernel TLS | `CryptoInfo` | HW-08 | qualified |
| Domain status, warnings, sources, timestamp, limits, redaction | `Inventory`, `Redacted` | HW-09 | qualified |
| Requirement evaluation; unknown is indeterminate | `ValidateRequirements` | HW-10 | unit-tested |
| Diagnostic CLI | `cmd/hwctl` | CLI | qualified |

Not provided yet: PCIe link capabilities (HW-04 optional), queue adapters
for drivers outside iflib and vtnet (mlx5, cxgbe), physical sector size
separate from the stripe size.

Not provided, by design: changing anything (tuning belongs to
go-freebsd-tuning), loading drivers, probing devices, and SMART or other
commands sent to disks.
