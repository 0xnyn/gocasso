package redact

import (
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

func strictNames() *Names {
	n := NewNames("availability zone shared services")
	n.AddNames("aws_vpc", "aws_subnet", "main", "a-b", "size")
	n.AddAttributes("cidr_block", "tags", "block", "vpc_id")
	n.AddAddresses(`aws_subnet.main["blue"]`, `module.net["x"].aws_vpc.main`, `aws_subnet.main["amber"]`)
	n.Explain("vpc-0123456789", "aws_vpc.main")
	return n
}

// Every form of the sweep is hidden in strict mode, whether anything gives it away or not.
func TestSweepStrict(t *testing.T) {
	t.Parallel()
	for name, f := range sweep(t) {
		r := Redactor{Strict: strictNames()}
		for _, text := range []string{f.text, f.text + " ${aws_vpc.main.id}"} {
			got := hiddenIn(t, &r, text)
			if want := `{"description":"(sensitive)"}`; got != want && got != `{"description":"(sensitive) ${aws_vpc.main.id}"}` {
				t.Errorf("%s became %s", name, got)
			}
		}
		if got := r.Text(f.text); got != Placeholder {
			t.Errorf("%s as text became %s", name, got)
		}
	}
}

func TestStrictAttributes(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ in, mask, want string }{
		"kinds": {
			`{"region":"eu-west-1","availability_zone":"us-gov-west-1a","location":"West Europe","cidr_block":"10.0.0.0/16","instance_type":"m7g.2xlarge","sku":"Standard_D2s_v3","engine":"postgres","engine_version":"16.3","from_port":"443","protocol":"tcp"}`, `{}`,
			`{"region":"eu-west-1","availability_zone":"us-gov-west-1a","location":"West Europe","cidr_block":"10.0.0.0/16","instance_type":"m7g.2xlarge","sku":"Standard_D2s_v3","engine":"postgres","engine_version":"16.3","from_port":"443","protocol":"tcp"}`,
		},
		"kinds with other texts": {
			`{"region":"hunter2-1","location":"secretplace","cidr_block":"10.0.0.0/16 hunter2","instance_type":"hunter2","sku":"hunter2","engine":"hunter2","engine_version":"hunter2","port":"hunter2","protocol":"hunter2"}`, `{}`,
			`{"region":"(sensitive)","location":"(sensitive)","cidr_block":"(sensitive)","instance_type":"(sensitive)","sku":"(sensitive)","engine":"(sensitive)","engine_version":"(sensitive)","port":"(sensitive)","protocol":"(sensitive)"}`,
		},
		"form without the name": {`{"name":"eu-west-1","description":"10.0.0.0/16"}`, `{}`, `{"name":"(sensitive)","description":"(sensitive)"}`},
		"numbers and switches":  {`{"a":5432,"b":true,"c":null,"d":"","e":"false","f":1.5}`, `{}`, `{"a":5432,"b":true,"c":null,"d":"","e":"false","f":1.5}`},
		"marked":                {`{"a":5432,"region":"eu-west-1"}`, `{"a":true,"region":true}`, `{"a":"(sensitive)","region":"(sensitive)"}`},
		"tags":                  {`{"tags":{"region":"eu-west-1","size":"x"}}`, `{}`, `{"tags":{"(sensitive)":"(sensitive)","(sensitive 2)":"(sensitive)"}}`},
		"nested":                {`{"block":[{"port":1,"hunter":2,"cidr_block":"10.0.0.0/8"}]}`, `{}`, `{"block":[{"port":1,"(sensitive)":2,"cidr_block":"10.0.0.0/8"}]}`},
		"below a hidden key":    {`{"block":{"hunter":{"region":"eu-west-1","port":["1"]}}}`, `{}`, `{"block":{"(sensitive)":{"region":"eu-west-1","port":["1"]}}}`},
		"JSON":                  {`{"policy":"{\"region\":\"eu-west-1\"}"}`, `{}`, `{"policy":"(sensitive)"}`},
		"references": {
			`{"vpc_id":"${aws_vpc.main.id}","a":"${aws_vpc.main.hunter}","b":"${aws_vpc.hunter.id}","c":"vpc-0123456789","d":"${aws_subnet.main[\"blue\"].id}","e":"x-${aws_vpc.main.id}-hunter","f":"${hunter2}"}`, `{}`,
			`{"vpc_id":"${aws_vpc.main.id}","a":"(sensitive) ${aws_vpc.main}","b":"(sensitive)","c":"aws_vpc.main","d":"${aws_subnet.main[\"key-2\"].id}","e":"(sensitive) ${aws_vpc.main.id}","f":"(sensitive)"}`,
		},
		"no attribute": {`{"Hunter-2":"x","":"y"}`, `{}`, `{"(sensitive)":"(sensitive)","(sensitive 2)":"(sensitive)"}`},
	} {
		mask, err := graph.DecodeJSON([]byte(tt.mask))
		if err != nil {
			t.Fatal(err)
		}
		r := Redactor{Strict: strictNames(), Show: true}
		if got := show(r.Attributes(parse(t, tt.in), mask)); got != tt.want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, tt.want)
		}
	}
}

func TestStrictAddresses(t *testing.T) {
	t.Parallel()
	n := strictNames()
	for in, want := range map[string]string{
		`aws_subnet.main["amber"]`:                 `aws_subnet.main["key-1"]`,
		`aws_subnet.main["blue"]~2`:                `aws_subnet.main["key-2"]~2`,
		`module.net["x"].aws_vpc.main`:             `module.net["key-3"].aws_vpc.main`,
		`aws_subnet.main[0]~1`:                     `aws_subnet.main[0]~1`,
		`aws_subnet.main["blue"][blue]`:            `aws_subnet.main["key-2"][key-2]`,
		"tv_aws_az.availability_zone_eu_west_1a~1": "resource.availability_zone_eu_west_1a~1",
		"aws_vpc.availability_zone_us_east_1b":     "aws_vpc.availability_zone_us_east_1b",
		"aws_vpc.main_a-b_2":                       "aws_vpc.main_a-b_2",
		"aws_vpc.availability_zone_hunter2":        "aws_vpc.name-1",
		"":                                         "",
	} {
		if got := n.Address(in); got != want {
			t.Errorf("%s became %s, want %s", in, got, want)
		}
	}
	if got := n.Address("aws_vpc.hunter 2/x"); strings.Contains(got, "hunter") {
		t.Error(got)
	}
	const message = `aws_subnet.main["blue"] -> aws_subnet.main[\"amber\"] of tags`
	shown := n.Text(message)
	if want := `aws_subnet.main["key-2"] -> aws_subnet.main[\"key-1\"] of tags`; shown != want {
		t.Errorf("got %s", shown)
	}
	if got := n.Real(shown); got != message {
		t.Errorf("back: %s", got)
	}
	// The names of an output are its own when it is read again.
	again := NewNames()
	again.AddAddresses(`aws_subnet.main["key-2"]`, `aws_subnet.main["key-10"]`, `aws_subnet.main["amber"]`)
	for in, want := range map[string]string{"key-2": "key-2", "key-10": "key-10", "amber": "key-3"} {
		if got := again.Key(in); got != want {
			t.Errorf("%s became %s", in, got)
		}
	}
}
