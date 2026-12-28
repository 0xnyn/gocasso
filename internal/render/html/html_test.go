package html_test

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

const goldenDir = "../../../testdata/render/html/"

var update = flag.Bool("update", false, //nolint:gochecknoglobals // a flag of the test binary
	"rewrite the files under testdata/render/html; review the change like one of behaviour")

// pageData is the part of the data that the tests look at.
type pageData struct {
	Title   string
	Planned bool
	Items   map[string]struct {
		Kind, Name, Label, Parent, From, To string
		Links, Edges, Children, Sources     []string
		Attrs                               map[string]any
		Instance                            *struct {
			Number, Total int
			DrawnOnly     bool
		}
		Badge *struct {
			Count    int
			Severity string
		}
	}
	Resources map[string]struct {
		Module, Type, Into string
		Items              []string
		Attrs              map[string]any
	}
	Overlays []struct {
		ID, Title string
		Alerts    int
		Facts     map[string][]struct {
			Label, Text string
			Value       any
		}
		Unknown map[string][]struct{ Label string }
		Missing []string
	}
}

const (
	openData = `<script type="application/json" id="ui-data">`
	openSVG  = `<main id="ui-graph" aria-label="Architecture diagram">` + "\n"
)

// between returns the text from one mark, which must be there once, to the next
// occurrence of the other.
func between(t *testing.T, page []byte, from, to string) []byte {
	t.Helper()
	if n := bytes.Count(page, []byte(from)); n != 1 {
		t.Fatalf("%q is in the page %d times", from, n)
	}
	_, rest, _ := bytes.Cut(page, []byte(from))
	part, _, ok := bytes.Cut(rest, []byte(to))
	if !ok {
		t.Fatalf("no %q after %q", to, from)
	}
	return part
}

func dataOf(t *testing.T, page []byte) pageData {
	t.Helper()
	var d pageData
	if err := json.Unmarshal(between(t, page, openData, "</script>"), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func render(t *testing.T, st *enrich.State, opt engine.PageOptions) []byte {
	t.Helper()
	p, _, err := engine.NewPage(t.Context(), st, opt)
	if err != nil {
		t.Fatal(err)
	}
	return renderWith(t, st, engine.RenderOptions{Page: p})
}

func renderWith(t *testing.T, st *enrich.State, opt engine.RenderOptions) []byte {
	t.Helper()
	opt.Formats = []string{"html"}
	opt.Footer = engine.Footer{Generator: "gocasso test", Timestamp: "2023-11-14 22:13:20 UTC", Source: "test"}
	r, err := engine.Render(t.Context(), st, opt)
	if err != nil {
		t.Fatal(err)
	}
	return r.Files["html"]
}

// small is a state as enrichment leaves it: a counted subnet, a database that
// was redrawn and copied, a merged log group, a resource that is not drawn.
func small(t *testing.T) *enrich.State {
	t.Helper()
	data, err := os.ReadFile(goldenDir + "small.tfdata.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	st, err := enrich.FromDict(v.(*graph.Dict))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func withFacts() engine.PageOptions {
	return engine.PageOptions{StateFile: goldenDir + "small.tfstate", FindingsFiles: []string{goldenDir + "small.sarif"}}
}

var long = regexp.MustCompile(`base64,[A-Za-z0-9+/=]{200,}`)

// digest replaces the fixed parts and the icons of a page by hashes.
func digest(t *testing.T, page []byte) []byte {
	t.Helper()
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b))[:16] }
	page = long.ReplaceAllFunc(page, func(b []byte) []byte { return []byte("base64," + hash(b)) })
	page = regexp.MustCompile(`(?s)(<style>).*?(</style>)`).ReplaceAll(page, []byte("${1}...${2}"))
	page = regexp.MustCompile(`(?s)(<script>).*?(</script>)`).ReplaceAll(page, []byte("${1}...${2}"))
	return regexp.MustCompile(`'sha256-[^']+'`).ReplaceAll(page, []byte("'sha256-...'"))
}

func TestGolden(t *testing.T) {
	t.Parallel()
	for name, page := range map[string][]byte{
		"small.html":     render(t, small(t), withFacts()),
		"sensitive.html": render(t, small(t), engine.PageOptions{ShowSensitive: true}),
	} {
		got := digest(t, page)
		if *update {
			if err := os.WriteFile(goldenDir+name, got, 0o644); err != nil { //nolint:gosec // a test file
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(goldenDir + name) //nolint:gosec // a test file
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s has changed; look at it and run with -update", name)
		}
	}
}

func TestDetails(t *testing.T) {
	t.Parallel()
	d := dataOf(t, render(t, small(t), withFacts()))
	ids := map[string]string{}
	for id, it := range d.Items {
		ids[it.Name] = id
	}
	db := d.Items[ids["aws_rds_postgres.main~2"]]
	if !slices.Equal(db.Sources, []string{"aws_db_instance.main"}) || db.Instance == nil || db.Instance.Number != 2 || db.Instance.Total != 2 || !db.Instance.DrawnOnly {
		t.Errorf("database: %+v %+v", db, db.Instance)
	}
	if db.Badge == nil || db.Badge.Count != 1 || db.Badge.Severity != "HIGH" {
		t.Errorf("badge: %+v", db.Badge)
	}
	subnet := d.Items[ids["aws_subnet.p[1]~2"]]
	if !slices.Equal(subnet.Sources, []string{"aws_subnet.p[1]"}) || subnet.Instance == nil || subnet.Instance.DrawnOnly {
		t.Errorf("subnet: %+v", subnet)
	}
	if got := d.Items[ids["aws_cloudwatch_log_group.cloudwatch"]].Sources; !slices.Equal(got, []string{"aws_cloudwatch_log_group.a", "aws_cloudwatch_log_group.b"}) {
		t.Errorf("merged: %q", got)
	}
	attrs := d.Resources["aws_db_instance.main"].Attrs
	for key, want := range map[string]any{
		"password": redact.Placeholder, "arn": "Computed (known after apply)", "multi_az": true, "engine": "postgres",
	} {
		if attrs[key] != want {
			t.Errorf("%s = %v, want %v", key, attrs[key], want)
		}
	}
	if r := d.Resources["aws_iam_policy.hidden"]; r.Type != "aws_iam_policy" || r.Items != nil {
		t.Errorf("not drawn: %+v", r)
	}
	if len(d.Overlays) != 2 || d.Overlays[0].ID != "deployed" || d.Overlays[1].ID != "findings" || d.Overlays[1].Alerts != 1 {
		t.Fatalf("overlays: %+v", d.Overlays)
	}
	o := d.Overlays[0]
	if f := o.Facts["aws_subnet.p[1]"]; len(f) != 1 || f[0].Value != "subnet-1" {
		t.Errorf("deployed values of a counted resource: %+v", f)
	}
	if _, ok := o.Unknown["aws_s3_bucket.gone"]; !ok || len(o.Unknown) != 1 || !slices.Equal(o.Missing, []string{"aws_cloudwatch_log_group.b", "aws_iam_policy.hidden", "aws_instance.app"}) {
		t.Errorf("drift: %+v, %q", o.Unknown, o.Missing)
	}
}

// secret has characters that every encoding writes differently.
const secret = `hunter2/"do\not&<show>`

func zipped(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := z.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// leaks looks for a secret in a page: as text in any spelling, in base64 at any
// offset, and inside everything in the page that decodes, gzip included.
func leaks(page []byte, secret string, planted ...string) []string {
	var found []string
	quoted, _ := json.Marshal(secret) //nolint:errchkjson // a string
	inner := strings.Trim(string(quoted), `"`)
	forms := append([]string{secret, inner, strings.NewReplacer(`\`, `\\`).Replace(inner), "hunter2"}, planted...)
	for shift := range 3 {
		b := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("x", shift) + secret))
		forms = append(forms, b[4:len(b)-4]) // the ends depend on the neighbours
	}
	for _, f := range forms {
		if bytes.Contains(page, []byte(f)) {
			found = append(found, f)
		}
	}
	for _, token := range regexp.MustCompile(`[A-Za-z0-9+/_-]{12,}={0,2}`).FindAll(long.ReplaceAll(page, nil), -1) {
		if s, ok := redact.Decode(string(token)); ok && strings.Contains(s, "hunter2") {
			found = append(found, string(token))
		}
	}
	return found
}

// plant puts a secret wherever one has been seen in plans: marked, under a
// telling name, encoded in scripts, copied into other attributes.
func plant(t *testing.T, st *enrich.State) []string {
	t.Helper()
	script := "#!/bin/sh\nexport DB=" + secret + "\n"
	b64, gz := base64.StdEncoding.EncodeToString([]byte(script)), zipped(t, script)
	env, err := json.Marshal([]any{map[string]any{"environment": []any{map[string]string{"name": "DB", "value": secret}}}})
	if err != nil {
		t.Fatal(err)
	}
	s := graph.Str(secret)
	for _, attrs := range []*graph.Dict{
		st.Plan.GetList("resource_changes").Items[0].(*graph.Dict).GetDict("change").GetDict("after"),
		st.OriginalMeta.GetDict("aws_db_instance.main"), st.Meta.GetDict("aws_rds_postgres.main~1"),
	} {
		attrs.Set("password", s)
	}
	for _, attrs := range []*graph.Dict{st.OriginalMeta.GetDict("aws_instance.app"), st.Meta.GetDict("aws_instance.app")} {
		attrs.Set("user_data", graph.Str(b64))
		attrs.Set("user_data_base64", graph.Str(gz))
		attrs.Set("notes", graph.Str("run with "+b64+" or "+gz))
		attrs.Set("container_definitions", graph.Str(env))
		attrs.Set("api_token", s)
		attrs.Set("nested", graph.NewList(graph.Str(graph.PyRepr(graph.NewList(s)))))
		attrs.Set("name", s) // shown as the label with --use-resource-names
	}
	return []string{b64, gz}
}

// TestSecretsStayOut is the test for KW-77: a secret does not reach the bytes of
// the page in any form.
func TestSecretsStayOut(t *testing.T) {
	t.Parallel()
	for _, names := range []engine.Names{engine.PrettyNames, engine.ResourceNames} {
		st := small(t)
		planted := plant(t, st)
		page := renderWith(t, st, engine.RenderOptions{Names: names})
		if found := leaks(page, secret, planted...); len(found) > 0 {
			t.Errorf("the page has the secret: %q", found)
		}
		for _, other := range []string{"planned-password", "IyEvYmluL3NoCmVjaG8", "echo hello world", "ui-notice\" role"} {
			if bytes.Contains(page, []byte(other)) {
				t.Errorf("the page has %q", other)
			}
		}
	}
}

// The same for deployed values, and for a secret known only from the state that
// the plan has a copy of.
func TestStateSecretsStayOut(t *testing.T) {
	t.Parallel()
	st := small(t)
	st.OriginalMeta.GetDict("aws_instance.app").Set("notes", graph.Str("uses deployed-password"))
	page := render(t, st, withFacts())
	if bytes.Contains(page, []byte("deployed-password")) || !bytes.Contains(page, []byte("arn:aws:rds:eu-west-1:123456789012:db:main")) {
		t.Error("wrong deployed values")
	}
}

// The opposite: the search above finds what is there, and the page says so.
func TestShowSensitive(t *testing.T) {
	t.Parallel()
	st := small(t)
	plant(t, st)
	page := render(t, st, engine.PageOptions{ShowSensitive: true, StateFile: goldenDir + "small.tfstate"})
	if len(leaks(page, secret)) < 2 {
		t.Error("the secret is not shown")
	}
	for _, want := range []string{`<div id="ui-notice" role="alert">This page shows sensitive values`, "deployed-password", `#!/bin/sh\nexport DB=hunter2`} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// Text from the input is never markup. The title in small.tfdata.json tries to
// end the script, a tag has a line separator.
func TestInjection(t *testing.T) {
	t.Parallel()
	page := render(t, small(t), withFacts())
	if bytes.Contains(page, []byte("<script>alert")) || bytes.Contains(page, []byte("<b>data")) || bytes.Contains(page, []byte("Not <enc")) {
		t.Error("the page has markup from its input")
	}
	if n := bytes.Count(page, []byte("</script>")); n != 3 {
		t.Errorf("%d script elements end", n)
	}
	raw := between(t, page, openData, "</script>")
	if bytes.ContainsAny(raw, "<>&\u2028\u2029") {
		t.Error("the data has characters that HTML or old JavaScript read differently")
	}
	d := dataOf(t, page)
	if tags, _ := d.Resources["aws_db_instance.main"].Attrs["tags"].(map[string]any); tags["team"] != "<b>data</b> & \u2028 more" {
		t.Errorf("a value has changed: %q", tags)
	}
	st := small(t)
	st.Annotations.Set("title", graph.Str("{{DATA}} {{SVG}}"))
	if d := dataOf(t, render(t, st, engine.PageOptions{})); d.Title != "{{DATA}} {{SVG}}" {
		t.Errorf("a placeholder in the title became %.80q", d.Title)
	}
}

// The policy allows the scripts and styles in the page by their hash, and there
// is nothing that it would block.
func TestPolicy(t *testing.T) {
	t.Parallel()
	page := render(t, small(t), engine.PageOptions{})
	policy := string(between(t, page, `<meta http-equiv="Content-Security-Policy" content="`, `">`))
	if !strings.HasPrefix(policy, "default-src 'none'; img-src data:; ") || strings.Contains(policy, "unsafe") {
		t.Errorf("policy: %s", policy)
	}
	parts := regexp.MustCompile(`(?s)<(?:style|script)>(.*?)</(?:style|script)>`).FindAllSubmatch(page, -1)
	if len(parts) != 3 {
		t.Fatalf("%d parts", len(parts))
	}
	for _, m := range parts {
		sum := sha256.Sum256(m[1])
		if !strings.Contains(policy, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
			t.Errorf("the policy blocks %.60q", m[1])
		}
	}
	markup := regexp.MustCompile(`(?s)<(style|script)[^>]*>.*?</(style|script)>`).ReplaceAll(page, nil)
	if m := regexp.MustCompile(`<[^>]*\s(on[a-z]+|style)=`).Find(markup); m != nil {
		t.Errorf("an attribute that the policy blocks: %s", m)
	}
	for _, m := range regexp.MustCompile(`(?:src|href)="([^"]{0,12})`).FindAllSubmatch(markup, -1) {
		if s := string(m[1]); !strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "data:") {
			t.Errorf("the page loads %s", s)
		}
	}
	if !bytes.Contains(page, []byte("Copyright 2010-2023 Mike Bostock")) || !bytes.Contains(page, []byte("Permission to use, copy, modify")) {
		t.Error("the licence of D3 is missing")
	}
}

// checkPage checks the SVG in a page against its data: the same ids, and only
// references that exist.
func checkPage(t *testing.T, page []byte) pageData {
	t.Helper()
	d := dataOf(t, page)
	drawn := map[string]bool{}
	x := xml.NewDecoder(bytes.NewReader(long.ReplaceAll(between(t, page, openSVG, "</main>"), nil)))
	for {
		token, err := x.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		el, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		var id, class string
		for _, a := range el.Attr {
			switch a.Name.Local {
			case "id":
				id = a.Value
			case "class":
				class = a.Value
			}
		}
		if class == "node" || class == "edge" || class == "cluster" {
			drawn[strings.TrimSuffix(strings.TrimSuffix(id, "-title"), "-label")] = true
		}
		if strings.HasPrefix(id, "ui-") {
			t.Errorf("the id %s belongs to the page", id)
		}
	}
	for id := range drawn {
		if _, ok := d.Items[id]; !ok {
			t.Errorf("%s is drawn, but has no data", id)
		}
	}
	for id, it := range d.Items {
		if !drawn[id] {
			t.Errorf("%s has data, but is not drawn", id)
		}
		for _, ref := range slices.Concat(it.Links, it.Edges, it.Children, []string{it.Parent, it.From, it.To}) {
			if _, ok := d.Items[ref]; !ok && ref != "" {
				t.Errorf("%s refers to %s", id, ref)
			}
		}
		for _, a := range it.Sources {
			if !slices.Contains(d.Resources[a].Items, id) {
				t.Errorf("%s shows %s, but not the reverse", id, a)
			}
		}
	}
	for a, r := range d.Resources {
		for _, id := range r.Items {
			if !slices.Contains(d.Items[id].Sources, a) {
				t.Errorf("%s is shown by %s, but not the reverse", a, id)
			}
		}
	}
	return d
}

// texts returns all strings in a decoded value.
func texts(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, texts(x)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, k := range slices.Sorted(maps.Keys(v)) {
			out = append(out, texts(v[k])...)
		}
		return out
	}
	return nil
}

// marked returns the strings that a mask marks.
func marked(v, mask graph.Value) []string {
	if mask == graph.Bool(true) {
		if s, ok := v.(graph.Str); ok {
			return []string{string(s)}
		}
	}
	m, isDict := mask.(*graph.Dict)
	if d, ok := v.(*graph.Dict); ok && isDict {
		var out []string
		for k, x := range d.All() {
			out = append(out, marked(x, m.Get(k))...)
		}
		return out
	}
	return nil
}

// TestAllGoldenStates makes the page of all 41 golden cases, with the findings
// for those that have some.
func TestAllGoldenStates(t *testing.T) {
	if testing.Short() {
		t.Skip("draws every golden case")
	}
	t.Parallel()
	cases, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range cases {
		if !strings.HasPrefix(c.Name, "golden/") {
			continue
		}
		n++
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			st, err := c.State()
			if err != nil {
				t.Fatal(err)
			}
			var opt engine.PageOptions
			if c.Name == "golden/aws/wordpress" {
				opt.FindingsFiles = []string{filepath.Join("../../../testdata/overlay", "scan-trivy-wordpress.json")}
			}
			page := render(t, st, opt)
			d := checkPage(t, page)
			for address := range overlay.PlanMarks(st) {
				if _, ok := d.Resources[address]; !ok && !strings.Contains(address, "data.") {
					t.Errorf("%s is in the plan, but not in the page", address)
				}
			}
			var shown []string
			for _, r := range d.Resources {
				shown = append(shown, texts(r.Attrs)...)
			}
			for _, it := range d.Items {
				shown = append(shown, texts(it.Attrs)...)
			}
			for _, v := range st.Plan.GetList("resource_changes").Items {
				change := v.(*graph.Dict).GetDict("change")
				for _, s := range marked(change.Get("after"), change.Get("after_sensitive")) {
					if len(s) >= 6 && slices.ContainsFunc(shown, func(x string) bool { return strings.Contains(x, s) }) {
						t.Errorf("the page has the sensitive value %q", s)
					}
				}
			}
			if !bytes.Equal(page, render(t, st, opt)) {
				t.Error("the second page differs")
			}
		})
	}
	if n != 41 {
		t.Errorf("%d golden cases", n)
	}
}

// A graph file makes a page too: it has no attributes, but names, arrows and
// whatever overlays know.
func TestGraphFile(t *testing.T) {
	t.Parallel()
	st, err := engine.LoadGraph("../../../testdata/graphs/gallery/aws-eks-karpenter.tvg.json", engine.GraphOptions{})
	if err != nil {
		t.Fatal(err)
	}
	d := checkPage(t, render(t, st, engine.PageOptions{}))
	if d.Planned || len(d.Resources) == 0 {
		t.Errorf("planned %v, %d resources", d.Planned, len(d.Resources))
	}
}
