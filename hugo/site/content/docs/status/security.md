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
- Detected via `ssh-add -l`, which is only run when `SSH_AUTH_SOCK` names an
  existing socket (on Windows the agent's named pipe is always tried)

### GPG Keys
- Lists the public keys in the user's GnuPG keyring, as `algorithm/key ID - user ID`
- Detected via `gpg --batch --no-tty --no-autostart --no-auto-check-trustdb
  --list-keys --keyid-format SHORT`: gpg can neither prompt nor start
  `gpg-agent`, `keyboxd` or `dirmngr`
- `gpg` is only asked when the GnuPG home directory already holds a public
  keyring (`pubring.kbx`, `pubring.gpg` or `public-keys.d`): without one
  there are no keys, and gpg would create files, which a read-only status
  command must not do
- When the keyring is kept by `keyboxd` (`use-keyboxd`) and that daemon is
  not running, the keys cannot be listed and the block shows the "none" line

### Kernel Keyring
- Count of keys in the user's kernel keyring
- Detected via `keyctl show @u` (Linux only)
- Shows key count only (not key contents)

## Notes

- SSH keys are only shown if `ssh-agent` is running and has keys loaded
- A tool that is not installed, or that fails, contributes nothing: its block
  shows the "none" line
- The tools are asked at the same time and each gets 2 seconds. One that does
  not answer is stopped and its block says so instead of "none", for example
  `gpg: timed out after 2s`. A common cause is a stale lock file left in the
  GnuPG home by a process that no longer exists
  (`~/.gnupg/public-keys.d/pubring.db.lock`)
- Only public key material is ever read; no private key is opened

## Integration

Security information is not part of the `allbctl status` report; run the
subcommand to see it.
