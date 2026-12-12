# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-12

First release.

### Added

- Read-only, unprivileged, pure-Go hardware discovery: no cgo, no
  programs run. Builds with `CGO_ENABLED=0` for amd64 and arm64.
- `Discover` with per-domain collection status and structured warnings;
  one failing domain does not hide the others.
- System (kernel and userland release, virtualization, boot method), CPU
  (model, vendor, cores, usable cpuset, scheduler topology, NUMA,
  features), memory (physical, installed, available estimate, per
  domain), PCI (`/dev/pci` with paginated, change-safe enumeration and a
  device-tree fallback), network (classification, stable ID, PCI
  association, link, media and speed from `SIOCGIFMEDIA`, offloads from
  `SIOCGIFCAP`, queues), GEOM disks (serials opt-in), interrupts with
  affinity, crypto capability.
- FreeBSD 14 `struct pci_conf` layout, used when the kernel refuses the
  FreeBSD 15 request.
- PCI association through bus ancestors (vtnet on virtio_pci).
- `QueueAdapter` with built-in iflib(4) and vtnet(4) adapters.
- `ValidateRequirements`: unknown facts give `indeterminate`, never pass.
- `Inventory.Redacted` for sharing; deterministic, versioned JSON.
- `hwctl` diagnostic CLI and `examples/inventory`.
- ABI gate comparing every ioctl number, size and offset with the
  headers; native tests against `pciconf`, `ifconfig`, `cpuset`,
  `vmstat` and `kern.disks`.

[Unreleased]: https://github.com/zombocoder/go-freebsd-hw/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/zombocoder/go-freebsd-hw/releases/tag/v0.1.0
