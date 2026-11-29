---
weight: 9
title: "Security"
---

# Status Security

Display information about SSH keys, GPG keys, and the kernel keyring.

## Usage

```bash
allbctl status security
allbctl status security --output json
```

## Output

```
Security/Authentication Status:

  SSH Keys (loaded in agent):
    - 4096 SHA256:ngrORQUuSsaB... dev@dev-laptop (RSA)
    - 256 SHA256:l3jOmOEHWpGV... /home/dev/.ssh/id_ed25519 (ED25519)

  GPG Keys:
    - rsa4096/ABC12345 - Dev Eloper <dev@example.test>

  Kernel Keyring:
    3 keys in user keyring
```

Nothing loaded (Linux):
```
Security/Authentication Status:

  SSH Keys (loaded in agent):
    No keys loaded

  GPG Keys:
    No GPG keys found

  Kernel Keyring:
    No keys in user keyring
```

On macOS and Windows there is no kernel keyring, so that block is left out.

## Information Displayed

### SSH Keys
- Lists SSH keys currently loaded in `ssh-agent`
- Shows key size (bits), a shortened fingerprint, the comment and the algorithm;
  the full fingerprint is never printed
- Detected via `ssh-add -l`

### GPG Keys
- Lists the public keys in the user's GnuPG keyring, as `algorithm/key ID - user ID`
- Detected via `gpg --list-keys --keyid-format SHORT`
- `gpg` is only asked when a GnuPG home directory already exists: running it
  for the first time would create one and start a background daemon, which a
  read-only status command must not do

### Kernel Keyring
- Count of keys in the user's kernel keyring
- Detected via `keyctl show @u` (Linux only)
- Shows key count only (not key contents)

## Notes

- SSH keys are only shown if `ssh-agent` is running and has keys loaded
- A tool that is not installed, or that fails, contributes nothing: its block
  shows the "none" line
- Only public key material is ever read; no private key is opened

## Integration

Security information is not part of the `allbctl status` report; run the
subcommand to see it.
