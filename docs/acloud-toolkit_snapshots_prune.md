## acloud-toolkit snapshots prune

Delete CSI snapshots older than a given age

### Synopsis

This command deletes CSI snapshots older than the age given with --older-than, based on their creation timestamp.

By default it runs in dry-run mode, which only shows the snapshots that would be deleted. Use --dry-run=false to actually delete them. This is different from `acloud-toolkit snapshots delete`, which deletes right away unless you pass --dry-run.

The newest snapshot of each source PVC that is ready to use is always kept, whatever its age. The following snapshots are skipped, and don't count as the newest snapshot of a PVC:
- snapshots without a source PVC, such as imported snapshots
- snapshots with an owner reference
- snapshots with an `app.kubernetes.io/managed-by` label
- snapshots that are already being deleted

Whether the underlying snapshot data is removed as well depends on the deletion policy of the VolumeSnapshotClass.

```
acloud-toolkit snapshots prune --older-than <age> [flags]
```

### Examples

```

# Show the snapshots older than 30 days in the current namespace that would be deleted:
acloud-toolkit snapshots prune --older-than 30d

# Show the snapshots older than 30 days in all namespaces that would be deleted:
acloud-toolkit snapshots prune -A --older-than 30d

# Delete the snapshots older than 30 days in all namespaces:
acloud-toolkit snapshots prune -A --older-than 30d --dry-run=false

```

### Options

```
  -A, --all-namespaces[=true|false]   Prune snapshots in all namespaces
      --dry-run[=true|false]          Only show the snapshots that would be deleted. Use --dry-run=false to delete them (default true)
  -h, --help[=true|false]             help for prune
  -n, --namespace string              If present, the namespace scope for this CLI request. Otherwise uses the namespace from the current Kubernetes context
      --older-than string             Prune snapshots older than this age, in days (30d) or as a Go duration (720h). Note that 30m means 30 minutes. (required)
```

### SEE ALSO

* [acloud-toolkit snapshots](acloud-toolkit_snapshots.md)	 - snapshot for working with Kubernetes CSI snapshot

