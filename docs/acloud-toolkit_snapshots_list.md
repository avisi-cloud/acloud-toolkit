## acloud-toolkit snapshots list

List all available CSI snapshots within the current namespace

### Synopsis

This command lists all available CSI snapshots within the current namespace. CSI snapshots are used to capture a point-in-time copy of a Kubernetes PVC, allowing you to preserve the data stored in the PVC for backup, disaster recovery, or other purposes.

By default, this command lists all snapshots in the current namespace. You can also specify a different namespace if needed.

The Batch column shows the batch id of snapshots created with `acloud-toolkit snapshot create`. Use --batch-id to only list the snapshots of one batch.

Use -o wide to also show the handle of each snapshot at the storage provider. This is slower, because it takes an extra API request per snapshot.

```
acloud-toolkit snapshots list [flags]
```

### Examples

```

# List all available CSI snapshots within the current namespace:
acloud-toolkit snapshot list

# List all available CSI snapshots within the "my-namespace" namespace:
acloud-toolkit snapshot list --namespace=my-namespace

# List all available CSI snapshots within all namespaces:
acloud-toolkit snapshot list -A

# List the snapshots created by a single "snapshot create" run, in all namespaces:
acloud-toolkit snapshot list -A --batch-id=20261106-142501-x7k2p

# Also show the snapshot handles:
acloud-toolkit snapshot list -o wide
		
```

### Options

```
  -A, --all-namespaces[=true|false]   return results for all namespaces
      --batch-id string               Only list snapshots of this batch (created by a single snapshot create run)
  -S, --handles[=true|false]          show snapshot content handle, same as -o wide
  -h, --help[=true|false]             help for list
  -n, --namespace string              If present, the namespace scope for this CLI request. Otherwise uses the namespace from the current Kubernetes context
  -o, --output string                 Output format. Use wide to also show the snapshot handles, which takes an extra API request per snapshot
```

### SEE ALSO

* [acloud-toolkit snapshots](acloud-toolkit_snapshots.md)	 - snapshot for working with Kubernetes CSI snapshot

