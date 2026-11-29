---
title: "allbctl_status_cloud-native_aws"
description: "auto-generated reference"
---

## allbctl status cloud-native aws

Display detailed AWS resource information

### Synopsis

Display detailed AWS resource information including:
- CLI version
- Configured profiles
- Resource counts by type and region (only regions with resources are shown)
- Uses AWS Resource Groups Tagging API to discover all resources

Examples:
  allbctl status cloud-native aws                           # All profiles, all regions with resources
  allbctl status cloud-native aws --region us-east-1        # All profiles, specific region
  allbctl status cloud-native aws --profile production      # Specific profile, all regions
  allbctl status cloud-native aws --profile prod --region us-east-1  # Specific profile and region

```
allbctl status cloud-native aws [flags]
```

### Options

```
  -h, --help             help for aws
      --profile string   Specific AWS profile to query
      --region string    Specific AWS region to query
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
