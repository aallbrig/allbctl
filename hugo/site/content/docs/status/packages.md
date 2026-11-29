---
weight: 3
title: "Packages"
---

# Status Packages

Show package counts from all detected package managers on the system.

## Usage

```bash
# Summary mode (default)
allbctl status list-packages

# Detailed mode (show all packages)
allbctl status list-packages --detail
allbctl status list-packages -d

# Show packages from specific manager
allbctl status list-packages apt
allbctl status list-packages npm
allbctl status list-packages flatpak
```

## Output

### Summary Mode
Shows package counts from all detected package managers. A manager with
nothing installed is left out:

```
dpkg:           2109 packages
apt:            1968 packages
flatpak:        2 packages
npm:            6 packages
pip:            107 packages
pipx:           1 packages
ollama:         3 models
vagrant:        1 VMs
vboxmanage:     1 VMs

Use --detail flag to see the full list of all installed packages.
Or specify a package manager: allbctl status list-packages <manager>
```

These are the counts of the "Packages:" section of `allbctl status`, without
its `(N want updates)` hints: checking for updates asks every package manager
(some of them over the network) and is the slow part, so this command leaves
it out. `allbctl status` and `allbctl status list-packages --output json`
(the `updatesAvailable` field) report them.

### Detailed Mode
Shows full list of all installed packages from all managers:

```bash
allbctl status list-packages --detail
```

Outputs complete package lists from each detected manager.

### Specific Manager
Shows packages from one package manager with the command to reproduce:

```bash
allbctl status list-packages apt
```

```
Packages installed via apt:
package1
package2
...

Command: apt-mark showmanual
```

With `--detail`, the five most recently installed packages follow, where the
manager can tell:

```bash
allbctl status list-packages npm --detail
```

```
Packages installed via npm:
/home/dev/.nvm/versions/node/v22.11.0/lib
├── corepack@0.29.4
└── npm@10.9.0

Command: npm list -g --depth=0

Last 5 installed packages:
  Nov 10 19:19 - corepack
  Nov 10 19:19 - npm

Command: ls -lt $(npm root -g) 2>/dev/null | grep '^d' | head -5
```

A name allbctl does not know is a usage error (exit code 2). A manager it
knows that is not installed on this machine is a failure (exit code 1):

```
Error: package manager "apt" not found on this system
```

## Supported Package Managers

### System Package Managers
- **dpkg** - Debian package database (all .deb packages)
- **apt** - Advanced Package Tool (explicitly installed)
- **rpm** - Red Hat Package Manager
- **dnf** - Dandified YUM (Fedora)
- **yum** - Yellowdog Updater Modified (RHEL/CentOS)
- **pacman** - Arch Linux package manager
- **snap** - Ubuntu snap packages
- **flatpak** - Flatpak packages
- **brew** - Homebrew (macOS/Linux)
- **choco** - Chocolatey (Windows)
- **winget** - Windows Package Manager
- **scoop** - Scoop (Windows)

### Programming Package Managers
- **npm** - Node.js packages (global only)
- **pip** - Python packages (global only)
- **pipx** - Python applications
- **gem** - Ruby gems (global only)
- **cargo** - Rust crates (global only)
- **go** - Go modules (global only)

### Special Managers
- **ollama** - Ollama AI models
- **vagrant** - Vagrant virtual machines
- **vboxmanage** - VirtualBox virtual machines

## Package Counting

- **System managers** (apt, dnf, etc.): Only explicitly installed packages, not dependencies
- **Programming managers** (npm, pip, etc.): Only globally installed packages
- **Special managers**: Ollama shows models, Vagrant/VirtualBox show VMs

## Integration

The package counts are shown in the "Packages:" section of the main
`allbctl status` command, there with the number of pending updates:

```
Packages:
  apt:            1968 packages (34 want updates)
  npm:            6 packages (2 want updates)
  pip:            107 packages
```
