package main

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// referenceRoot is the folder that image paths in the tables start with.
const referenceRoot = "resource_images/"

// tables is the data that decides which images are needed.
type tables struct {
	common    *model.Common
	providers []providerTables
}

type providerTables struct {
	name  string
	icons *icons.Table
	rules *model.Provider
}

func loadTables() (*tables, error) {
	t := &tables{common: rules.Common()}
	for _, name := range rules.Names() {
		i, err := icons.For(name)
		if err != nil {
			return nil, err
		}
		r, err := rules.Lookup(name)
		if err != nil {
			return nil, err
		}
		t.providers = append(t.providers, providerTables{name, i, r})
	}
	return t, nil
}

// uses says what an image is for.
type uses struct {
	// Types are the resource types with this icon.
	Types []string `json:"types,omitempty"`
	// Classes are the container classes with this image in their label, as
	// provider/class.
	Classes []string `json:"classes,omitempty"`
	// GroupLinks are the types drawn as a line between boxes with this icon.
	GroupLinks []string `json:"group_links,omitempty"`
	// Roles are the uses by drawing code itself.
	Roles []string `json:"roles,omitempty"`
}

// needed returns the images that a renderer can load, with their uses.
func (t *tables) needed(renderer []rendererImage) (map[string]*uses, error) {
	out := map[string]*uses{}
	use := func(image string) *uses {
		image = strings.TrimPrefix(image, referenceRoot)
		if out[image] == nil {
			out[image] = &uses{}
		}
		return out[image]
	}
	for _, p := range t.providers {
		for _, i := range p.icons.Icons {
			image, ok := p.icons.IconPath(i.Type)
			if !ok {
				return nil, fmt.Errorf("%s: %s is in the icon table but has no icon path", p.name, i.Type)
			}
			u := use(image)
			u.Types = append(u.Types, i.Type)
		}
		for i := range p.icons.ContainerClasses {
			c := &p.icons.ContainerClasses[i]
			for _, image := range c.Images() {
				u := use(image)
				u.Classes = append(u.Classes, p.name+"/"+c.Class)
			}
		}
		for _, link := range p.rules.Tables.GroupLinks {
			if link.Icon != "" {
				u := use(link.Icon)
				u.GroupLinks = append(u.GroupLinks, link.ResourceType)
			}
		}
	}
	for _, r := range renderer {
		u := use(r.Path)
		u.Roles = append(u.Roles, r.Role)
	}
	for _, u := range out {
		slices.Sort(u.Types)
		slices.Sort(u.Classes)
		slices.Sort(u.GroupLinks)
		slices.Sort(u.Roles)
	}
	return out, nil
}

// shadowed returns the Google Cloud types whose icon is never loaded because
// gcp/unique has a file of the same name, which comes first.
func (p *providerTables) shadowed(images map[string]*uses) []string {
	if p.name != "gcp" {
		return nil
	}
	var out []string
	for _, i := range p.icons.Icons {
		image, _ := p.icons.IconPath(i.Type)
		unique := "gcp/unique/" + path.Base(image)
		if images[unique] != nil && image != referenceRoot+unique {
			out = append(out, i.Type)
		}
	}
	return out
}

// notDrawn returns why a type never appears as an icon in a diagram made from
// Terraform, or an empty string. Such a type still needs its icon: the rules
// that remove it do not run on a graph file.
func (p *providerTables) notDrawn(resourceType string) string {
	t := &p.rules.Tables
	if slices.Contains(t.HideNodes, resourceType) {
		return "hidden"
	}
	for _, link := range t.GroupLinks {
		if link.ResourceType == resourceType {
			return "drawn as a line between boxes"
		}
	}
	for _, c := range t.ConsolidatedNodes {
		if !strings.HasPrefix(resourceType, c.Prefix) {
			continue
		}
		if merged := typeOf(c.ResourceName); merged != resourceType {
			return "merged into " + merged
		}
		return ""
	}
	return ""
}

// withoutIcon returns the types that the rules put in a diagram but that have
// neither an icon nor a container class. rules.Validate checks the same set.
func (t *tables) withoutIcon(p *providerTables) []string {
	r := &p.rules.Tables
	var types []string
	for _, list := range [][]string{
		r.GroupNodes, r.LogicalGroupNodes, r.OuterNodes, r.PermissionSources, r.LoadBalancerComponents,
		r.SimplifiedGatewayTypes, r.SimplifiedInternetGatewayTypes, r.SimplifiedComputeTypes,
		r.SharedServices, r.AlwaysDrawLine,
	} {
		types = append(types, list...)
	}
	for _, s := range r.SimplifiedSummary {
		types = append(append(types, s.Types...), typeOf(s.Box))
	}
	for _, m := range r.MultiInstancePatterns {
		types = append(types, m.ResourceTypes...)
	}
	for _, c := range r.ConsolidatedNodes {
		types = append(types, typeOf(c.ResourceName))
	}
	for _, a := range r.AutoAnnotations {
		for _, link := range a.Link {
			types = append(types, typeOf(link))
		}
	}
	for _, v := range r.NodeVariants {
		types = append(types, v.Type)
		for _, c := range v.Choices {
			types = append(types, c.Type)
		}
	}
	for _, renamed := range t.common.RenamedTypes {
		if slices.ContainsFunc(p.rules.Prefixes(), func(prefix string) bool { return strings.HasPrefix(renamed.Key, prefix) }) {
			types = append(types, renamed.Key)
		}
	}
	for i := range p.rules.Handlers {
		for j := range p.rules.Handlers[i].Transformations {
			if name, ok := p.rules.Handlers[i].Transformations[j].Param("group_name").(model.String); ok {
				types = append(types, typeOf(string(name)))
			}
		}
	}
	if p.name == "aws" {
		for _, pair := range t.common.Tables.AgentCoreTypes {
			types = append(types, pair.Value)
		}
	}
	slices.Sort(types)
	return slices.DeleteFunc(slices.Compact(types), func(resourceType string) bool {
		_, ok := p.icons.IconPath(resourceType)
		return ok || p.icons.Container(resourceType) != nil
	})
}

// typeOf returns the type of an address without a module path.
func typeOf(address string) string {
	resourceType, _, _ := strings.Cut(address, ".")
	return resourceType
}
