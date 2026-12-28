package refjson

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/rules/model"
)

// options is a parsed ref tag.
type options struct {
	name                                                    string
	optional, null, dict, onekey, tuple, set, sorted, plain bool
}

func parseTag(f reflect.StructField) (options, error) {
	tag, ok := f.Tag.Lookup("ref")
	if !ok {
		return options{}, fmt.Errorf("field %s has no ref tag", f.Name)
	}
	parts := strings.Split(tag, ",")
	o := options{name: parts[0]}
	for _, p := range parts[1:] {
		switch p {
		case "optional":
			o.optional = true
		case "null":
			o.null = true
		case "dict":
			o.dict = true
		case "onekey":
			o.onekey = true
		case "tuple":
			o.tuple = true
		case "set":
			o.set = true
		case "sorted":
			o.sorted = true
		case "plain":
			o.plain = true
		default:
			return o, fmt.Errorf("field %s: unknown option %q", f.Name, p)
		}
	}
	return o, nil
}

// isValue reports whether a type is the interface model.Value.
func isValue(t reflect.Type) bool { return t == reflect.TypeFor[model.Value]() }

// Field describes one JSON key of a table struct.
type Field struct {
	// Name is the Go field, Key the JSON key.
	Name, Key string
	// Shape says in words how the JSON value is built.
	Shape string
}

// Fields lists the JSON keys of a struct in the order of its fields. For
// model.Tables, provider selects the constant prefix.
func Fields(t reflect.Type, provider string) ([]Field, error) {
	prefix := ""
	if provider != "" {
		prefix = constantPrefix(provider)
	}
	var out []Field
	for i := range t.NumField() {
		f := t.Field(i)
		o, err := parseTag(f)
		if err != nil {
			return nil, err
		}
		if o.name != "-" {
			out = append(out, Field{f.Name, constant(o, prefix), shape(f.Type, o)})
		}
	}
	return out, nil
}

func shape(t reflect.Type, o options) string {
	switch {
	case o.set:
		return "set"
	case o.dict:
		return "dictionary"
	case o.onekey:
		return "list of one-key dictionaries"
	case t == reflect.TypeFor[[]model.DrawStage]():
		return "list of lists"
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Struct:
		return "list of records"
	case t.Kind() == reflect.Slice:
		return "list"
	case t.Kind() == reflect.Int:
		return "number"
	}
	return "text"
}

// ---------------------------------------------------------------- encoding

// encode turns a Go value into a Node. prefix is the constant prefix, used in
// model.Tables only.
func encode(v reflect.Value, o options, prefix string) (*Node, error) {
	if variant, ok := v.Interface().(model.NodeVariant); ok {
		return encodeVariant(variant)
	}
	if isValue(v.Type()) {
		return encodeValue(v.Interface())
	}
	switch v.Kind() { //nolint:exhaustive // the default case rejects the kinds that no table uses
	case reflect.String:
		if o.null && v.Len() == 0 {
			return &Node{Kind: Null}, nil
		}
		return stringNode(v.String()), nil
	case reflect.Bool:
		return boolNode(v.Bool()), nil
	case reflect.Int:
		return &Node{Kind: Number, Text: strconv.FormatInt(v.Int(), 10)}, nil
	case reflect.Float64:
		return &Node{Kind: Number, Text: pythonFloat(v.Float())}, nil
	case reflect.Pointer:
		if v.IsNil() {
			return &Node{Kind: Null}, nil
		}
		return encode(v.Elem(), o, "")
	case reflect.Struct:
		return encodeStruct(v, o, prefix)
	case reflect.Slice:
		return encodeSlice(v, o)
	default:
		return nil, fmt.Errorf("cannot encode a %s", v.Type())
	}
}

func encodeSlice(v reflect.Value, o options) (*Node, error) {
	if v.IsNil() {
		return nil, errors.New("nil slice in a field that is not optional")
	}
	out := &Node{Kind: Array}
	if o.dict {
		out.Kind = Object
	}
	for i := range v.Len() {
		if !o.dict && !o.onekey {
			item, err := encode(v.Index(i), options{}, "")
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out.Items = append(out.Items, item)
			continue
		}
		member, err := encodeEntry(v.Index(i), o)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		if o.dict {
			out.Members = append(out.Members, member)
		} else {
			out.Items = append(out.Items, &Node{Kind: Object, Members: []Member{member}})
		}
	}
	if o.set {
		return &Node{Kind: Object, Members: []Member{{"$set", out}}}, nil
	}
	return out, nil
}

// encodeEntry turns a dictionary entry into a key and its value.
func encodeEntry(v reflect.Value, o options) (Member, error) {
	if variant, ok := v.Interface().(model.NodeVariant); ok {
		value, err := encodeVariant(variant)
		return Member{variant.Type, value}, err
	}
	var m Member
	for i := range v.NumField() {
		fo, err := parseTag(v.Type().Field(i))
		if err != nil {
			return m, err
		}
		switch fo.name {
		case "@key":
			m.Key = v.Field(i).String()
		case "@value":
			if m.Value, err = encode(v.Field(i), fo, ""); err != nil {
				return m, fmt.Errorf("%s: %w", m.Key, err)
			}
		}
	}
	if m.Value != nil {
		return m, nil
	}
	object, err := encodeStruct(v, options{}, "")
	if err != nil {
		return m, fmt.Errorf("%s: %w", m.Key, err)
	}
	m.Value = object
	if o.tuple {
		m.Value = &Node{Kind: Array}
		for _, member := range object.Members {
			m.Value.Items = append(m.Value.Items, member.Value)
		}
	}
	return m, nil
}

func encodeStruct(v reflect.Value, o options, prefix string) (*Node, error) {
	out := &Node{Kind: Object}
	for i := range v.NumField() {
		field := v.Type().Field(i)
		fo, err := parseTag(field)
		if err != nil {
			return nil, err
		}
		if fo.name == "@key" || fo.name == "-" || (fo.optional && v.Field(i).IsZero()) {
			continue
		}
		var value *Node
		if stages, ok := v.Field(i).Interface().([]model.DrawStage); ok {
			value, err = encodeDrawOrder(stages, v)
		} else {
			inner := ""
			if name := v.FieldByName("Name"); field.Type == reflect.TypeFor[model.Tables]() {
				inner = constantPrefix(name.String())
			}
			value, err = encode(v.Field(i), fo, inner)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", field.Name, err)
		}
		out.Members = append(out.Members, Member{constant(fo, prefix), value})
	}
	if o.sorted {
		sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].Key < out.Members[j].Key })
	}
	return out, nil
}

func constantPrefix(provider string) string { return strings.ToUpper(provider) + "_" }

func constant(o options, prefix string) string {
	if o.plain {
		return o.name
	}
	return prefix + o.name
}

// encodeVariant writes either form of a NODE_VARIANTS entry.
func encodeVariant(v model.NodeVariant) (*Node, error) {
	choices, err := encodeSlice(reflect.ValueOf(v.Choices), options{dict: true})
	if err != nil || v.Attribute == "" {
		return choices, err
	}
	out := &Node{Kind: Object, Members: []Member{{"attribute", stringNode(v.Attribute)}}}
	if v.Default != "" {
		out.Members = append(out.Members, Member{"default", stringNode(v.Default)})
	}
	out.Members = append(out.Members, Member{"values", choices})
	return out, nil
}

// encodeDrawOrder expands each stage to the content of the table it names.
func encodeDrawOrder(stages []model.DrawStage, tables reflect.Value) (*Node, error) {
	out := &Node{Kind: Array}
	for _, stage := range stages {
		if stage == model.DrawEverythingElse {
			out.Items = append(out.Items, everythingElse())
			continue
		}
		node, err := encodeTable(string(stage), tables)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, node)
	}
	return out, nil
}

func everythingElse() *Node { return &Node{Kind: Array, Items: []*Node{stringNode("")}} }

func encodeTable(name string, tables reflect.Value) (*Node, error) {
	for i := range tables.NumField() {
		o, err := parseTag(tables.Type().Field(i))
		if err != nil {
			return nil, err
		}
		if o.name == name {
			return encode(tables.Field(i), o, "")
		}
	}
	return nil, fmt.Errorf("draw stage %q is not a table", name)
}

func encodeValue(v any) (*Node, error) {
	switch v := v.(type) {
	case model.String:
		return stringNode(string(v)), nil
	case model.Int:
		return &Node{Kind: Number, Text: strconv.Itoa(int(v))}, nil
	case model.Bool:
		return boolNode(bool(v)), nil
	case model.Strings:
		return encodeSlice(reflect.ValueOf([]string(v)), options{})
	case model.Null:
		return &Node{Kind: Null}, nil
	}
	return nil, fmt.Errorf("cannot encode a %T value", v)
}

// pythonFloat writes a float as Python's repr does, for the range used here.
func pythonFloat(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// ---------------------------------------------------------------- decoding

func decode(n *Node, v reflect.Value, o options, prefix string) error {
	if isValue(v.Type()) {
		value, err := decodeValue(n)
		if err == nil {
			v.Set(reflect.ValueOf(value))
		}
		return err
	}
	switch v.Kind() { //nolint:exhaustive // the default case rejects the kinds that no table uses
	case reflect.String:
		if o.null && n.Kind == Null {
			return nil
		}
		if n.Kind != String {
			return fmt.Errorf("want a string, have %s", n.Compact())
		}
		v.SetString(n.Text)
	case reflect.Bool:
		if n.Kind != Bool {
			return fmt.Errorf("want a boolean, have %s", n.Compact())
		}
		v.SetBool(n.Text == "true")
	case reflect.Int:
		i, err := strconv.Atoi(n.Text)
		if n.Kind != Number || err != nil {
			return fmt.Errorf("want an integer, have %s", n.Compact())
		}
		v.SetInt(int64(i))
	case reflect.Float64:
		f, err := strconv.ParseFloat(n.Text, 64)
		if n.Kind != Number || err != nil {
			return fmt.Errorf("want a number, have %s", n.Compact())
		}
		v.SetFloat(f)
	case reflect.Pointer:
		if n.Kind == Null {
			return nil
		}
		v.Set(reflect.New(v.Type().Elem()))
		return decode(n, v.Elem(), o, "")
	case reflect.Struct:
		return decodeStruct(n, v, prefix)
	case reflect.Slice:
		return decodeSlice(n, v, o)
	default:
		return fmt.Errorf("cannot decode into a %s", v.Type())
	}
	return nil
}

func decodeSlice(n *Node, v reflect.Value, o options) error {
	if o.set {
		if n.Kind != Object || len(n.Members) != 1 || n.Members[0].Key != "$set" {
			return fmt.Errorf("want a set, have %s", n.Compact())
		}
		n = n.Members[0].Value
	}
	members := n.Members
	switch {
	case o.dict && n.Kind != Object, !o.dict && n.Kind != Array:
		return fmt.Errorf("want a dict (%v) or list, have %s", o.dict, n.Compact())
	case o.onekey:
		for _, item := range n.Items {
			if item.Kind != Object || len(item.Members) != 1 {
				return fmt.Errorf("want one key, have %s", item.Compact())
			}
			members = append(members, item.Members[0])
		}
	}
	size := max(len(members), len(n.Items))
	out := reflect.MakeSlice(v.Type(), size, size)
	for i := range size {
		var err error
		if o.dict || o.onekey {
			err = decodeEntry(members[i], out.Index(i), o)
		} else {
			err = decode(n.Items[i], out.Index(i), options{}, "")
		}
		if err != nil {
			return fmt.Errorf("[%d]: %w", i, err)
		}
	}
	v.Set(out)
	return nil
}

func decodeEntry(m Member, v reflect.Value, o options) error {
	if v.Type() == reflect.TypeFor[model.NodeVariant]() {
		variant, err := decodeVariant(m)
		v.Set(reflect.ValueOf(variant))
		return err
	}
	whole := false
	for i := range v.NumField() {
		fo, err := parseTag(v.Type().Field(i))
		if err != nil {
			return err
		}
		switch fo.name {
		case "@key":
			v.Field(i).SetString(m.Key)
		case "@value":
			whole = true
			if err := decode(m.Value, v.Field(i), fo, ""); err != nil {
				return fmt.Errorf("%s: %w", m.Key, err)
			}
		}
	}
	if whole {
		return nil
	}
	value := m.Value
	if o.tuple {
		if value.Kind != Array || len(value.Items) != v.NumField()-1 {
			return fmt.Errorf("%s: want %d items, have %s", m.Key, v.NumField()-1, value.Compact())
		}
		object := &Node{Kind: Object}
		for i, item := range value.Items { // field 0 is the key
			fo, err := parseTag(v.Type().Field(i + 1))
			if err != nil {
				return err
			}
			object.Members = append(object.Members, Member{fo.name, item})
		}
		value = object
	}
	if err := decodeStruct(value, v, ""); err != nil {
		return fmt.Errorf("%s: %w", m.Key, err)
	}
	return nil
}

func decodeStruct(n *Node, v reflect.Value, prefix string) error {
	if n.Kind != Object {
		return fmt.Errorf("want an object, have %s", n.Compact())
	}
	known := map[string]bool{}
	for i := range v.NumField() {
		field := v.Type().Field(i)
		fo, err := parseTag(field)
		if err != nil {
			return err
		}
		if fo.name == "@key" || fo.name == "-" {
			continue
		}
		key := constant(fo, prefix)
		known[key] = true
		value := n.Get(key)
		if value == nil {
			if !fo.optional {
				return fmt.Errorf("%s is missing", key)
			}
			continue
		}
		if field.Type == reflect.TypeFor[[]model.DrawStage]() {
			err = decodeDrawOrder(value, n, v.Field(i), prefix)
		} else {
			inner := ""
			if name := n.Get("name"); field.Type == reflect.TypeFor[model.Tables]() && name != nil {
				inner = constantPrefix(name.Text)
			}
			err = decode(value, v.Field(i), fo, inner)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		if fo.optional && v.Field(i).IsZero() {
			return fmt.Errorf("%s is set to %s, which would read as absent", key, value.Compact())
		}
	}
	for _, m := range n.Members {
		if !known[m.Key] {
			return fmt.Errorf("%s has no field in %s", m.Key, v.Type())
		}
	}
	return nil
}

func decodeVariant(m Member) (model.NodeVariant, error) {
	out := model.NodeVariant{Type: m.Key}
	choices := m.Value
	if attribute := m.Value.Get("attribute"); attribute != nil {
		out.Attribute = attribute.Text
		if value := m.Value.Get("default"); value != nil {
			out.Default = value.Text
		}
		if choices = m.Value.Get("values"); choices == nil {
			return out, fmt.Errorf("%s has an attribute but no values", m.Key)
		}
	}
	err := decodeSlice(choices, reflect.ValueOf(&out.Choices).Elem(), options{dict: true})
	return out, err
}

// decodeDrawOrder finds the table each stage is a copy of.
func decodeDrawOrder(n, tables *Node, v reflect.Value, prefix string) error {
	stages := []model.DrawStage{}
	for i, item := range n.Items {
		candidates := []model.DrawStage{
			model.DrawOuterNodes, model.DrawEdgeNodes, model.DrawGroupNodes, model.DrawConsolidatedNodes,
		}
		at := slices.IndexFunc(candidates, func(s model.DrawStage) bool {
			table := tables.Get(prefix + string(s))
			return table != nil && table.Compact() == item.Compact()
		})
		switch {
		case at >= 0:
			stages = append(stages, candidates[at])
		case item.Compact() == everythingElse().Compact():
			stages = append(stages, model.DrawEverythingElse)
		default:
			return fmt.Errorf("[%d] is not a copy of a known table: %s", i, item.Compact())
		}
	}
	v.Set(reflect.ValueOf(stages))
	return nil
}

func decodeValue(n *Node) (model.Value, error) {
	switch n.Kind {
	case String:
		return model.String(n.Text), nil
	case Bool:
		return model.Bool(n.Text == "true"), nil
	case Number:
		i, err := strconv.Atoi(n.Text)
		return model.Int(i), err
	case Null:
		return model.Null{}, nil
	case Array:
		list := model.Strings{}
		for _, item := range n.Items {
			if item.Kind != String {
				return nil, fmt.Errorf("want a list of strings, have %s", n.Compact())
			}
			list = append(list, item.Text)
		}
		return list, nil
	case Object:
	}
	return nil, fmt.Errorf("no value type for %s", n.Compact())
}
