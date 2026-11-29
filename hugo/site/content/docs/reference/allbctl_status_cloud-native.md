---
title: "allbctl_status_cloud-native"
description: "auto-generated reference"
---

## allbctl status cloud-native

Display cloud CLI information and resources

### Synopsis

Display cloud CLI versions and resource information for AWS, GCP, Azure, and Kubernetes.

This command shows:
- CLI version for each detected cloud provider
- Number of configured profiles/users
- Resource counts by region (when detailed subcommands are used)

Examples:
  allbctl status cloud-native          # Show summary for all detected cloud CLIs
  allbctl status cn                    # Short alias
  allbctl status cloud-native aws      # Show detailed AWS resource info
  allbctl status cn aws --region us-east-1  # AWS resources in specific region

```
allbctl status cloud-native [flags]
```

### Options

```
  -h, --help   help for cloud-native
```

### Options inherited from parent commands

```
      --config string      config file (default is $HOME/.allbctl.yaml)
      --debug              Enable debug telemetry (structured logs, traces, and metrics to stderr)
  -o, --output text|json   Output format: text|json. json prints one JSON document (see 'allbctl schema') (default text)
      --refresh            Ignore the cached update checks (outdated package counts, newest upstream versions) and ask again
```

### SEE ALSO

* [allbctl status](allbctl_status.md)	 - Display system information (like neofetch)
* [allbctl status cloud-native aws](allbctl_status_cloud-native_aws.md)	 - Display detailed AWS resource information
* [allbctl status cloud-native azure](allbctl_status_cloud-native_azure.md)	 - Display detailed Azure resource information
* [allbctl status cloud-native gcp](allbctl_status_cloud-native_gcp.md)	 - Display detailed GCP resource information
* [allbctl status cloud-native kubernetes](allbctl_status_cloud-native_kubernetes.md)	 - Display detailed Kubernetes resource information
