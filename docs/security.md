# Security model

- **Read only.** The library issues only read ioctls (`PCIOCGETCONF`,
  `SIOCGIFCAP`, `SIOCGIFMEDIA`), sysctl reads and `cpuset_getaffinity`.
  It writes no sysctl and no file. `TestNoExecNoCgo` keeps `os/exec` and
  cgo out of library code.
- **No privileges needed.** `/dev/pci` is world-readable on stock
  FreeBSD; when it is not (a jail, hardened devfs rules) PCI falls back to
  the device tree and says so in a warning.
- **Untrusted input.** Kernel replies are bounded and validated: PCI
  pages are capped by `MaxDevices` and restarts, XML is depth-limited and
  consistency-checked, fixed-size records are length-checked before
  decoding. The parsers are fuzzed.
- **Identifying data.** Disk serials are read only with
  `IncludeSerials`. MAC addresses are part of the inventory because
  installers need them; `Inventory.Redacted` and `hwctl --redact` remove
  serials, MACs and MAC-based IDs before sharing.
- **Denied versus absent.** A permission failure is reported as `denied`,
  not as missing hardware, so a jailed run never looks like a smaller
  machine to `ValidateRequirements`; uncollected domains make its result
  indeterminate.
