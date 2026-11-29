---
weight: 1
title: "Installation"
---

# Installation

allbctl is a single binary for Linux, macOS and Windows, on x86-64 and arm64.

## Homebrew (macOS and Linux)

```bash
brew install aallbrig/tap/allbctl
```

or, in two steps:

```bash
brew tap aallbrig/tap
brew install allbctl
```

To update: `brew upgrade allbctl`.

## APT (Debian / Ubuntu)

```bash
# Add the GPG key
curl -fsSL https://aallbrig.github.io/apt-repo/KEY.gpg | sudo gpg --dearmor -o /usr/share/keyrings/allbctl.gpg

# Add the repository
echo "deb [signed-by=/usr/share/keyrings/allbctl.gpg] https://aallbrig.github.io/apt-repo stable main" | sudo tee /etc/apt/sources.list.d/allbctl.list

# Install
sudo apt update
sudo apt install allbctl
```

To update: `sudo apt update && sudo apt install --only-upgrade allbctl`.
To uninstall: `sudo apt remove allbctl`.

## Chocolatey (Windows)

```powershell
choco install allbctl
```

To update: `choco upgrade allbctl`. To uninstall: `choco uninstall allbctl`.

> [!NOTE]
> The Chocolatey community repository reviews every package version by hand
> before listing it, and does not accept a new version while an earlier one is
> still waiting. The version `choco` offers can therefore be behind the latest
> release. When you need the newest one, use a release archive.

## Container image

Every release is published to the GitHub Container Registry as
`ghcr.io/aallbrig/allbctl`, tagged with the version (without the leading `v`)
and `latest`.

```bash
docker run --rm ghcr.io/aallbrig/allbctl:latest version
```

A container only sees itself. To report on the machine it runs on, share the
host's namespaces and mount its files read-only:

```bash
docker run --rm --pid=host --net=host \
  -v /proc:/proc:ro -v /sys:/sys:ro -v /etc:/etc:ro -v "$HOME:$HOME:ro" \
  ghcr.io/aallbrig/allbctl:latest status
```

The image runs as an unprivileged user and contains `git` and `curl`; tools
that are not in the image (package managers, cloud CLIs, `docker`) are
reported as not installed.

## Release archives

Each [release](https://github.com/aallbrig/allbctl/releases/latest) has one
archive per platform, a `SHA256SUMS` file, and signed build provenance.

| Platform | Archive | Binary inside |
|---|---|---|
| Linux x86-64 | `allbctl-linux-amd64.tar.gz` | `allbctl_linux_amd64` |
| Linux arm64 | `allbctl-linux-arm64.tar.gz` | `allbctl_linux_arm64` |
| macOS Intel | `allbctl-darwin-amd64.tar.gz` | `allbctl_darwin_amd64` |
| macOS Apple Silicon | `allbctl-darwin-arm64.tar.gz` | `allbctl_darwin_arm64` |
| Windows x86-64 | `allbctl-windows-amd64.zip` | `allbctl_windows_amd64.exe` |
| Windows arm64 | `allbctl-windows-arm64.zip` | `allbctl_windows_arm64.exe` |

### Linux and macOS

```bash
# Pick the archive for your platform from the table above
ARCHIVE=allbctl-linux-amd64.tar.gz

curl -LO "https://github.com/aallbrig/allbctl/releases/latest/download/$ARCHIVE"
curl -LO https://github.com/aallbrig/allbctl/releases/latest/download/SHA256SUMS

# Check the download (on macOS: shasum -a 256 --check --ignore-missing SHA256SUMS)
sha256sum --check --ignore-missing SHA256SUMS

tar -xzf "$ARCHIVE"
sudo install allbctl_linux_amd64 /usr/local/bin/allbctl

allbctl version
```

### Windows

```powershell
Invoke-WebRequest -Uri "https://github.com/aallbrig/allbctl/releases/latest/download/allbctl-windows-amd64.zip" -OutFile allbctl.zip
Expand-Archive allbctl.zip -DestinationPath .

# Put it in a directory that is on your PATH, under the name allbctl.exe
New-Item -ItemType Directory -Force "$env:LOCALAPPDATA\Programs\allbctl" | Out-Null
Move-Item allbctl_windows_amd64.exe "$env:LOCALAPPDATA\Programs\allbctl\allbctl.exe"

allbctl version
```

### Verify the provenance

The archives are attested by the release workflow. With the
[GitHub CLI](https://cli.github.com/) you can check that an archive was built
from this repository:

```bash
gh attestation verify allbctl-linux-amd64.tar.gz --repo aallbrig/allbctl
```

## From source

You need the Go version named in `go.mod`, Git, and
[Task](https://taskfile.dev/installation/).

```bash
git clone https://github.com/aallbrig/allbctl.git
cd allbctl

task build       # bin/allbctl, with the version and commit embedded
task install     # or: go install into $GOBIN, with the same information
```

`make build` still works; the Makefile only forwards to Task. To build the
release binaries for every platform, run `task build-all`.

## Verify the installation

```bash
allbctl version
allbctl --help
```

## Shell completion

```bash
allbctl completion bash        # also: zsh, fish, powershell
allbctl completion zsh --help  # how to load it in your shell
```

## Uninstall

Use the package manager you installed with (`brew uninstall allbctl`,
`sudo apt remove allbctl`, `choco uninstall allbctl`), or delete the binary
you copied onto your `PATH`.
