package redact

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// This file is the list of what strict mode shows of the values of attributes. A text
// has to be of a kind by the name of its attribute and also have the form of that
// kind. All others are hidden. The guide lists the kinds (docs/guide/overlays/secrets.md).

// kind says what an attribute holds.
type kind int

const (
	noKind kind = iota
	placeKind
	addressRange
	size
	engine
	version
	port
	protocol
)

func kindOf(name string) kind {
	switch name {
	case "region", "location", "zone", "zones", "availability_zone", "availability_zones", "availability_zone_id", "node_locations":
		return placeKind
	case "cidr_block", "cidr_blocks", "ipv6_cidr_block", "ipv6_cidr_blocks", "secondary_cidr_blocks", "destination_cidr_block",
		"destination_ipv6_cidr_block", "cidr_ipv4", "cidr_ipv6", "address_space", "address_prefix", "address_prefixes", "ip_cidr_range",
		"source_ranges", "destination_ranges", "source_address_prefix", "source_address_prefixes", "destination_address_prefix",
		"destination_address_prefixes", "service_cidr", "pod_cidr", "master_ipv4_cidr_block":
		return addressRange
	case "instance_type", "instance_types", "instance_class", "node_type", "machine_type", "vm_size", "size", "sku", "sku_name", "sku_tier", "tier":
		return size
	case "engine", "database_version":
		return engine
	case "engine_version", "kubernetes_version", "version":
		return version
	case "port", "from_port", "to_port", "ports", "container_port", "host_port", "source_port_range", "source_port_ranges",
		"destination_port_range", "destination_port_ranges":
		return port
	case "protocol", "ip_protocol":
		return protocol
	}
	return noKind
}

const (
	awsSize   = `(?:(?:db|cache|dax|ml|kafka|search|mq)\.)?[a-z]{1,4}-?[0-9]{0,2}[a-z]{0,4}(?:-(?:m[1-4](?:pro|max|ultra)?|flex))?\.(?:nano|micro|small|medium|large|[0-9]{0,3}xlarge|metal(?:-[0-9]{1,2}xl)?)(?:\.(?:search|elasticsearch))?`
	azureSize = `(?:Standard|Basic)_[A-Z]{1,3}[0-9]{1,3}(?:-[0-9]{1,3})?[a-z]{0,4}(?:_v[0-9])?|(?:GP|B|MO)_(?:Standard|Gen5)_[A-Z]?[0-9]{1,3}[a-z]{0,3}(?:_v[0-9])?`
	azureTier = `(?i:Free|Shared|Basic|Standard|Premium|Developer|Consumption|Burstable|GeneralPurpose|MemoryOptimized|BusinessCritical|Hyperscale|Standard_v2|WAF_v2|Standard_AzureAD)`
	azurePlan = `[BSPFDY][0-9]{1,2}(?:v[0-9])?`
	gcpSize   = `(?:db-)?(?:[a-z][0-9]{1,2}[a-z]?-)?(?:micro|small|medium|(?:standard|highmem|highcpu|ultramem|megamem|custom)-[0-9]{1,3}(?:-[0-9]{1,6})?)|BASIC|STANDARD_HA|db-f1-micro|db-g1-small`
)

// form has the text that each kind allows.
//
//nolint:gochecknoglobals // never changes
var forms = map[kind]*regexp.Regexp{
	size: regexp.MustCompile(`^(?:` + awsSize + `|` + azureSize + `|` + azureTier + `|` + azurePlan + `|` + gcpSize + `)$`),
	engine: regexp.MustCompile(`^(?:aurora|aurora-mysql|aurora-postgresql|mysql|mariadb|postgres|postgresql|docdb|neptune|redis|valkey|memcached` +
		`|oracle-(?:ee|se2)(?:-cdb)?|custom-oracle-ee|sqlserver-(?:ee|se|ex|web)|db2-(?:se|ae)` +
		`|(?:MYSQL|POSTGRES)_[0-9]{1,2}(?:_[0-9]{1,2})?|SQLSERVER_20[0-9]{2}_(?:STANDARD|ENTERPRISE|EXPRESS|WEB))$`),
	version:  regexp.MustCompile(`^v?[0-9]{1,4}(?:\.[0-9]{1,4}){0,2}(?:\.x)?$`),
	port:     regexp.MustCompile(`^(?:\*|[0-9]{1,5}(?:-[0-9]{1,5})?)$`),
	protocol: regexp.MustCompile(`^(?i:-1|all|any|\*|tcp|udp|tcp_udp|tls|icmp|icmpv6|esp|ah|sctp|http|https|http2|grpc)$`),
}

// places are the names of regions and zones: those of AWS and Google Cloud by their
// parts, those of Azure one by one.
var places = regexp.MustCompile(`^(?:` +
	`(?:us|eu|ap|sa|ca|me|af|il|mx|cn|us-gov|us-iso|us-isob|asia|europe|australia|northamerica|southamerica|africa)-` +
	`(?:north|south|east|west|central|northeast|southeast|northwest|southwest)-?[0-9]{1,2}-?[a-f]?` +
	`|(?:us|eu|ap|sa|ca|me|af|il|mx|cn)[a-z]{1,2}[0-9]-az[0-9]` +
	`|global|us|eu|asia|[1-3]` +
	`)$`)

// azurePlaces have no form of their own.
func azurePlaces() []string {
	return []string{
		"eastus", "eastus2", "eastus3", "southcentralus", "northcentralus", "centralus", "westus", "westus2", "westus3", "westcentralus",
		"northeurope", "westeurope", "swedencentral", "swedensouth", "uksouth", "ukwest", "francecentral", "francesouth", "germanywestcentral",
		"germanynorth", "norwayeast", "norwaywest", "switzerlandnorth", "switzerlandwest", "italynorth", "polandcentral", "spaincentral",
		"austriaeast", "southeastasia", "eastasia", "australiaeast", "australiasoutheast", "australiacentral", "japaneast", "japanwest",
		"koreacentral", "koreasouth", "centralindia", "southindia", "westindia", "indonesiacentral", "malaysiawest", "newzealandnorth",
		"canadacentral", "canadaeast", "brazilsouth", "brazilsoutheast", "mexicocentral", "chilecentral", "uaenorth", "uaecentral",
		"southafricanorth", "southafricawest", "qatarcentral", "israelcentral",
	}
}

func isPlace(s string) bool {
	return places.MatchString(s) || slices.Contains(azurePlaces(), strings.ToLower(strings.ReplaceAll(s, " ", "")))
}

// structural reports whether the value of an attribute may be seen in strict mode.
func structural(name, text string) bool {
	switch k := kindOf(name); k {
	case noKind:
		return false
	case placeKind:
		return isPlace(text)
	case addressRange:
		_, err := netip.ParsePrefix(text)
		return err == nil || text == "*"
	case size, engine, version, port, protocol:
		return forms[k].MatchString(text)
	}
	return false
}

// attributeNames are names in nested blocks that strict mode knows without a plan
// that has the code, such as a state. They are those of the kinds above, of what is
// around them and of what refers to other resources.
func attributeNames() []string {
	return strings.Fields(`
region location zone zones availability_zone availability_zones availability_zone_id node_locations
cidr_block cidr_blocks ipv6_cidr_block ipv6_cidr_blocks secondary_cidr_blocks destination_cidr_block destination_ipv6_cidr_block cidr_ipv4 cidr_ipv6
address_space address_prefix address_prefixes ip_cidr_range source_ranges destination_ranges source_address_prefix source_address_prefixes
destination_address_prefix destination_address_prefixes service_cidr pod_cidr master_ipv4_cidr_block
instance_type instance_types instance_class node_type machine_type vm_size size sku sku_name sku_tier tier engine database_version
engine_version kubernetes_version version port from_port to_port ports container_port host_port source_port_range source_port_ranges
destination_port_range destination_port_ranges protocol ip_protocol
id arn name self_link result endpoint description enabled type count min_size max_size desired_size min_capacity max_capacity
vpc_id subnet_id subnet_ids security_group_id security_group_ids security_groups role role_arn kms_key_id bucket target_id
root_block_device ebs_block_device volume_size volume_type encrypted iops ingress egress self prefix_list_ids allow deny
route gateway_id nat_gateway_id egress_only_gateway_id transit_gateway_id vpc_peering_connection_id network_interface_id
rule action priority direction access health_check path interval timeout matcher healthy_threshold unhealthy_threshold
vpc_config scaling_config network_configuration assign_public_ip load_balancer target_group_arn container_name
default_action target_group forward redirect host_header values status_code lifecycle_rule expiration days status transition storage_class
versioning mfa_delete logging website cors_rule server_side_encryption_configuration apply_server_side_encryption_by_default sse_algorithm
environment variables tags tags_all labels secrets password token
ip_configuration network_interface access_config subnetwork network os_disk caching settings backup_configuration
master_user_secret kubernetes_network_config access_config identity oidc issuer certificate_authority data
`)
}

// Names is what strict mode knows about the names of a project: which there are, and
// what stands for those that are not to be seen. Names in the code are shown:
// types, names of resources, modules, variables and outputs, and attributes. The
// keys of instances, the "a" of aws_subnet.x["a"], can be any text: each becomes
// key-1, key-2 and so on. So do names that were made from values, as of a box for
// a zone: name-1.
//
// It is not safe for concurrent use while there can be keys that it has not seen.
type Names struct {
	keys, made map[string]string
	real       map[string]string // of keys, by what stands for them
	names      map[string]bool   // whole names in the code
	words      map[string]bool   // their parts, and those of names that the program makes up
	attributes map[string]bool
	explained  map[string]string // an ID or ARN to the address of what it is of
}

// NewNames returns names that know no project yet. words are those that gocasso
// itself makes names of.
func NewNames(words ...string) *Names {
	n := &Names{
		keys: map[string]string{}, made: map[string]string{}, real: map[string]string{}, names: map[string]bool{},
		words: map[string]bool{}, attributes: map[string]bool{}, explained: map[string]string{},
	}
	for _, w := range words {
		n.addWords(w)
	}
	n.AddAttributes(attributeNames()...)
	return n
}

var wordEnd = regexp.MustCompile(`[^\pL\pN]+`)

func (n *Names) addWords(name string) {
	for _, w := range wordEnd.Split(strings.ToLower(name), -1) {
		n.words[w] = true
	}
}

// AddNames adds names from the code: types, resources, modules, variables, outputs.
func (n *Names) AddNames(names ...string) {
	for _, name := range names {
		if name != "" && !n.names[name] {
			n.names[name] = true
			n.addWords(name)
		}
	}
}

// AddAttributes adds names from the schema of a provider.
func (n *Names) AddAttributes(names ...string) {
	for _, name := range names {
		if attributeForm.MatchString(name) {
			n.attributes[name] = true
		}
	}
}

// AddAddresses adds the names in addresses, and their keys. Keys get their numbers in
// the order of the alphabet, so call it once with all that there are.
func (n *Names) AddAddresses(addresses ...string) {
	var keys []string
	add := func(k graph.InstanceKey) {
		if k.Kind == graph.StringKey || k.Kind == graph.BareKey {
			keys = append(keys, k.Str)
		}
	}
	for _, address := range addresses {
		a, err := graph.ParseAddress(address)
		if err != nil {
			continue
		}
		n.AddNames(a.Type, a.Name)
		add(a.Key)
		for _, m := range a.Module {
			n.AddNames(m.Name)
			add(m.Key)
		}
	}
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) { // those that are placeholders already
		if keyPlaceholder.MatchString(key) {
			n.keys[key], n.real[key] = key, key
		}
	}
	for _, key := range slices.Compact(keys) {
		n.Key(key)
	}
}

// Explain says that an ID or ARN is that of a resource, so that the address can be
// shown for it. One that several resources have says nothing.
func (n *Names) Explain(id, address string) {
	if len(id) < minPart || id == address {
		return
	}
	if other, ok := n.explained[id]; ok && other != address {
		address = ""
	}
	n.explained[id] = address
}

var (
	keyPlaceholder  = regexp.MustCompile(`^key-[1-9][0-9]{0,4}$`)
	namePlaceholder = regexp.MustCompile(`^name-[1-9][0-9]{0,4}$`)
)

// Key returns what stands for the key of an instance.
func (n *Names) Key(key string) string {
	if n.keys[key] == "" {
		p := ""
		for i := len(n.keys) + 1; p == "" || n.real[p] != ""; i++ {
			p = "key-" + strconv.Itoa(i)
		}
		n.keys[key], n.real[p] = p, key
	}
	return n.keys[key]
}
