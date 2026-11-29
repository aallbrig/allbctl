---
weight: 3
bookFlatSection: true
title: "Status Command"
---

# Status Command

The `allbctl status` command displays comprehensive system information, similar to neofetch but with more development-focused details.

## Basic Usage

```bash
allbctl status
allbctl status --output json   # the same report as one JSON document
```

Every section is gathered at the same time and printed in a fixed order, each
as soon as it and the sections before it are ready, so the first lines appear
while the slower ones (package managers, cloud CLIs) are still being asked.

## Output Sections

### Header
- Username@Hostname
- allbctl version and commit hash

### System Information
- Operating system and version
- Hostname
- Shell (e.g., `/usr/bin/zsh`, `C:\WINDOWS\system32\cmd.exe`)
- Terminal emulator:
  - **Windows**: Windows Terminal, PowerShell Core, PowerShell, Command Prompt (cmd.exe), Git Bash, ConEmu
  - **Unix-like**: tmux, iTerm2, kitty, alacritty, konsole, gnome-terminal, and more
- **CPU**: model, architecture, clock, physical and logical cores; `P-cores` and
  `E-cores` on Apple Silicon; a `Layout` line on multi-socket machines
- **GPU(s)**: name and vendor, plus memory, driver, compute capability and
  clocks where the tooling reports them. Details come from `nvidia-smi` when it
  is installed, otherwise from `lspci` (Linux), `system_profiler` (macOS) or
  PowerShell CIM queries (Windows)
- **Memory**: total memory the operating system sees, in binary gigabytes
  (for example `31.2 GiB` on a 32 GB machine)
- **Disks**: one entry per physical store, at its most meaningful mount, with
  size, used and free space in GiB. Virtual filesystems, snap and loop images,
  bind mounts of a store that is already listed, and the volumes macOS keeps
  for itself are left out: an Apple Silicon Mac shows its APFS container once,
  at `/`. Inside a container, files bind-mounted from the host (`/etc/hosts`,
  `/etc/resolv.conf`, `/etc/hostname`) are not listed either
- **Hardware**: the machine's manufacturer and model, e.g.
  `Apple MacBook Pro (Mac15,9)`, `Dell Inc. XPS 13 9310` or
  `Raspberry Pi 4 Model B Rev 1.4`. It is read from `sysctl hw.model` and
  `system_profiler` on macOS (the model name is cached: it never changes),
  from the DMI table or the device tree under `/sys` on Linux, and from
  `Win32_ComputerSystem` on Windows; `Unknown` where the machine does not
  identify itself (WSL 1, some containers)

### Development Tools
- **Runtimes**: Detected programming languages (Python, Go, Node.js, Java, etc.)
  with `current → newer` when a newer release is known (`(LTS)` for Node.js and Java)
- **Databases**: Detected database clients with versions; `[running]` when the server is up
- **AI Agents**: Detected AI coding assistants with versions
- **Package Managers**: System, language (version managers) and runtime package managers
- **Packages**: Package counts from all detected managers, with
  `(N want updates)` when updates are pending
- **Cloud Native**: Cloud CLI tools (AWS CLI, gcloud, Azure CLI, kubectl) with profile counts
- **Projects**: Git repositories in ~/src directory, the five most recently touched

Most of this is learned by running other tools, and most of those answers
only change when the tool, or what it reports on, changes. They are therefore
cached in the user cache directory (`$XDG_CACHE_HOME/allbctl/updates`, or the
operating system's default), each under a fingerprint of what it depends on
and for a limited time:

| Answer | Served from the cache until |
|---|---|
| Version of a tool (`--version`) | the tool's executable changes (path, size or modification time), a version pin file in the working directory changes (`go.mod`, `rust-toolchain`, `.tool-versions`, …), or 6 hours pass. Launchers of version managers (`…/shims/…`) are always asked. |
| Package count of a manager | the manager's record of installed packages changes (Homebrew's `Cellar`/`Caskroom`, npm's global `node_modules`, pip's `site-packages`, `~/.cargo/.crates.toml`, …) or 6 hours pass; 10 minutes for a manager without such a record. `go` is always asked (its "packages" are a directory listing). |
| Number of Ollama models (`ollama list`) | a model manifest under `~/.ollama/models/manifests` (or `$OLLAMA_MODELS`) is added, removed or rewritten, the Ollama server starts or stops listening, or 6 hours pass. Asked every time when there are no manifests to go by or `OLLAMA_HOST` names another machine. |
| Outdated packages of a manager | 6 hours pass, or `allbctl update` runs that manager |
| Newest upstream release of a tool | 24 hours pass |
| CI status of a repository's branch (one GitHub API call per ten repositories that have to be asked about) | the branch gets a new commit or 10 minutes pass; a failed look-up is remembered just as long, and once the look-ups time out the remaining repositories of that run are not asked |
| A repository's remote | its or your git configuration changes, or 24 hours pass |
| "AWS accepts this profile's credentials" (`aws sts get-caller-identity`) | the AWS configuration or the single sign-on cache changes or 1 hour passes; "not connected" for 10 minutes |
| "kubectl reaches a cluster" (`kubectl cluster-info`) | the kubeconfig changes or 10 minutes pass |
| Number of kubectl contexts (`kubectl config get-contexts`) | a kubeconfig file (`$KUBECONFIG`, or `~/.kube/config`) changes in size or modification time, or 6 hours pass. Only the number is kept, never a context's name. |
| GPUs of a Mac (`system_profiler`) | the machine restarts or 7 days pass |
| Public IP address | the local network changes (default gateway, or the address or state of any interface) or 1 hour passes; a failed look-up for 5 minutes |

A check that failed is asked again after an hour at the latest. The cache
never holds a credential or an account identifier: of a network call made
with your credentials only what `status` prints is kept (whether it
succeeded; the name and conclusion of a check run). It does hold your public
IP address, for the hour it is served from there, in a file only you can
read. Everything else — the
state of every repository's working tree, listening ports, running servers,
disks, memory, the local network — is asked for on every run.

`allbctl status --refresh` ignores the cache and asks everything again. With
`--debug`, stderr shows whether each answer came from the cache and how old it
was (`update-cache.hit` / `update-cache.miss`) and how long every section took
(`status.section`).

#### What leaves the machine

`status` describes the machine it runs on, and nearly all of it is read
locally. This is everything it sends anywhere else. All of it is cached as
described above, so a second run within the stated time contacts nobody but
the connectivity check, and `--refresh` asks every one of them again.

| What | Who is contacted | How often |
|---|---|---|
| Connectivity check | `8.8.8.8`, TCP port 53. The connection is opened and closed; nothing is sent. | every run |
| Public IP address | `https://ifconfig.me/ip`: one `GET` made by allbctl itself (no `curl`), over IPv4, with `User-Agent: allbctl`, no cookies and no redirects followed. The service sees the address it is asked from, which is the answer. | once per network and hour, and only when the connectivity check succeeded: offline, nothing is asked |
| Newest release of an installed tool | `nodejs.org` (Node.js), `endoflife.date` (Python, Ruby), `go.dev` (Go), `pypi.org` (pip), `api.github.com` (`releases/latest` of `npm/cli` and `ollama/ollama`). Unauthenticated `GET`s with `User-Agent: allbctl`; the installed version is not sent. | once per tool and 24 hours |
| Outdated packages | whatever the package manager's own check contacts: the npm registry (`npm outdated -g`), the Python package index (`pip list --outdated`), and on Linux and Windows the configured remotes of `flatpak`, `snap`, `dnf`/`yum`, `checkupdates`, `choco` and `winget`. `brew outdated` runs with auto-update and analytics switched off and `apt list --upgradable` reads the existing package lists: neither fetches anything. | once per manager and 6 hours |
| CI status of the repositories under `~/src` | the GitHub API (`api.github.com`, or the host `gh` is configured for), through `gh api graphql` and therefore with your `gh` login: one request per ten repositories whose status is not cached, asking for the name and conclusion of the check runs of the branch each is on. Every repository that is on a branch and has an `origin` remote is asked about by the `owner/name` of that remote. A request that fails or is not answered within 2.5 seconds is replaced by one `gh api repos/<owner>/<name>/commits/<branch>/check-runs` per repository. | once per branch head and 10 minutes |
| "AWS accepts this profile's credentials" | AWS STS, through `aws sts get-caller-identity --profile <name>` with that profile's credentials, for every configured profile | once per profile and hour |
| "kubectl reaches a cluster" | the API server of the current kubeconfig context, through `kubectl cluster-info` | once per 10 minutes |

allbctl itself sends nothing else: no analytics, no crash reports, and no
telemetry unless you set `OTEL_EXPORTER_OTLP_ENDPOINT`, in which case
traces, metrics and logs go to the endpoint you named. `gcloud` and `az` are
only asked about their local configuration. The tools `status` asks for
their version or their packages are run as you would run them yourself;
what one of them does on its own account when started (an update notice, its
own usage statistics) is that tool's, and is switched off in that tool.

On a cold cache the sections still appear in their fixed order, each as soon
as it and those before it are ready. The slowest one is usually `Packages`
(`brew outdated` and `pip list --outdated` take a couple of seconds each and
run side by side), so `Cloud Native` and `Projects`, which follow it, appear
together with it even when they were ready earlier.

### Network Information
- Primary interface, its address and the default gateway (the IPv4 gateway
  when the interface has both an IPv4 and an IPv6 one)
- WiFi network, band, link speed and signal
- VPN tunnel, when one is up
- DNS servers
- Public IP and internet connectivity
- The other interfaces
- **Ports**: number of listening TCP and UDP sockets

### Additional Information
- Browsers: Detected web browsers with versions

Lines with nothing to report (for example Runtimes, Databases or Browsers on a
machine that has none) are left out.

## Example Output

```
dev@dev-laptop
allbctl v0.0.43 (commit abc1234)

OS:        ubuntu 24.04
Hostname:  dev-laptop
Shell:     /usr/bin/zsh
Terminal:  tmux
CPU:
  Model:     13th Gen Intel(R) Core(TM) i7-1360P
  Arch:      x86_64
  Clock:     5.00 GHz
  Cores:     12 physical, 16 logical (2 threads/core)
GPU(s):
  Name:      NVIDIA RTX A500 Laptop GPU
  Vendor:    NVIDIA
  Memory:    4096 MiB
Memory:    31.2 GiB
Disks:     2 total (1383.7 GiB)
  Mount:     /
  Device:    /dev/nvme0n1p2
  Type:      ext4
  Size:      467.9 GiB total
  Used:      211.3 GiB (45.2%)
  Free:      256.6 GiB

  Mount:     /home
  Device:    /dev/sda1
  Type:      ext4
  Size:      915.8 GiB total
  Used:      402.1 GiB (43.9%)
  Free:      513.7 GiB
Hardware:  Dell Inc. XPS 13 9310
Runtimes:  Python (3.12.3), Node.js (22.11.0 → 24.11.1 (LTS)), Go (1.25.5)
Databases: sqlite3 (3.45.1), postgres (16.6) [running]

Network:
  Primary Interface: wlp0s20f3 (192.0.2.10/24)
    WiFi: example-wifi @ 5.24 GHz (802.11ac/ax)
    Speed: 866.7 Mbps | Signal: -56 dBm (Good)
    Gateway: 192.0.2.1

  DNS:
    System: 192.0.2.1

  Connectivity:
    Public IP: 203.0.113.10
    Internet: ✓ Connected

  Other Interfaces:
    lo: 127.0.0.1/8
    docker0: 172.17.0.1/16

Ports:     24 listening (TCP: 18, UDP: 6)

Browsers:
  Chromium (145.0.7632.45), Firefox (147.0.3)

AI Agents:
  copilot (0.0.365), claude (2.0.76)

Package Managers:
  System:         apt (2.8.3), flatpak (1.14.6)
  Language:       nvm (0.40.3)
  Runtime:        npm (11.6.2 → 11.7.0), pip (24.0), go (1.25.5)

Packages:
  dpkg:           2166 packages
  apt:            1991 packages (34 want updates)
  npm:            10 packages (5 want updates)
  pip:            110 packages

Cloud Native:
  aws (2.33.1) - 1 profile ✓
  kubectl (1.34.2) [kustomize: 5.7.1] - 0 contexts ✗

Projects: 12 total (7 dirty)
  Last 5 recently touched:
    ~/src/allbctl*       dev/allbctl       2026-03-07 16:19 EST -0500  [uncommitted changes]
    ~/src/dotfiles       dev/dotfiles      2026-03-07 11:40 EST -0500  ✓
    ~/src/notes*         dev/notes         2026-03-06 15:41 EST -0500  [unpushed commits]
    ~/src/scratch*       -                 2026-03-05 14:49 EST -0500  [uncommitted changes, no upstream]
    ~/src/website        dev/website       2026-03-04 14:30 EST -0500
```

On an Apple Silicon Mac the hardware part looks like this:

```
CPU:
  Model:     Apple M2
  Arch:      arm64
  Clock:     3.50 GHz
  Cores:     8 physical, 8 logical
  P-cores:   4 (performance)
  E-cores:   4 (efficiency)
GPU(s):
  Name:      Apple M2
  Vendor:    Apple
Memory:    16.0 GiB
Disks:     1 total (460.4 GiB)
  Mount:     /
  Device:    /dev/disk3s1s1
  Type:      apfs
  Size:      460.4 GiB total
  Used:      212.4 GiB (46.1%)
  Free:      248.0 GiB
Hardware:  Apple MacBook Air (Mac14,2)
```

## Subcommands

Each of these prints one part of the picture, usually in more detail than the
main report:

- [Runtimes](runtimes)
- [Projects](projects)
- [Packages](packages)
- [Databases](databases)
- [Cloud Native](cloud-native)
- [Network](network)
- [Ports](ports)

These report things that are **not** part of `allbctl status`:

- [Containers](containers)
- [Git](git)
- [Security](security)
- [Systemctl](systemctl)

A subcommand asked about a tool that is absent says so in one line and exits
0: `git: not installed`, `systemctl: not available on macOS`.
