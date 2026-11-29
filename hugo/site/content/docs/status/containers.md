---
weight: 5
title: "Containers"
---

# Status Containers

Display what the container runtimes (Docker, Podman) are holding and whether
this machine is itself virtualized.

## Usage

```bash
allbctl status containers
allbctl status containers --output json
```

## Output

Running containers and local images for each runtime that is installed, then
the virtualization status:

```
Containers/Virtualization:

  Docker:
    Running Containers: 3
    Images: 5
    Image List:
      - alpine/curl:latest
      - node:22-alpine
      - localstack/localstack:latest
      - public.ecr.aws/lambda/nodejs:20-x86_64
      - postgres:16-alpine

  Virtualization: None detected (bare metal)
```

The image list is only printed when there are at most 10 images; with more,
only the count is shown.

Inside a virtual machine or container (Linux):

```
Containers/Virtualization:

  Docker:
    Running Containers: 0
    Images: 2
    Image List:
      - alpine:3.20
      - postgres:16-alpine

  Virtualization: kvm
```

With neither Docker nor Podman installed:

```
Containers/Virtualization:

  Virtualization: None detected (bare metal)
  No container runtimes detected
```

## What Is Detected

### Containers
- **Docker** and **Podman**, each when its CLI is on `PATH`: the number of
  running containers (`ps -q`) and the local images (`images`).
- A runtime whose daemon cannot be reached is still listed, with zero
  containers and images.

### Virtualization
- Whether this machine is a guest, as reported by `systemd-detect-virt`
  (for example `kvm`, `vmware`, `wsl`, `docker`).
- Linux only. On macOS and Windows, and on Linux without
  `systemd-detect-virt`, the line always reads `None detected (bare metal)`.

Virtual machines *hosted* by this machine are not listed here; VirtualBox and
Vagrant machines are counted by [`status list-packages`](../packages).

## Integration

This information is not part of the `allbctl status` report; run the
subcommand to see it.
