package enrich

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

// Correction names a correction of the reference's behaviour. Its value is the
// number of the entry in DEVIATIONS.md that describes what is wrong: KW10 is
// KW-10. There is a constant for each correction that exists, and none for an
// entry that is still open.
//
// In a step, the place of a correction looks like this:
//
//	// Upstream quirk (KW-10): ...
//	if st.Corrects(enrich.KW10) {
//		...
//		st.MarkCorrected(enrich.KW10) // if this gave something else
//	}
//
// The faithful code stays as it is. Nothing may differ from the reference
// outside such a branch.
type Correction uint8

// The corrections that exist.
const (
	KW01  Correction = 1
	KW03  Correction = 3
	KW04  Correction = 4
	KW05  Correction = 5
	KW06  Correction = 6
	KW07  Correction = 7
	KW08  Correction = 8
	KW09  Correction = 9
	KW10  Correction = 10
	KW11  Correction = 11
	KW12  Correction = 12
	KW13  Correction = 13
	KW14  Correction = 14
	KW15  Correction = 15
	KW16  Correction = 16
	KW18  Correction = 18
	KW19  Correction = 19
	KW20  Correction = 20
	KW21  Correction = 21
	KW22  Correction = 22
	KW23  Correction = 23
	KW24  Correction = 24
	KW26  Correction = 26
	KW27  Correction = 27
	KW28  Correction = 28
	KW29  Correction = 29
	KW30  Correction = 30
	KW33  Correction = 33
	KW35  Correction = 35
	KW36  Correction = 36
	KW37  Correction = 37
	KW39  Correction = 39
	KW41  Correction = 41
	KW42  Correction = 42
	KW48  Correction = 48
	KW49  Correction = 49
	KW67  Correction = 67
	KW68  Correction = 68
	KW69  Correction = 69
	KW73  Correction = 73
	KW75  Correction = 75
	KW81  Correction = 81
	KW84  Correction = 84
	KW88  Correction = 88
	KW89  Correction = 89
	KW90  Correction = 90
	KW91  Correction = 91
	KW92  Correction = 92
	KW93  Correction = 93
	KW94  Correction = 94
	KW96  Correction = 96
	KW98  Correction = 98
	KW100 Correction = 100
	KW101 Correction = 101
	KW102 Correction = 102
	KW103 Correction = 103
	KW104 Correction = 104
	KW105 Correction = 105
	KW106 Correction = 106
	KW107 Correction = 107
	KW108 Correction = 108
	KW109 Correction = 109
	KW110 Correction = 110
	KW111 Correction = 111
	KW112 Correction = 112
	KW113 Correction = 113
	KW114 Correction = 114
	KW115 Correction = 115
	KW117 Correction = 117
	KW118 Correction = 118
	KW119 Correction = 119
	KW120 Correction = 120
	KW121 Correction = 121
	KW122 Correction = 122
	KW123 Correction = 123
	KW124 Correction = 124
	KW125 Correction = 125
	KW126 Correction = 126
	KW127 Correction = 127
	KW128 Correction = 128
	KW129 Correction = 129
	KW130 Correction = 130
	KW131 Correction = 131
	KW132 Correction = 132
	KW133 Correction = 133
	KW134 Correction = 134
	KW136 Correction = 136
	KW139 Correction = 139
	KW140 Correction = 140
	KW141 Correction = 141
	KW142 Correction = 142
	KW143 Correction = 143
	KW145 Correction = 145
	KW147 Correction = 147
	KW148 Correction = 148
	KW149 Correction = 149
	KW151 Correction = 151
	KW152 Correction = 152
	KW153 Correction = 153
	KW154 Correction = 154
	KW155 Correction = 155
	KW156 Correction = 156
	KW157 Correction = 157
	KW162 Correction = 162
	KW163 Correction = 163
	KW166 Correction = 166
	KW169 Correction = 169
	KW171 Correction = 171
	KW178 Correction = 178
	KW181 Correction = 181
	KW182 Correction = 182
	KW183 Correction = 183
	KW184 Correction = 184
	KW185 Correction = 185
	KW186 Correction = 186
	KW188 Correction = 188
	KW189 Correction = 189
	KW190 Correction = 190
	KW191 Correction = 191
	KW194 Correction = 194
	KW195 Correction = 195
	KW196 Correction = 196
	KW197 Correction = 197
	KW198 Correction = 198
	KW199 Correction = 199
	KW200 Correction = 200
	KW201 Correction = 201
	KW202 Correction = 202
	KW203 Correction = 203
	KW204 Correction = 204
	KW205 Correction = 205
	KW206 Correction = 206
	KW207 Correction = 207
	KW208 Correction = 208
	KW209 Correction = 209
	KW210 Correction = 210
	KW211 Correction = 211
	KW213 Correction = 213
	KW214 Correction = 214
	KW215 Correction = 215
)

// String returns the ID as DEVIATIONS.md writes it, such as "KW-01".
func (c Correction) String() string { return fmt.Sprintf("KW-%02d", uint8(c)) }

// CorrectionInfo describes a correction.
type CorrectionInfo struct {
	ID Correction
	// Summary says what the correction does, in one line.
	Summary string
	// Optional is set for a correction that is not part of
	// [DefaultCorrections], because whether its result is better is a matter of
	// judgement.
	Optional bool
}

// AllCorrections returns the corrections that exist, by ID.
func AllCorrections() []CorrectionInfo { return slices.Clone(corrections) }

// Corrections is a set of corrections. The zero value has none: exactly what
// the reference does. It is a value: the methods return a changed copy, and two
// sets can be compared with ==.
type Corrections struct{ bits [4]uint64 }

// CompatCorrections returns the empty set: the reference's behaviour with all
// its mistakes, which the parity tests prove.
func CompatCorrections() Corrections { return Corrections{} }

// DefaultCorrections returns every correction that is not optional.
func DefaultCorrections() Corrections {
	var set Corrections
	for _, c := range corrections {
		if !c.Optional {
			set = set.With(c.ID)
		}
	}
	return set
}

// Has reports whether a correction is in the set.
func (s Corrections) Has(id Correction) bool { return s.bits[id/64]&(1<<(id%64)) != 0 }

// With returns the set with the corrections added.
func (s Corrections) With(ids ...Correction) Corrections {
	for _, id := range ids {
		s.bits[id/64] |= 1 << (id % 64)
	}
	return s
}

// Without returns the set without the corrections.
func (s Corrections) Without(ids ...Correction) Corrections {
	for _, id := range ids {
		s.bits[id/64] &^= 1 << (id % 64)
	}
	return s
}

// Len returns the number of corrections in the set.
func (s Corrections) Len() int {
	n := 0
	for _, word := range s.bits {
		n += bits.OnesCount64(word)
	}
	return n
}

// IDs returns the corrections in the set, by ID.
func (s Corrections) IDs() []Correction {
	var ids []Correction
	for i := range len(s.bits) * 64 {
		if id := Correction(i); s.Has(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s Corrections) union(other Corrections) Corrections {
	for i := range s.bits {
		s.bits[i] |= other.bits[i]
	}
	return s
}

// ParseCorrection reads an ID: "KW-10", in any case, with or without the
// hyphen and leading zeros. An entry without a correction is an error.
func ParseCorrection(text string) (Correction, error) {
	digits, ok := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(text)), "KW")
	n, err := strconv.Atoi(strings.TrimPrefix(digits, "-"))
	if !ok || err != nil || n <= 0 {
		return 0, fmt.Errorf("%q is not the ID of a correction, such as KW-10", text)
	}
	for _, c := range corrections {
		if int(c.ID) == n {
			return c.ID, nil
		}
	}
	ids := make([]Correction, len(corrections))
	for i, c := range corrections {
		ids[i] = c.ID
	}
	return 0, &UnknownCorrectionError{Number: n, Known: ids}
}

// UnknownCorrectionError means that an entry has no correction.
type UnknownCorrectionError struct {
	Number int
	// Known are those that there are. Whoever has more can add them.
	Known []Correction
}

func (e *UnknownCorrectionError) Error() string {
	known := slices.Sorted(slices.Values(e.Known))
	ids := make([]string, len(known))
	for i, c := range known {
		ids[i] = c.String()
	}
	return fmt.Sprintf("there is no correction KW-%02d; there are %s", e.Number, strings.Join(ids, ", "))
}

// ParseCorrections makes a set from what a user asks for: a profile, and
// settings that change it, such as "KW-03=on" and "KW-10=off". The profiles are
// "default" (or "") for [DefaultCorrections] and "terravision" for
// [CompatCorrections]. Later settings win; "KW-03" alone means on.
func ParseCorrections(profile string, settings ...string) (Corrections, error) {
	var set Corrections
	switch strings.ToLower(profile) {
	case "", "default":
		set = DefaultCorrections()
	case "terravision":
		set = CompatCorrections()
	default:
		return set, fmt.Errorf("unknown profile %q: use default or terravision", profile)
	}
	for _, setting := range settings {
		name, value, given := strings.Cut(setting, "=")
		id, err := ParseCorrection(name)
		if err != nil {
			return Corrections{}, err
		}
		switch value = strings.ToLower(strings.TrimSpace(value)); {
		case !given || value == "on":
			set = set.With(id)
		case value == "off":
			set = set.Without(id)
		default:
			return Corrections{}, fmt.Errorf("%s: %q is neither on nor off", id, value)
		}
	}
	return set, nil
}

// CorrectionReport says how a state differs from what the reference would have
// made. It travels with the state, so no correction is applied without a trace.
type CorrectionReport struct {
	// Active are the corrections that were switched on in any part of the run.
	Active []Correction
	// Changed are those that decided something otherwise than the reference for
	// this input. The finished graph can be the same all the same, if later
	// steps come to one result either way.
	Changed []Correction
}

// correctionState is the part of a [State] that is about corrections.
type correctionState struct {
	current, active, changed Corrections
	// references are not a correction, but only one uses them, and like the rest
	// they go from a state to those made from it.
	references map[string][]TypedReference
	// routes are those of subnets, by [SameInstance], and reasons those of links;
	// see [State.SetSubnetRoutes] and [State.SetLinkReasons].
	routes  map[string]SubnetRoutes
	reasons map[Link]string
	// tilde stands for "~" in keys while the steps run; see [HideTildes].
	tilde string
}

// UseCorrections sets which corrections apply from here on. [StepInfo.Apply]
// calls it with those of its [Options]; whoever changes a state outside the
// steps calls it first.
func (s *State) UseCorrections(set Corrections) {
	if s == nil {
		return // the step itself fails without a state
	}
	s.corrections.current = set
	s.corrections.active = s.corrections.active.union(set)
}

// Corrects reports whether a correction applies now.
func (s *State) Corrects(id Correction) bool { return s.corrections.current.Has(id) }

// MarkCorrected records that a correction changed something for this input.
func (s *State) MarkCorrected(id Correction) {
	s.corrections.changed = s.corrections.changed.With(id)
}

// CorrectionReport returns what has been corrected so far.
func (s *State) CorrectionReport() CorrectionReport {
	return CorrectionReport{Active: s.corrections.active.IDs(), Changed: s.corrections.changed.IDs()}
}

// InheritCorrections takes over the corrections of the state that this one was
// made from, and the record of them.
func (s *State) InheritCorrections(from *State) { s.corrections = from.corrections }

// corrections is the table behind [AllCorrections], by ID.
var corrections = []CorrectionInfo{ //nolint:gochecknoglobals // never written
	{ID: KW01, Summary: "a dependency gives one arrow, not one each way"},
	{ID: KW03, Summary: "an arrow goes from what depends to what it depends on"},
	{ID: KW04, Summary: "the direction of a link is decided once"},
	{ID: KW05, Summary: "each resource has a node of its own, which takes in only its own parts"},
	{ID: KW06, Summary: "a keyword links only resources in the same module or network"},
	{ID: KW07, Summary: "resources that are made up are marked, and are not in the export"},
	{ID: KW08, Summary: "the shared services box lists only nodes that exist"},
	{ID: KW09, Summary: "compute goes to the NAT gateways of its own network in the simplified view"},
	{ID: KW10, Summary: "a reference is to the resource it names, not to all whose names contain it"},
	{ID: KW11, Summary: "names in references are read to their end, hyphens included"},
	{ID: KW12, Summary: "a resource gets the attributes of its own block in the source"},
	{ID: KW13, Summary: "resources more than one module deep get the attributes of their block"},
	{ID: KW14, Summary: "an argument of a module call links only the resources that use it"},
	{ID: KW15, Summary: "data sources are found by their whole name, in modules and with a count too"},
	{ID: KW16, Summary: "a data source does not lend its links to a resource of the same type and name"},
	{ID: KW18, Summary: "a reference to another index, such as x[1] in y[0], is a link"},
	{ID: KW19, Summary: "for_each keys with a dot are kept whole"},
	{ID: KW20, Summary: "numbered copies and subnets are ordered by number, 2 before 10"},
	{ID: KW21, Summary: "the number of instances is the one wanted, not the minimum capacity"},
	{ID: KW22, Summary: "a count goes to the resource it is of, in modules too, and to no other of its type"},
	{ID: KW23, Summary: "a resource in some of the subnets stays in those"},
	{ID: KW24, Summary: "a subnet whose id is not known yet holds only what names it"},
	{ID: KW26, Summary: "rules apply to the types they name, not to names that contain them"},
	{ID: KW27, Summary: "a variant is chosen by the attribute that decides it, not by any text"},
	{ID: KW28, Summary: "a variant keeps its module, and resources in modules have variants"},
	{ID: KW29, Summary: "each Azure subnet has its own box for a zone"},
	{ID: KW30, Summary: "each Google load balancer has a box of its own"},
	{ID: KW33, Summary: "rules apply to types that an earlier step added too, such as a made-up customer gateway"},
	{ID: KW35, Summary: "a pattern in annotations is a glob, and one that matches everything is refused"},
	{ID: KW36, Summary: "patterns mean the same in every section of the annotations"},
	{ID: KW37, Summary: "--annotate is added to the terravision.yml in the source folder, and does not replace it"},
	{ID: KW39, Summary: "an annotation file of an unknown format version is not used, as the warning says"},
	{ID: KW41, Summary: "only files named terravision.yml or gocasso.yml in the source folder itself are annotation files"},
	{ID: KW42, Summary: "a section of the annotations that does not exist, and a malformed flow, give a warning"},
	{ID: KW48, Summary: "a graph file that validate finds errors in is not drawn"},
	{ID: KW49, Summary: "every target of a link is a node of the graph"},
	{ID: KW67, Summary: "an argument name = var.name of a module call has the value of the caller"},
	{ID: KW68, Summary: "a text such as db.local.example.com does not end the run"},
	{ID: KW69, Summary: "files named with --varfile win over terraform.tfvars, and those of modules do not count"},
	{ID: KW73, Summary: "downloaded modules are kept by version, and fetched again after a day if they can change"},
	{ID: KW75, Summary: "the provider is the one of most planned instances, for the base graph and for the rules"},
	{ID: KW81, Summary: "each reference in a text is looked up with its own index"},
	{ID: KW84, Summary: "the direction of a link depends on the types, not on names that contain one"},
	{ID: KW88, Summary: "a module's output refers to resources of that module"},
	{ID: KW89, Summary: "an unknown object in the output of terraform graph links nothing"},
	{ID: KW90, Summary: "a network known only by its id gets no made-up address range"},
	{ID: KW91, Summary: "a resource found through a data source is in all its subnets"},
	{ID: KW92, Summary: "a subnet is in the network that it names, not in all with the same range"},
	{ID: KW93, Summary: "a type is exempt from forced directions only if an automatic annotation is about it"},
	{ID: KW94, Summary: "only a null_resource is dropped, with the links to it"},
	{ID: KW96, Summary: "resources without attributes are merged too, and a merged node keeps the links it has"},
	{ID: KW98, Summary: "links follow the node when it is drawn as a variant"},
	{ID: KW100, Summary: "what has an arrow to a box does not count as inside it when many resources of a type get a box"},
	{ID: KW101, Summary: "of two groups in the annotations that name one member, the first keeps it"},
	{ID: KW102, Summary: "the simplified view keeps the instances of a module apart, leaves no empty boxes, sums up shared services for every provider, and does not link what points at a network to all in it"},
	{ID: KW103, Summary: "a label with a count is no wider than its card in the simplified view"},
	{ID: KW104, Summary: "lists in the export are in the order of the names in it"},
	{ID: KW105, Summary: "copies are as many as the different subnets named, and the attribute that names most decides"},
	{ID: KW106, Summary: "an instance of a for_each does not become a numbered copy ~1"},
	{ID: KW107, Summary: "a count that the source gives by an expression is the one of the plan, and an unknown one makes no copies"},
	{ID: KW108, Summary: "a parent without attributes does not end the run"},
	{ID: KW109, Summary: "a resource with a count of zero for now is drawn, and copies are dealt out over its subnets"},
	{ID: KW110, Summary: "copies go to the parents of the resource, not of others with longer names"},
	{ID: KW111, Summary: "a link to one instance is to that one, not to three more (with KW-197)"},
	{ID: KW112, Summary: "a ~ in a for_each key is no copy number, and does not end the run"},
	{ID: KW113, Summary: "subnets, security groups and shared services are told by their type, in modules too"},
	{ID: KW114, Summary: "the copy of a security group holds all members with its number, and the rest stay in the group"},
	{ID: KW115, Summary: "security groups are found by address when they are split"},
	{ID: KW117, Summary: "a scaling target passes a count to its own services"},
	{ID: KW118, Summary: "an autoscaling group in several subnets leaves ECS clusters alone"},
	{ID: KW119, Summary: "a mount target is linked to its own file system (with KW-05)"},
	{ID: KW120, Summary: "node groups, profiles and tags belong to the EKS cluster they name"},
	{ID: KW121, Summary: "an EKS cluster with auto mode switched off is not drawn as one in auto mode"},
	{ID: KW122, Summary: "Karpenter goes with every node group, not only the first"},
	{ID: KW123, Summary: "an AgentCore gateway or runtime has a label, whatever words are in its name"},
	{ID: KW124, Summary: "links and boxes of a load balancer are moved once, in modules too, and its callers keep their arrows"},
	{ID: KW125, Summary: "a load balancer is linked to the ECS services that use its target groups (with KW-05)"},
	{ID: KW126, Summary: "only an implied image repository gives way to the declared ones"},
	{ID: KW127, Summary: "a network keeps what it holds in a module with aws_subnet in its name"},
	{ID: KW128, Summary: "copies of a regional NAT gateway are numbered without gaps"},
	{ID: KW129, Summary: "an attribute that is only known after apply does not count as true"},
	{ID: KW130, Summary: "a network load balancer is in the subnets of its subnet_mapping, and no resource gets the subnets of another"},
	{ID: KW131, Summary: "networks in modules and buckets with the default provider are in the box of their region"},
	{ID: KW132, Summary: "resources of different types with one name do not share a copy of their security group"},
	{ID: KW133, Summary: "a security group that is in no subnet stays in its VPC"},
	{ID: KW134, Summary: "only a queue counts as the queue of a policy"},
	{ID: KW136, Summary: "an Azure resource gets the attributes and references of its own block"},
	{ID: KW139, Summary: "a grant that is repeated gives one label"},
	{ID: KW140, Summary: "an Azure machine whose zone is not known yet stays in its subnet, not in a box zoneTrue"},
	{ID: KW141, Summary: "instance groups with the same base name or similar zones do not share machines or boxes"},
	{ID: KW142, Summary: "Google Cloud boxes are named after a region or zone that is known"},
	{ID: KW143, Summary: "a resource leaves a box only for another, and rules make up no nodes"},
	{ID: KW145, Summary: "rules link existing nodes only, and all of what an intermediate node leads to"},
	{ID: KW147, Summary: "a node that annotations remove takes the links to it along, and a pattern links no node to itself"},
	{ID: KW148, Summary: "labels in the annotations are added to those of a node, and targets without one are none"},
	{ID: KW149, Summary: "annotations can add nodes as a list, and do not end the run"},
	{ID: KW151, Summary: "entries of the annotations whose names become one node are joined"},
	{ID: KW152, Summary: "the first copy of a resource is the one with the lowest number"},
	{ID: KW153, Summary: "titles and labels in the annotations stay as they are written when files are joined"},
	{ID: KW154, Summary: "an arrow without a label in the annotations gives no warning about its label"},
	{ID: KW155, Summary: "an AgentCore runtime can call one that comes later in the file"},
	{ID: KW156, Summary: "numbers, lists and blocks without references stay what they are, and do not become text"},
	{ID: KW157, Summary: "var., local., data. and module. inside a longer name are no references"},
	{ID: KW162, Summary: "a count goes to the instances of the resource, and not to those of a module with the same name"},
	{ID: KW163, Summary: "a policy makes up no log group, and an empty one does not end the run"},
	{ID: KW166, Summary: "a splat over the ids of a module's output does not end the run"},
	{ID: KW169, Summary: "an attribute from a data source has the value of the plan (with KW-197)"},
	{ID: KW171, Summary: "an unknown variable does not get the value of another module"},
	{ID: KW178, Summary: "the provider is read from the type of a resource, not from its name"},
	{ID: KW181, Summary: "a for_each key with a quote is in a name once"},
	{ID: KW182, Summary: "a resource that is not in the output of terraform graph has no links, and not those of one with the same name"},
	{ID: KW183, Summary: "a line of terraform graph is about the resource it names, not one whose name contains it"},
	{ID: KW184, Summary: "plan and code belong together if any resource type is in both"},
	{ID: KW185, Summary: "module addresses are read as Terraform reads them: ref anywhere, git:: before the ending, signed archives"},
	{ID: KW186, Summary: "a registry module without a version is the latest release, and 5.48 is 5.48.0"},
	{ID: KW188, Summary: "with several sources, each has its modules"},
	{ID: KW189, Summary: "code with variable blocks is not read as a file with values"},
	{ID: KW190, Summary: ".tf.json and .tofu files are read, and override files override"},
	{ID: KW191, Summary: "a module in a module is found where terraform init put it"},
	{ID: KW194, Summary: "a zone or region that could not be resolved does not name a box"},
	{ID: KW195, Summary: "a node lists each of its targets once"},
	{ID: KW196, Summary: "an EKS cluster of the plan is drawn once, without a made-up service next to it"},
	{ID: KW197, Summary: "links come from the references in the plan and the syntax of the source, not from a search in text"},
	{ID: KW198, Summary: "the agent platforms of Azure and Google Cloud are drawn as one system, as that of AWS is"},
	{ID: KW199, Summary: "a resource in several security groups is in the box of each"},
	{ID: KW200, Summary: "a label in the annotations goes on the arrow there is, and disconnect removes it whichever way it points"},
	{ID: KW201, Summary: "patterns work for targets in the annotations too, and what matches nothing, or everything, is said"},
	{ID: KW202, Summary: "a resource that gets its subnets from a variable or an output has a copy in each, as one that names them"},
	{ID: KW203, Summary: "an event source mapping never stays as a node, whatever the source is"},
	{ID: KW204, Summary: "the made-up logging sink is not put into a group of machines"},
	{ID: KW205, Summary: "nothing is placed in a subnet that the plan deletes"},
	{ID: KW206, Summary: "the list of services has the names of the exported graph"},
	{ID: KW207, Summary: "a node is in one box: the innermost, or the one around all those that it is in"},
	{ID: KW208, Summary: "an automatic annotation puts nothing into a box, such as a registry into a cluster"},
	{ID: KW209, Summary: "a link to a resource that is drawn in copies goes to all of them, not to the second alone"},
	{ID: KW210, Summary: "a resource in a module is in the box of its security group too (with KW-197)"},
	{ID: KW211, Summary: "a source is told apart as Terraform does it, so a Git repository can be on any host, and no path or URL goes to the public registry"},
	{ID: KW213, Summary: "the simplified view joins links only through what a resource works through, such as an address, not through a route table or a policy that two of them are in"},
	{ID: KW214, Summary: "the simplified view links compute only to the NAT gateways that the routes of its subnet lead to, where the plan says so"},
	{ID: KW215, Summary: "the simplified view links compute in a public subnet to the internet gateway, also if its network has a NAT gateway"},
}
