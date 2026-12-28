package awshandlers

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// blocks calls visit for each block of the parsed source: a dict of files, each
// a list of dicts.
func blocks(files *graph.Dict, visit func(block *graph.Dict)) {
	for file, v := range files.All() {
		list, ok := v.(*graph.List)
		if !ok {
			handlers.Raise("the blocks of %s are not a list", file)
		}
		for _, item := range list.Items {
			block, ok := item.(*graph.Dict)
			if !ok {
				handlers.Raise("a block of %s is not a map", file)
			}
			visit(block)
		}
	}
}

// resources calls visit for each resource of a type in the parsed source.
func resources(files *graph.Dict, resourceType string, visit func(name string, config graph.Value)) {
	blocks(files, func(block *graph.Dict) {
		v := block.Get(resourceType)
		if !graph.Truthy(v) {
			return
		}
		named, ok := v.(*graph.Dict)
		if !ok {
			handlers.Raise("the resources of type %s are not a map", resourceType)
		}
		for name, config := range named.All() {
			visit(name, config)
		}
	})
}

// providerRegions is _aws_provider_regions: the region of each provider alias,
// and that of the first provider without one. Regions that are expressions are
// left out.
func providerRegions(st *enrich.State) (aliases map[string]string, fallback string) {
	aliases = map[string]string{}
	blocks(st.Providers, func(block *graph.Dict) {
		config := block.GetDict(provider)
		region, ok := config.GetStr("region")
		if !ok || region == "" || strings.Contains(region, "${") {
			return
		}
		alias := config.Get("alias")
		if !graph.Truthy(alias) {
			if fallback == "" {
				fallback = region
			}
		} else if name, ok := asKey(alias); ok { // another is never referred to
			aliases[name] = region
		}
	})
	return aliases, fallback
}

// aliasOf returns the alias in a provider argument such as "${aws.west}".
func aliasOf(reference string) string {
	_, alias, _ := strings.Cut(strings.NewReplacer("${", "", "}", "").Replace(reference), ".")
	return alias
}

// regionBox adds the box of a region if it is missing and returns its name.
func regionBox(st *enrich.State, region string, setMeta func(node string, meta *graph.Dict)) string {
	node := "tv_aws_region." + region
	if !st.Graph.Has(node) {
		st.Graph.SetLinks(node)
		meta := &graph.Dict{}
		meta.Set("region", graph.Str(region))
		setMeta(node, meta)
	}
	return node
}

// nodesOfBlock returns the nodes of a resource block. In a module its name is the
// whole address, without the keys of modules.
func nodesOfBlock(st *enrich.State, kind, name string) []string {
	if !strings.HasPrefix(name, "module.") {
		name = kind + "." + name
	}
	var nodes []string
	for node := range st.Graph.All() {
		if graph.TypeOf(node) == kind && graph.RemoveBracketsAndNumbers(firstPart(node, "~")) == name {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

// moduleRegion returns the region of the default provider of the module that a
// node is in: that of the alias that the call passes on as aws, or the
// caller's.
func moduleRegion(st *enrich.State, node string, aliases map[string]string, fallback string) string {
	a, err := graph.ParseAddress(node)
	if err != nil {
		return fallback
	}
	region := fallback
	for _, step := range a.Module {
		blocks(st.Modules, func(block *graph.Dict) {
			passed := block.GetDict(step.Name).Get("providers")
			if d, ok := passed.(*graph.Dict); ok {
				if ref := d.Get(provider); graph.Truthy(ref) {
					region = aliases[aliasOf(graph.PyStr(ref))]
				}
			}
		})
	}
	return region
}

// handleVPCRegionGrouping is aws_handle_vpc_region_grouping: if VPCs are made in
// more than one region, each goes in a box for its region.
//
// Upstream quirk (KW-131): VPCs in modules are left out, as their names in the source do
// not match the graph's.
func handleVPCRegionGrouping(st *enrich.State, _ enrich.Env) {
	aliases, fallback := providerRegions(st)
	regions, distinct := &graph.Map[string]{}, map[string]bool{}
	resources(st.Resources, "aws_vpc", func(name string, config graph.Value) {
		region := fallback
		if d, ok := config.(*graph.Dict); ok {
			if ref := d.Get("provider"); graph.Truthy(ref) {
				region = aliases[aliasOf(graph.PyStr(ref))]
			}
		}
		if st.Corrects(enrich.KW131) {
			for _, node := range nodesOfBlock(st, "aws_vpc", name) {
				own := region
				if d, _ := config.(*graph.Dict); !graph.Truthy(d.Get("provider")) {
					own = moduleRegion(st, node, aliases, fallback)
				}
				if own == "" {
					continue
				}
				if node != "aws_vpc."+name || own != region {
					st.MarkCorrected(enrich.KW131)
				}
				regions.Set(node, own)
			}
			return
		}
		if node := "aws_vpc." + name; region != "" && st.Graph.Has(node) {
			regions.Set(node, region)
		}
	})
	for _, region := range regions.All() {
		distinct[region] = true
	}
	if len(distinct) < 2 {
		return
	}
	for vpc, region := range regions.All() {
		box := regionBox(st, region, func(node string, meta *graph.Dict) {
			if !st.Meta.Has(node) {
				handlers.SetMeta(st, node, meta)
			}
		})
		st.Graph.Get(box).AppendNew(vpc)
	}
}

// handleS3CrossRegionGrouping is aws_handle_s3_cross_region_grouping: if buckets
// with a provider alias are in more than one region, each goes in a box for its
// region with its versioning, and replication links source to destination.
//
// Upstream quirk (KW-131): a bucket without a provider argument counts for nothing, even
// if the default provider has a region.
func handleS3CrossRegionGrouping(st *enrich.State, _ enrich.Env) {
	aliases, fallback := providerRegions(st)
	if len(aliases) == 0 {
		return
	}
	buckets := &graph.Map[string]{}
	distinct := graph.NewNames() // the original's order is that of a set
	resources(st.Resources, "aws_s3_bucket", func(name string, config graph.Value) {
		d, _ := config.(*graph.Dict)
		ref := d.Get("provider")
		if st.Corrects(enrich.KW131) && (!graph.Truthy(ref) || strings.HasPrefix(name, "module.")) {
			for _, node := range nodesOfBlock(st, "aws_s3_bucket", name) {
				region := aliases[aliasOf(graph.PyStr(ref))]
				if !graph.Truthy(ref) {
					region = moduleRegion(st, node, aliases, fallback)
				}
				if region != "" {
					buckets.Set(node, region)
					st.MarkCorrected(enrich.KW131)
				}
			}
			return
		}
		if !graph.Truthy(ref) {
			return
		}
		text, ok := ref.(graph.Str)
		if !ok {
			handlers.Raise("the provider of bucket %s is not a text", name)
		}
		if region := aliases[aliasOf(string(text))]; region != "" {
			buckets.Set("aws_s3_bucket."+name, region)
		}
	})
	for _, region := range buckets.All() {
		distinct.AppendNew(region)
	}
	if distinct.Len() < 2 {
		return
	}
	for _, region := range distinct.All() {
		regionBox(st, region, func(node string, meta *graph.Dict) { handlers.SetMeta(st, node, meta) })
	}
	for bucket, region := range buckets.All() {
		versioning := strings.ReplaceAll(bucket, "aws_s3_bucket.", "aws_s3_bucket_versioning.")
		for _, node := range []string{bucket, versioning} {
			if st.Graph.Has(node) {
				st.Graph.Get("tv_aws_region." + region).AppendNew(node)
			}
		}
	}
	resources(st.Resources, "aws_s3_bucket_replication_configuration", func(name string, config graph.Value) {
		d, ok := config.(*graph.Dict)
		if !ok {
			return
		}
		source := bucketReference(name, d, ".id", st.Corrects(enrich.KW131))
		destination := ""
		if rules := d.Get("rule"); graph.Truthy(rules) {
			list, ok := rules.(*graph.List)
			if !ok {
				if _, isText := rules.(graph.Str); isText {
					return // its first item is a character, so there is no destination
				}
				handlers.Raise("the rules of replication %s are not a list", name)
			}
			rule, _ := list.Items[0].(*graph.Dict)
			if targets := rule.GetList("destination"); targets != nil && len(targets.Items) > 0 {
				if target, ok := targets.Items[0].(*graph.Dict); ok {
					destination = bucketReference(name, target, ".arn", st.Corrects(enrich.KW131))
				}
			}
		}
		if source != "" && destination != "" && st.Graph.Has(source) {
			st.Graph.Get(source).AppendNew(destination)
		}
	})
}

// bucketReference reads a "bucket" argument such as "${aws_s3_bucket.a.id}": the
// expression without its attribute, or "" if it is not one.
//
// Upstream quirk (KW-131): a reference without an attribute to a bucket whose name starts
// like one, such as "${aws_s3_bucket.id_store}", loses the name.
func bucketReference(where string, config *graph.Dict, attribute string, exact bool) string {
	v, ok := config.Lookup("bucket")
	if !ok {
		return ""
	}
	text, isText := v.(graph.Str)
	if !isText {
		switch v.(type) {
		case *graph.List, *graph.Dict, *graph.Set:
			return ""
		}
		handlers.Raise("the bucket of replication %s is not a text", where)
	}
	ref := string(text)
	if exact {
		for _, r := range graph.References(ref) {
			if r.Type == "aws_s3_bucket" {
				return r.String()
			}
		}
		return ""
	}
	if !strings.Contains(ref, "${") || !strings.Contains(ref, "}") {
		return ""
	}
	ref = strings.NewReplacer("${", "", "}", "").Replace(ref)
	if strings.Contains(ref, attribute) || strings.Contains(ref, ".bucket") {
		if i := strings.LastIndex(ref, "."); i >= 0 {
			ref = ref[:i]
		}
	}
	return ref
}
