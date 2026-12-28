package refjson

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The parts of a dump file. A "derived" section repeats what the Go side
// computes instead of storing.
const (
	rulesKey   = "rules"
	iconsKey   = "icons"
	derivedKey = "derived"
)

// EncodeProvider writes <provider>.json from the Go tables.
func EncodeProvider(p *model.Provider, t *icons.Table) (*Node, error) {
	rules, err := encodeSection(p)
	if err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	special, err := encodeSlice(reflect.ValueOf(p.SpecialResources()), options{dict: true})
	if err != nil {
		return nil, err
	}
	rules.Members = append(rules.Members, derived("SPECIAL_RESOURCES", special))

	table, err := encodeSection(t)
	if err != nil {
		return nil, fmt.Errorf("icons: %w", err)
	}
	files := &Node{Kind: Object}
	for _, s := range t.SharedIcons() {
		files.Members = append(files.Members, Member{s.Key, stringNode(s.Shape)})
	}
	// dumpconfig.py writes it after the container types
	table.Members = insertAfter(table.Members, "container_types", derived("shared_icon_files", files))
	return document(rules, table), nil
}

// DecodeProvider reads <provider>.json. It does not look at the derived
// sections; comparing EncodeProvider's result with the file does.
func DecodeProvider(n *Node) (*model.Provider, *icons.Table, error) {
	p, t := &model.Provider{}, &icons.Table{}
	if err := decodeDocument(n, p, t); err != nil {
		return nil, nil, err
	}
	t.Provider = p.Name
	return p, t, nil
}

// EncodeCommon writes common.json from the Go tables.
func EncodeCommon(c *model.Common, d *icons.Defaults) (*Node, error) {
	rules, err := encodeSection(c)
	if err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	styles, err := encodeSection(d)
	if err != nil {
		return nil, fmt.Errorf("icons: %w", err)
	}
	return document(rules, styles), nil
}

// DecodeCommon reads common.json.
func DecodeCommon(n *Node) (*model.Common, *icons.Defaults, error) {
	c, d := &model.Common{}, &icons.Defaults{}
	if err := decodeDocument(n, c, d); err != nil {
		return nil, nil, err
	}
	return c, d, nil
}

func encodeSection(section any) (*Node, error) {
	return encodeStruct(reflect.ValueOf(section).Elem(), options{}, "")
}

func document(rules, table *Node) *Node {
	return &Node{Kind: Object, Members: []Member{{rulesKey, rules}, {iconsKey, table}}}
}

func derived(name string, value *Node) Member {
	return Member{derivedKey, &Node{Kind: Object, Members: []Member{{name, value}}}}
}

func insertAfter(members []Member, key string, added Member) []Member {
	var out []Member
	for _, m := range members {
		out = append(out, m)
		if m.Key == key {
			out = append(out, added)
		}
	}
	return out
}

func decodeDocument(n *Node, rules, table any) error {
	if n.Kind != Object || len(n.Members) != 2 {
		return errors.New("want an object with rules and icons")
	}
	for key, target := range map[string]any{rulesKey: rules, iconsKey: table} {
		section := n.Get(key)
		if section == nil {
			return fmt.Errorf("%s is missing", key)
		}
		stored := &Node{Kind: section.Kind}
		for _, m := range section.Members {
			if m.Key != derivedKey {
				stored.Members = append(stored.Members, m)
			}
		}
		if err := decodeStruct(stored, reflect.ValueOf(target).Elem(), ""); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	return nil
}
