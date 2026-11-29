---
title: "allbctl_status_cloud-native_kubernetes"
description: "auto-generated reference"
---

## allbctl status cloud-native kubernetes

Display the local kubectl configuration

### Synopsis

Display what kubectl on this machine is set up to use:
- kubectl and bundled kustomize versions
- Where the kubeconfig is read from
- Current context with its cluster and namespace (generated names that embed
  an account or project ID are masked)
- Number of contexts and clusters

Only local configuration is read: no API or cluster is contacted, no
credential store is opened, and account, project, subscription and tenant
identifiers are shown masked. To see whether the CLI can actually reach its
service, use 'allbctl status cloud-native'.

This view has no JSON document yet, so --output json is a usage error.

```
allbctl status cloud-native kubernetes [flags]
```

### Options

```
  -h, --help   help for kubernetes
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
