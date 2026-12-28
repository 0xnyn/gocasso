package graph

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseAddress(t *testing.T) {
	t.Parallel()
	str := func(s string) InstanceKey { return InstanceKey{Kind: StringKey, Str: s} }
	num := func(n int) InstanceKey { return InstanceKey{Kind: IntKey, Int: n} }
	mod := func(name string, k ...InstanceKey) ModuleStep {
		return ModuleStep{Name: name, Key: append(k, InstanceKey{})[0]}
	}
	vpc := func(k InstanceKey) Address { return Address{Type: "aws_vpc", Name: "main", Key: k} }

	tests := map[string]Address{
		`aws_vpc.main`:                  vpc(InstanceKey{}),
		`aws_vpc.main[0]`:               vpc(num(0)),
		`aws_vpc.main["a"]`:             vpc(str("a")),
		`aws_vpc.main[""]`:              vpc(str("")),
		`aws_vpc.main["10.0.0.0/16"]`:   vpc(str("10.0.0.0/16")),
		`aws_vpc.main["a[0].b]c[d"]`:    vpc(str("a[0].b]c[d")),
		`aws_vpc.main["say \"hi\""]`:    vpc(str(`say "hi"`)),
		`aws_vpc.main["back\\"]`:        vpc(str(`back\`)),
		`aws_vpc.main["module.x.y"]`:    vpc(str("module.x.y")),
		`aws_vpc.main["a~1"]`:           vpc(str("a~1")),
		`aws_vpc.main["$${x} %%{y} $"]`: vpc(str("${x} %{y} $")),
		`aws_vpc.main["line\nbreak"]`:   vpc(str("line\nbreak")),
		`aws_vpc.main["é中😀 x"]`:         vpc(str("é中😀 x")),
		`aws_vpc.main["\u00e9"]`:        vpc(InstanceKey{Kind: StringKey, Str: "é", raw: `"\u00e9"`}),
		`aws_vpc.main["0"][0]`:          {Type: "aws_vpc", Name: "main", Key: str("0"), Echo: num(0)},
		`aws_vpc.main["a.b"][a.b]~2`: {
			Type: "aws_vpc", Name: "main", Key: str("a.b"), Echo: InstanceKey{Kind: BareKey, Str: "a.b"}, Copy: 2,
		},
		`aws_vpc.main[-1]`:           vpc(num(-1)),
		`aws_vpc.main[007]`:          vpc(InstanceKey{Kind: BareKey, Str: "007"}),
		`aws_vpc.main[*]`:            vpc(InstanceKey{Kind: BareKey, Str: "*"}),
		`aws_vpc.main~12`:            {Type: "aws_vpc", Name: "main", Copy: 12},
		`tv_aws_users.users`:         {Type: "tv_aws_users", Name: "users"},
		`data.aws_ami.this[1]`:       {Mode: Data, Type: "aws_ami", Name: "this", Key: num(1)},
		`module.a.data.aws_ami.x`:    {Module: []ModuleStep{mod("a")}, Mode: Data, Type: "aws_ami", Name: "x"},
		`module.module.aws_vpc.v`:    {Module: []ModuleStep{mod("module")}, Type: "aws_vpc", Name: "v"},
		`module.my-mod.aws_x.my-app`: {Module: []ModuleStep{mod("my-mod")}, Type: "aws_x", Name: "my-app"},
		`module.a["x.y/z"].module.b[2].aws_x.y["k"]~3`: {
			Module: []ModuleStep{mod("a", str("x.y/z")), mod("b", num(2))},
			Type:   "aws_x", Name: "y", Key: str("k"), Copy: 3,
		},
	}
	for in, want := range tests {
		got, err := ParseAddress(in)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n got %+v\nwant %+v", in, got, want)
		}
		if got.String() != in {
			t.Errorf("%s comes back as %s", in, got)
		}
	}
}

func TestParseAddressErrors(t *testing.T) {
	t.Parallel()
	for in, offset := range map[string]int{
		"":                          0,
		"aws_vpc":                   7,
		"aws_vpc.":                  8,
		".main":                     0,
		"module.a":                  8,
		"module.a.aws_vpc":          16,
		"module..aws_vpc.x":         7,
		"data.aws_ami":              12,
		"aws_vpc.main.id":           12,
		"aws_vpc.main[":             13,
		"aws_vpc.main[]":            13,
		"aws_vpc.main[0":            13,
		`aws_vpc.main["a]`:          13,
		`aws_vpc.main["a"`:          16,
		`aws_vpc.main["\x"]`:        13,
		`aws_vpc.main["\ud800"]`:    13,
		`aws_vpc.main["a"]["b"][0]`: 22,
		"aws_vpc.main~":             13,
		"aws_vpc.main~0":            13,
		"aws_vpc.main~01":           13,
		"aws_vpc.main~1~2":          14,
		"aws_vpc.main ":             12,
		"aws_vpc.main\n":            12,
		// Damaged by an old version of the reference; four are in the corpus
		"module.x.aws_security_group.this_0/0]": 34,
	} {
		a, err := ParseAddress(in)
		var bad *AddressError
		if !errors.As(err, &bad) {
			t.Errorf("%q parses as %+v", in, a)
		} else if bad.Offset != offset || bad.Input != in {
			t.Errorf("%q: %v, want offset %d", in, err, offset)
		}
	}
}

func TestAddressParts(t *testing.T) {
	t.Parallel()
	a, err := ParseAddress(`module.a["k"].module.b.tv_aws_x.y["z"][z]~4`)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.ModulePath(); got != `module.a["k"].module.b` {
		t.Errorf("module path = %s", got)
	}
	if got := a.Resource().String(); got != `module.a["k"].module.b.tv_aws_x.y` {
		t.Errorf("resource = %s", got)
	}
	if !a.IsPseudo() || a.Copy != 4 {
		t.Errorf("pseudo %v, copy %d", a.IsPseudo(), a.Copy)
	}
}

// corpusNames returns every node name in the golden cases and graph files, and
// the hand-written ones before them.
func corpusNames(t testing.TB) []string {
	t.Helper()
	n, err := NamesFromValue(decodeFixture(t, repoRoot, helperFixture).GetList("names"))
	if err != nil {
		t.Fatal(err)
	}
	return n.Slice()
}

func TestParseAddressOnCorpus(t *testing.T) {
	t.Parallel()
	names := corpusNames(t)
	last := 0
	for i, n := range names {
		if n == "aws_iam_group.of_services" { // the last hand-written one
			last = i
			break
		}
	}
	damaged := 0
	for _, name := range names[last:] {
		a, err := ParseAddress(name)
		switch {
		case err != nil && strings.HasSuffix(name, ".this_0/0]"):
			damaged++
		case err != nil:
			t.Error(err)
		case a.String() != name:
			t.Errorf("%s comes back as %s", name, a)
		case a.ModulePath() != ModuleAddress(name) || a.Resource().String() != WithoutOwnIndex(name):
			t.Errorf("%s: parser and reference disagree on its parts", name)
		}
	}
	t.Logf("%d names parsed, %d damaged ones refused", len(names)-last-damaged, damaged)
	if damaged != 4 || len(names)-last < 2300 {
		t.Errorf("%d names, %d damaged", len(names)-last, damaged)
	}
}

func FuzzParseAddress(f *testing.F) {
	for i, name := range corpusNames(f) {
		if i < 100 || i%20 == 0 {
			f.Add(name)
		}
	}
	f.Fuzz(func(t *testing.T, in string) {
		a, err := ParseAddress(in)
		if err != nil {
			return
		}
		if got := a.String(); got != in {
			t.Fatalf("%q comes back as %q", in, got)
		}
		// Rebuilt from the exported fields alone it is the same address, in
		// canonical spelling.
		clean := a
		clean.Key.raw, clean.Echo.raw = "", ""
		clean.Module = nil
		for _, m := range a.Module {
			m.Key.raw = ""
			clean.Module = append(clean.Module, m)
		}
		again, err := ParseAddress(clean.String())
		if err != nil {
			t.Fatalf("%q, canonical form of %q: %v", clean, in, err)
		}
		if !reflect.DeepEqual(again, clean) {
			t.Fatalf("%q\n is %+v\nthen %+v", in, clean, again)
		}
	})
}
