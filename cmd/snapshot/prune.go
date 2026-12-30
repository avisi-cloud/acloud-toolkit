package snapshot

import (
	"github.com/spf13/cobra"
	flag "github.com/spf13/pflag"

	"github.com/avisi-cloud/acloud-toolkit/pkg/ame/snapshots"
)

type pruneOptions struct {
	olderThan      string
	namespace      string
	allNamespaces  bool
	includeSkipped bool
	includeNewest  bool
	dryRun         bool
}

func newPruneOptions() *pruneOptions {
	return &pruneOptions{}
}

func AddPruneFlags(flagSet *flag.FlagSet, opts *pruneOptions) {
	flagSet.StringVar(&opts.olderThan, "older-than", "", "Prune snapshots older than this age, in days (30d) or as a Go duration (720h). Note that 30m means 30 minutes. (required)")
	flagSet.StringVarP(&opts.namespace, "namespace", "n", "", "If present, the namespace scope for this CLI request. Otherwise uses the namespace from the current Kubernetes context")
	flagSet.BoolVarP(&opts.allNamespaces, "all-namespaces", "A", false, "Prune snapshots in all namespaces")
	flagSet.BoolVar(&opts.includeSkipped, "include-skipped", false, "Also prune the snapshots that are skipped by default: without a source PVC, with an owner reference or with an app.kubernetes.io/managed-by label")
	flagSet.BoolVar(&opts.includeNewest, "include-newest", false, "Also prune the newest ready snapshot of each source PVC, which is kept by default. This can delete the last usable snapshot of a PVC")
	flagSet.BoolVar(&opts.dryRun, "dry-run", true, "Only show the snapshots that would be deleted. Use --dry-run=false to delete them")
}

// NewPruneCmd returns the Cobra snapshot prune sub command
func NewPruneCmd(runOptions *pruneOptions) *cobra.Command {
	if runOptions == nil {
		runOptions = newPruneOptions()
	}

	cmd := &cobra.Command{
		Use:   "prune --older-than <age>",
		Short: "Delete CSI snapshots older than a given age",
		Long: `This command deletes CSI snapshots older than the age given with --older-than, based on their creation timestamp.

By default it runs in dry-run mode, which only shows the snapshots that would be deleted. Use --dry-run=false to actually delete them. This is different from ` + "`acloud-toolkit snapshots delete`" + `, which deletes right away unless you pass --dry-run.

The newest snapshot of each source PVC that is ready to use is kept, whatever its age. So if a PVC has only one ready snapshot, that snapshot is not deleted, even if it is older than the given age. Use --include-newest to prune these as well, which can delete the last usable snapshot of a PVC. Snapshots that are not ready are deleted once they are older than the given age. A PVC is recognized by its namespace and name: if it was deleted and created again under the same name, the snapshots of the old and the new volume count as snapshots of one PVC.

The following snapshots are skipped by default, and don't count as the newest snapshot of a PVC:
- snapshots without a source PVC, such as imported snapshots
- snapshots with an owner reference
- snapshots with an ` + "`app.kubernetes.io/managed-by`" + ` label

Use --include-skipped to prune these as well. The newest one of them that is ready to use is then also kept for each source PVC, unless you pass --include-newest. Snapshots without a source PVC have no such protection: all of them older than the given age are deleted. Snapshots that are already being deleted are always skipped.

Whether the underlying snapshot data is removed as well depends on the deletion policy of the VolumeSnapshotContent, which normally comes from the VolumeSnapshotClass. Snapshots imported with ` + "`acloud-toolkit snapshots import`" + ` keep their data.`,
		Example: `
# Show the snapshots older than 30 days in the current namespace that would be deleted:
acloud-toolkit snapshots prune --older-than 30d

# Show the snapshots older than 30 days in all namespaces that would be deleted:
acloud-toolkit snapshots prune -A --older-than 30d

# Delete the snapshots older than 30 days in all namespaces:
acloud-toolkit snapshots prune -A --older-than 30d --dry-run=false

# Show what would be deleted when the snapshots that are skipped by default are included:
acloud-toolkit snapshots prune -A --older-than 30d --include-skipped

# Show what would be deleted when the newest snapshot of each PVC is included:
acloud-toolkit snapshots prune -A --older-than 30d --include-newest
`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The usage text would only hide which snapshots failed.
			cmd.SilenceUsage = true
			return snapshots.Prune(cmd.Context(), snapshots.PruneOpts{
				OlderThan:      runOptions.olderThan,
				Namespace:      runOptions.namespace,
				AllNamespaces:  runOptions.allNamespaces,
				IncludeSkipped: runOptions.includeSkipped,
				IncludeNewest:  runOptions.includeNewest,
				DryRun:         runOptions.dryRun,
			})
		},
	}

	AddPruneFlags(cmd.Flags(), runOptions)
	_ = cmd.MarkFlagRequired("older-than")
	cmd.MarkFlagsMutuallyExclusive("namespace", "all-namespaces")

	return cmd
}
