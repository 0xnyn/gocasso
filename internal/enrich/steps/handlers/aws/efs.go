package awshandlers

import (
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handleEFS is aws_handle_efs: mount targets point at file systems, whatever a
// file system pointed at now points at it, and consolidated nodes that pointed
// at a file system point at the first mount target.
//
// Upstream quirk (KW-119): every mount target is linked to every file system.
//
// Upstream quirk (KW-31): the mount target is named without its index and copy number,
// which need not be a node (KW-31).
func handleEFS(st *enrich.State, env enrich.Env) {
	systems := keysContaining(st, "aws_efs_file_system")
	mounts := keysContaining(st, "aws_efs_mount_target")
	for _, mount := range mounts {
		for _, fs := range systems {
			if st.Unrelated(mount, fs, enrich.KW119) {
				continue
			}
			handlers.Links(st, mount).AppendNew(fs)
			for _, link := range sorted(st.Graph.Get(fs).Slice()) {
				if !hasType(link, "aws_efs_mount_target") {
					if !st.Graph.Has(link) {
						st.Graph.SetLinks(link)
					}
					st.Graph.Get(link).Append(fs)
				}
				st.RemoveLink(fs, link)
			}
		}
	}
	if len(mounts) == 0 {
		return
	}
	first := graph.RemoveBracketsAndNumbers(firstPart(mounts[0], "~"))
	for _, node := range sorted(st.Graph.Keys()) {
		if _, ok := handlers.ConsolidatedNode(env, node); !ok {
			continue
		}
		for _, link := range st.Graph.Get(node).Slice() {
			if hasType(link, "aws_efs_file_system") {
				st.RemoveLink(node, link)
				st.Graph.Get(node).Append(first)
			}
		}
	}
}
