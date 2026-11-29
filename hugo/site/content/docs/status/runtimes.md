---
weight: 1
title: "Runtimes"
---

# Status Runtimes

Show detected programming language runtimes and their versions.

## Usage

```bash
allbctl status runtimes
allbctl status runtimes --output json
```

## Output

Shows a comma-separated list of detected languages with versions in parentheses:

```
Python (3.12.3), Node.js (22.11.0 → 24.11.1 (LTS)), Go (1.25.5), Java (21.0.9), Perl (5.38.2)
```

`current → newer` means a newer release is known; `(LTS)` marks long-term
support releases of Node.js and Java. Looking that up needs the network; when
it cannot be reached, only the installed version is shown.

When nothing is found:

```
No runtimes detected
```

## Detected Runtimes

### Programming Languages

Python, Node.js, Go, Java, Ruby, Rust, PHP, Perl, R, Scala, Kotlin, Swift,
Elixir, Erlang, Haskell, Lua, Dart, Zig and C# (.NET).

### Version Managers and Gaming Platforms

The text output lists languages only. `--output json` reports every runtime
allbctl knows, installed or not, each with a `category`:

- `language` — the languages above
- `version-manager` — nvm, pyenv, rbenv, jenv, rustup, sdkman, asdf
- `gaming` — Steam

In the text report, version managers appear on the `Language:` line of the
**Package Managers** section of `allbctl status`.

## Integration

This is the same output shown in the "Runtimes:" line of the main `allbctl status` command.
