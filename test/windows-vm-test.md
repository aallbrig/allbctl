# Windows VM Testing Guide

How to smoke-test allbctl on a Windows 10 VM with Vagrant. The automated
test matrix in CI already runs the unit and acceptance tests on
`windows-latest`; the VM is for trying the real binary on a clean Windows
machine, in particular `bootstrap`.

## Prerequisites

1. [VirtualBox](https://www.virtualbox.org/wiki/Downloads)
2. [Vagrant](https://developer.hashicorp.com/vagrant/install)
3. [Task](https://taskfile.dev/installation/)

## Run the smoke tests

```bash
task vagrant-test-windows
```

This cross-compiles every release binary (`task build-all`, which produces
`allbctl_windows_amd64.exe` in the project root), boots the `windows10` VM
defined in the `Vagrantfile`, and runs
`scripts/vagrant-windows-smoke-test.ps1` in it.

The first `vagrant up` downloads the Windows 10 box (about 10 GB) and runs
`scripts/vagrant-windows-setup.ps1`, which:

- copies the binary from the synced project folder to
  `C:\allbctl-test\allbctl.exe` and adds that directory to the machine `PATH`
- creates an empty git repository under `C:\Users\vagrant\src` so that
  `status projects` has something to list

The smoke test only runs read-only commands and checks each against the
[exit-code contract](../README.md#exit-codes): the exit code must be one the
contract allows for that command, and the output must be on the right
stream.

| Commands | Must exit | Must print on |
|---|---|---|
| `version`, `--help`, `schema`, `status` and every `status` subcommand | 0 | stdout |
| `version`, `status`, `status ports` with `--output json` | 0 | stdout, one JSON document of the right `kind` |
| `bootstrap status` (text and `--output json`) | 0 or 1 | stdout |
| an unknown command, an unknown flag, `--output yaml` | 2 | stderr only |

`bootstrap status` is a check: it exits 1 until the machine is fully
configured, which a VM where `bootstrap install` (below) has not been run is
not. Both answers pass; any other exit code, or an empty report, fails.

Every test is expected to pass; the script exits 1 if any does not.

## Trying bootstrap by hand

The VM is headless by default. Open a PowerShell session in it:

```bash
vagrant powershell windows10
```

```powershell
cd C:\allbctl-test

# What is missing (exits 1 while anything is)
.\allbctl.exe bootstrap status

# Apply the baseline; add --register-ssh-keys to also generate an SSH key
# and register it with GitHub (needs `gh auth login` first)
.\allbctl.exe bootstrap install

# Check again
.\allbctl.exe bootstrap status
```

What to expect is documented with the commands themselves:
[bootstrap status](../hugo/site/content/docs/bootstrap/status.md) and
[bootstrap install](../hugo/site/content/docs/bootstrap/install.md). On
Windows the tools are installed with winget, then choco, then scoop, and the
dotfiles install script needs Git Bash or WSL.

`bootstrap reset` removes what the baseline created; only run it inside the
VM.

## After changing code

```bash
task build-all
vagrant winrm windows10 -s powershell -c \
  "Copy-Item 'C:\vagrant\allbctl_windows_amd64.exe' 'C:\allbctl-test\allbctl.exe' -Force"
vagrant provision windows10 --provision-with smoke-test
```

## VM management

```bash
vagrant status                      # state of the VMs
vagrant reload windows10 --provision  # reboot and re-run the setup script
vagrant halt windows10              # shut down
vagrant destroy windows10 -f        # delete the VM
```

## Troubleshooting

- **`MISSING: C:\vagrant\allbctl_windows_amd64.exe`**: run `task build-all`
  on the host before `vagrant up`.
- **The box download is slow**: it is about 10 GB and only happens once.
- **The VM does not start**: check that VirtualBox is installed and that
  virtualization is enabled in the firmware settings.
- **winget fails**: a fresh Windows image may need updates before winget
  works; allbctl already passes `--accept-source-agreements`.
