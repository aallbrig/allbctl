---
title: "allbctl_status_cloud-native_azure"
description: "auto-generated reference"
---

## allbctl status cloud-native azure

Display the local Azure CLI configuration

### Synopsis

Display what the Azure CLI (az) on this machine is set up to use:
- CLI version
- Configuration directory
- Default subscription, and how many there are
- Subscription ID, tenant ID and signed-in account (masked), cloud and state

Only local configuration is read: no API or cluster is contacted, no
credential store is opened, and account, project, subscription and tenant
identifiers are shown masked. To see whether the CLI can actually reach its
service, use 'allbctl status cloud-native'.

This view has no JSON document yet, so --output json is a usage error.

```
allbctl status cloud-native azure [flags]
```

### Options

```
  -h, --help   help for azure
```

### Options inherited from parent commands

```
      --config string      config file (default is $HOME/.allbctl.yaml)
      --debug              Enable debug telemetry (structured logs, traces, and metrics to stderr)
  -o, --output text|json   Output format: text|json. json prints one JSON document (see 'allbctl schema') (default text)
      --refresh            Ignore every cached answer (tool versions, package counts, update checks, CI status, cloud connectivity) and ask again
```

### SEE ALSO

* [allbctl status cloud-native](allbctl_status_cloud-native.md)	 - Display cloud CLI information and resources
