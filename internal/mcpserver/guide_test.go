package mcpserver

import (
	"encoding/json"
	"errors"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/assets/skill"
	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/validate"
)

func skillFile(t *testing.T, name string) string {
	t.Helper()
	data, err := skill.Read(name)
	must(t, err)
	return string(data)
}

func parseGraph(t *testing.T, text string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(text))
	must(t, err)
	d, ok := v.(*graph.Dict)
	if !ok {
		t.Fatalf("%s is no object", text)
	}
	return d
}

// guideReply is the default reply as a client gets it.
type guideReply struct {
	Rules     string
	Examples  map[string]map[string][]string
	NodeTypes []string `json:"node_types"`
	Gallery   []entry
	Patterns  []entry
	Setup     setup
	NextStep  string `json:"next_step"`
}

// test_diagram_guide and those after it.
func TestDiagramGuide(t *testing.T) {
	t.Parallel()
	c := connect(t, newServer(t, nil), true, nil)
	for provider, want := range map[string]struct {
		first           string
		types, detail   []string
		gallery, others int
		zones           string
		size            int
	}{
		"aws": {
			"three-tier-web",
			[]string{"aws_ecs_fargate", "tv_aws_rds_sqlserver", "tv_aws_users", "aws_alb"},
			[]string{"tv_aws_az", "aws_nat_gateway", "aws_internet_gateway", "tv_aws_internet"},
			21, 17, "numbered copy in each zone's subnet", 38_000,
		},
		"azure": {
			"azure-three-tier",
			[]string{"azurerm_function_app", "tv_azurerm_users", "azuread_group", "tv_azure_onprem"},
			[]string{"azurerm_virtual_network", "azurerm_subnet", "tv_azurerm_zone", "azurerm_nat_gateway"},
			19, 3, "tv_azurerm_zone boxes", 30_000,
		},
		"gcp": {
			"gcp-three-tier",
			[]string{"google_cloud_run_service", "tv_gcp_users_icon", "tv_google_sql_postgres"},
			[]string{"google_compute_network", "tv_gcp_region", "google_compute_subnetwork", "tv_gcp_zone", "google_compute_router_nat"},
			19, 6, "tv_gcp_zone boxes", 32_000,
		},
	} {
		res := call(t, c, "diagram_guide", fields{"provider": " " + strings.ToUpper(provider)})
		if n := len(textIn(t, res)); n > want.size {
			t.Errorf("%s: the reply has %d bytes, more than %d", provider, n, want.size)
		} else {
			t.Logf("%s: %d bytes", provider, n)
		}
		g := decode[guideReply](t, res)
		if len(g.Examples) != 2 || len(g.Gallery) != want.gallery || len(g.Patterns) != want.others {
			t.Errorf("%s: %d examples, %d designs, %d patterns", provider, len(g.Examples), len(g.Gallery), len(g.Patterns))
		}
		if i := strings.Index(textIn(t, res), `"examples":{"`+want.first); i < 0 {
			t.Errorf("%s: %s is not the first example", provider, want.first)
		}
		for _, kind := range want.types {
			if !slices.Contains(g.NodeTypes, kind) {
				t.Errorf("%s: no type %s", provider, kind)
			}
		}
		if slices.Contains(g.NodeTypes, "aws_nlb") {
			t.Error("an old name is listed")
		}
		var used []string
		for node, targets := range g.Examples[want.first] {
			for _, n := range append(targets, node) {
				used = append(used, graph.TypeOf(n))
			}
		}
		for _, kind := range want.detail {
			if !slices.Contains(used, kind) {
				t.Errorf("%s: the first example has no %s", provider, kind)
			}
		}
		if !strings.Contains(g.NextStep, want.zones) {
			t.Errorf("%s: next_step = %q", provider, g.NextStep)
		}
		// The rules are those of this cloud, without what is for readers.
		for other, label := range map[string]string{"aws": "- AWS: ", "azure": "- Azure: ", "gcp": "- GCP: "} {
			if strings.Contains(g.Rules, label) != (other == provider) {
				t.Errorf("%s: rules for %s", provider, other)
			}
		}
		if strings.Contains(g.Rules, "guide: skip") || strings.Contains(g.Rules, "## Examples") || !strings.Contains(g.Rules, "## Drawn as written") {
			t.Errorf("%s: sections of the rules", provider)
		}
	}
	wantError(t, call(t, c, "diagram_guide", fields{"provider": "ibm"}), "Unknown provider 'ibm'. Use one of: aws, azure, gcp.")
	wantError(t, call(t, c, "diagram_guide", fields{"provider": "aws", "pattern": "nope"}), "Available: aws-api-gateway-lambda")
	wantError(t, call(t, c, "diagram_guide", fields{"provider": "aws", "example": "gcp-gke"}), "Available: three-tier-web")
}

func TestSetup(t *testing.T) {
	t.Parallel()
	s := newServer(t, nil)
	have := map[string]bool{}
	s.lookPath = func(name string) (string, error) {
		if have[name] {
			return "/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	if got := s.setup(); !got.ReadyForGraphs || got.ReadyForTerraform || len(got.Install) != 2 || got.Git == "ok" {
		t.Errorf("nothing installed: %+v", got)
	}
	have["tofu"], have["git"] = true, true
	if got := s.setup(); !got.ReadyForTerraform || got.Terraform != "ok (tofu)" || got.Git != "ok" || got.Install != nil {
		t.Errorf("with OpenTofu: %+v", got)
	}
}

// test_diagram_guide_example_renders_as_the_gallery_does: a design with its
// arguments draws without a warning. gcp-gke is also the name of a pattern.
func TestGuideExampleDraws(t *testing.T) {
	t.Parallel()
	c := connect(t, newServer(t, nil), true, nil)
	for provider, name := range map[string]string{"aws": "aws-ecs-fargate-api", "azure": "azure-hybrid-expressroute", "gcp": "gcp-gke"} {
		got := decode[struct {
			Graph           json.RawMessage
			RenderGraphArgs map[string]json.RawMessage `json:"render_graph_args"`
		}](t, call(t, c, "diagram_guide", fields{"provider": provider, "example": name}))
		if keys := slices.Sorted(maps.Keys(got.RenderGraphArgs)); !slices.Equal(keys, []string{"attributes", "edge_labels", "flows", "title"}) {
			t.Errorf("%s: arguments %v", name, keys)
		}
		if graph.PyRepr(parseGraph(t, string(got.Graph))) != graph.PyRepr(parseGraph(t, skillFile(t, "examples/gallery/"+name+graphEnding))) {
			t.Errorf("%s: another graph", name)
		}
		args := fields{"graph": got.Graph}
		for k, v := range got.RenderGraphArgs {
			args[k] = v
		}
		if d := decode[diagram](t, call(t, c, "render_graph", args)); len(d.Warnings) > 0 || d.Files["annotations"] == "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	pattern := decode[patternResult](t, call(t, c, "diagram_guide", fields{"provider": "gcp", "pattern": "gcp-gke"}))
	if pattern.Pattern != "gcp-gke" || pattern.Description == "" || len(pattern.Graph) == 0 {
		t.Errorf("pattern = %+v", pattern)
	}
}

// ── The skill itself, after test_skill.py ──

func TestSkillFrontmatter(t *testing.T) {
	t.Parallel()
	_, rest, _ := strings.Cut(skillFile(t, "SKILL.md"), "---\n")
	head, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatal("SKILL.md has no frontmatter")
	}
	v, err := annot.DecodeYAML([]byte(head))
	must(t, err)
	d := v.(*graph.Dict)
	if name, _ := d.GetStr("name"); name != skill.Name || !regexp.MustCompile(`^[a-z0-9-]+$`).MatchString(name) {
		t.Errorf("name = %q", name)
	}
	about, _ := d.GetStr("description")
	if len(about) == 0 || len(about) > 1024 {
		t.Errorf("the description has %d characters", len(about))
	}
	for _, phrase := range []string{"AWS", "Azure", "Google Cloud", "Lambda", "Mermaid", "never say"} {
		if !strings.Contains(about, phrase) {
			t.Errorf("the description does not mention %q", phrase)
		}
	}
	if version, _ := d.GetDict("metadata").GetStr("version"); version != skill.VersionPlaceholder {
		t.Errorf("version = %q; tools/manifestgen fills it in", version)
	}
}

func TestSkillExamples(t *testing.T) {
	t.Parallel()
	block := regexp.MustCompile("(?s)```json\n(.*?)```")
	for _, page := range []string{"SKILL.md", "references/graph-format.md"} {
		for _, m := range block.FindAllStringSubmatch(skillFile(t, page), -1) {
			if r := engine.CheckGraph(parseGraph(t, m[1]), nil, graph.DefaultLimits()); !r.OK() || len(r.Warnings) > 0 {
				t.Errorf("%s: %s", page, r.Text())
			}
		}
	}
	files, err := skill.Files()
	must(t, err)
	module := regexp.MustCompile(`^module\.|\[`)
	for _, folder := range []string{"gallery", "patterns"} {
		var list []entry
		must(t, json.Unmarshal([]byte(skillFile(t, "examples/"+folder+"/index.json")), &list))
		want := []string{"examples/" + folder + "/index.json"}
		for _, e := range list {
			want = append(want, "examples/"+folder+"/"+e.Name+graphEnding)
			d := parseGraph(t, skillFile(t, "examples/"+folder+"/"+e.Name+graphEnding))
			// Also what a drawing would leave out.
			if r := engine.CheckGraph(d, nil, graph.DefaultLimits()); !r.OK() || len(r.Warnings) > 0 {
				t.Errorf("%s: %s", e.Name, r.Text())
			}
			g, err := graph.FromValue(d)
			must(t, err)
			if p, err := graph.ProviderOfGraph(g); err != nil || string(p) != e.Provider {
				t.Errorf("%s is of %s, listed as %s (%v)", e.Name, p, e.Provider, err)
			}
			if folder == "gallery" {
				want = append(want, "examples/gallery/"+e.Name+annotationsEnding)
				if text := skillFile(t, "examples/gallery/"+e.Name+annotationsEnding); strings.Contains(text, "terravision draw") {
					t.Errorf("%s names another program", e.Name)
				}
			} else if slices.ContainsFunc(g.Keys(), module.MatchString) {
				t.Errorf("%s has module addresses", e.Name)
			}
		}
		got := slices.DeleteFunc(slices.Clone(files), func(f string) bool { return path.Dir(f) != "examples/"+folder })
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("the files of %s are not those in its index:\n%v\n%v", folder, got, want)
		}
	}
	for _, name := range []string{"", "nope", "../skill.go", "examples/gallery/nope.tvg.json", "examples/gallery/../../../skill.go"} {
		if _, err := skill.Read(name); err == nil {
			t.Errorf("Read(%q) gives no error", name)
		}
	}
}

func TestSkillLinksAndNumbers(t *testing.T) {
	t.Parallel()
	files, err := skill.Files()
	must(t, err)
	link := regexp.MustCompile(`\]\(([^)#]+)\)`)
	for _, page := range files {
		if !strings.HasSuffix(page, ".md") {
			continue
		}
		for _, m := range link.FindAllStringSubmatch(skillFile(t, page), -1) {
			if to := path.Join(path.Dir(page), m[1]); !strings.Contains(m[1], "://") && !slices.Contains(files, to) {
				t.Errorf("%s links to %s, which is not there", page, to)
			}
		}
	}
	count := func(folder string) (n int) {
		for _, f := range files {
			if strings.HasPrefix(f, "examples/"+folder+"/") && strings.HasSuffix(f, graphEnding) {
				n++
			}
		}
		return n
	}
	if count("gallery") != 59 || count("patterns") != 26 {
		t.Errorf("%d designs and %d patterns; SKILL.md and graph-format.md say 59 and 26", count("gallery"), count("patterns"))
	}
}

// Every type that the instructions name exists under this name.
func TestSkillNamesRealTypes(t *testing.T) {
	t.Parallel()
	named := regexp.MustCompile(`\b(?:tv_|aws_|azurerm_|azuread_|google_)[a-z0-9_]*[a-z0-9]\b`)
	notTypes := []string{"aws_db_instance"} // drawn, but with a generic icon
	pages := map[string]string{
		"SKILL.md": skillFile(t, "SKILL.md"), "graph-format.md": skillFile(t, "references/graph-format.md"),
		"instructions": instructions, "graph": graphDoc, "flows": flowsDoc, "edge_labels": edgeLabelsDoc, "attributes": attributesDoc,
	}
	for page, text := range pages {
		for _, kind := range named.FindAllString(text, -1) {
			d := &graph.Dict{}
			d.Set(kind+".x", graph.NewList())
			for _, w := range validate.Graph(d).Warnings {
				if !slices.Contains(notTypes, kind) && (strings.Contains(w, "Unknown type") || strings.Contains(w, "is an old name")) {
					t.Errorf("%s: %s", page, w)
				}
			}
		}
	}
}

// The lists in graph-format.md are those the drawing rules use.
func TestGraphFormatMatchesTheRules(t *testing.T) {
	t.Parallel()
	page := skillFile(t, "references/graph-format.md")
	_, containers, _ := strings.Cut(page, "**Connections and containment.**")
	containers, _, _ = strings.Cut(containers, "\n3. ")
	_, external, _ := strings.Cut(page, "5. **External actors**")
	external, _, _ = strings.Cut(external, "\n6. ")
	_, shared, _ := strings.Cut(page, "**Shared services have no arrows**")
	shared, _, _ = strings.Cut(shared, "\n- **Arrows to a container")
	for _, provider := range rules.Names() {
		p, err := rules.Lookup(provider)
		must(t, err)
		for _, kind := range p.Tables.GroupNodes {
			// The invented group boxes of GCP that no graph needs are left out, as
			// is the old name of tv_aws_az.
			if strings.HasPrefix(kind, "tv_gcp_") || kind == "aws_az" {
				continue
			}
			if !strings.Contains(containers, "`"+kind+"`") && !strings.Contains(external, "`"+kind+"`") {
				t.Errorf("the container %s is not listed", kind)
			}
		}
		for _, kind := range p.Tables.SharedServices {
			if kind != "aws_secretsmanager" && !strings.Contains(shared, "`"+kind+"`") { // no such type exists
				t.Errorf("the shared service %s is not listed", kind)
			}
		}
	}
}

// The schema accepts the addresses that the validator accepts.
func TestSchemaMatchesTheValidator(t *testing.T) {
	t.Parallel()
	var schema struct {
		Defs struct {
			NodeAddress struct{ Pattern string } `json:"nodeAddress"`
		} `json:"$defs"`
	}
	must(t, json.Unmarshal([]byte(skillFile(t, "references/graph.schema.json")), &schema))
	pattern := regexp.MustCompile(schema.Defs.NodeAddress.Pattern)
	for _, address := range []string{
		"aws_s3_bucket.a", "tv_blank.empty~1", `module.az1_subnets["data-1"].aws_subnet.this`,
		`module.lb.aws_lb_target_group.default["default"][default]~1`, "module.a.module.b[0].aws_vpc.main", "x.y",
		"Foo.bar", "aws_s3_bucket.my.bucket", "aws-s3.x", "aws_s3_bucket.a b", "aws_s3_bucket", ".x", "aws_vpc.", "aws_vpc.a~", "aws_vpc.a~1~2", "",
	} {
		d := &graph.Dict{}
		d.Set(address, graph.NewList())
		if ok := validate.Graph(d).OK(); ok != pattern.MatchString(address) {
			t.Errorf("%q: the validator says %t, the schema %t", address, ok, !ok)
		}
	}
}
