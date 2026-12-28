package redact

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

const secret = `hunter2/"do\not&show`

func parse(t *testing.T, s string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

func show(v graph.Value) string {
	return string(graph.EncodeJSON(v, graph.JSONFormat{Compact: true, Unicode: true}))
}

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

func TestAttributes(t *testing.T) {
	t.Parallel()
	tests := map[string]struct{ attrs, mask, want string }{
		"marked":            {`{"a":"x","b":"y"}`, `{"a":true}`, `{"a":"(sensitive)","b":"y"}`},
		"marked number":     {`{"a":5432,"b":true}`, `{"a":true,"b":true}`, `{"a":"(sensitive)","b":"(sensitive)"}`},
		"marked inside":     {`{"a":[{"b":"x","c":"y"},{"b":"z"}]}`, `{"a":[{"b":true},{}]}`, `{"a":[{"b":"(sensitive)","c":"y"},{"b":"z"}]}`},
		"all marked":        {`{"a":"x"}`, `true`, ``},
		"by name":           {`{"password":"x","apiKey":"x","DB-TOKEN":"x","PrivateKeyPem":"x","sas":"x","name":"x"}`, `{}`, `{"password":"(sensitive)","apiKey":"(sensitive)","DB-TOKEN":"(sensitive)","PrivateKeyPem":"(sensitive)","sas":"(sensitive)","name":"x"}`},
		"nothing to hide":   {`{"password":null,"token":"","secrets":[],"use_secret":true,"token":"${var.token}"}`, `{}`, `{"password":null,"token":"${var.token}","secrets":[],"use_secret":true}`},
		"about secrets":     {`{"password_policy":{"minimum_length":8},"token_ttl":3600,"password_wo_version":1}`, `{}`, `{"password_policy":{"minimum_length":8},"token_ttl":3600,"password_wo_version":1}`},
		"arn":               {`{"secret_arn":"arn:aws:secretsmanager:eu-west-1:123456789012:secret:db-AbCdEf"}`, `{}`, `{"secret_arn":"arn:aws:secretsmanager:eu-west-1:123456789012:secret:db-AbCdEf"}`},
		"disaster":          {`{"disaster_recovery":"on","sasl":"scram"}`, `{}`, `{"disaster_recovery":"on","sasl":"scram"}`},
		"scripts":           {`{"user_data":"IyEvYmluL3No","custom_data":"x","metadata":{"startup-script":"x"}}`, `{}`, `{"user_data":"(sensitive)","custom_data":"(sensitive)","metadata":{"startup-script":"(sensitive)"}}`},
		"environment":       {`{"environment":[{"name":"DB_PASSWORD","value":"x"},{"name":"MODE","value":"x"}]}`, `{}`, `{"environment":[{"name":"DB_PASSWORD","value":"(sensitive)"},{"name":"MODE","value":"x"}]}`},
		"container in JSON": {`{"container_definitions":"[{\"environment\":[{\"name\":\"API_TOKEN\",\"value\":\"x\"}]}]"}`, `{}`, `{"container_definitions":"[{\"environment\":[{\"name\":\"API_TOKEN\",\"value\":\"(sensitive)\"}]}]"}`},
		"Python text":       {`{"variables":"[{'variables': {'DB_PASSWORD': 'x', 'MODE': 'y'}}]"}`, `{}`, `{"variables":"[{'variables': {'DB_PASSWORD': '(sensitive)', 'MODE': 'y'}}]"}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var r Redactor
			mask, err := graph.DecodeJSON([]byte(tt.mask))
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if want == "" {
				want = `{"a":"(sensitive)"}`
			}
			if got := show(r.Attributes(parse(t, tt.attrs), mask)); got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// In the shape of the source a marked part hides the whole attribute, as the
// mask may not fit.
func TestLoose(t *testing.T) {
	t.Parallel()
	var r Redactor
	got := show(r.Loose(parse(t, `{"disk":{"key":"x"},"b":"y","c":[1]}`), parse(t, `{"disk":[{"key":true}],"c":[false]}`)))
	if want := `{"disk":"(sensitive)","b":"y","c":[1]}`; got != want {
		t.Errorf("got %s", got)
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	keep := []string{
		"", "plain text", "${var.db_password}", `{"Action":["secretsmanager:GetSecretValue","ssm:GetParameter"],"Resource":"*"}`,
		"arn:aws:secretsmanager:eu-west-1:123456789012:secret:x", `{ "a" : 1 }`, "token == \"\"", "https://example.com/a?b=c",
		"IyEvYmluL2Jhc2gKZWNobyBoZWxsbwo=", "aws_security_group.allow_everything_from_anywhere", "secret_string = ${var.x}", "require_token=true",
	}
	for _, s := range keep {
		var r Redactor
		if got := r.Text(s); got != s {
			t.Errorf("changed %q to %q", s, got)
		}
	}
	hide := map[string]string{ //nolint:gosec // made up
		"export DB_PASSWORD=x9; run":                "export DB_PASSWORD=(sensitive); run",
		`password = "a b"`:                          `password = (sensitive)`,
		"token: abc":                                "token: (sensitive)",
		"mysql --password x9 -h db":                 "mysql --password (sensitive) -h db",
		"postgres://app:x9@db:5432/app":             "postgres://app:(sensitive)@db:5432/app",
		"a -----BEGIN RSA PRIVATE KEY-----\nMII":    "(sensitive)",
		"use ghp_abcdefghijklmnopqrstuvwxyz0123456": "use (sensitive)",
		"Server=db;Password=x9;Database=a":          "Server=db;Password=(sensitive);Database=a",
	}
	for s, want := range hide {
		var r Redactor
		if got := r.Text(s); got != want {
			t.Errorf("%q became %q, want %q", s, got, want)
		}
	}
	b64 := base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\nexport DB_PASSWORD=x9\n"))
	for _, s := range []string{b64, "Basic " + b64, zipped(t, "DB_PASSWORD=x9"), base64.StdEncoding.EncodeToString([]byte(b64))} {
		var r Redactor
		if got := r.Text(s); strings.Contains(got, b64) || !strings.Contains(got, Placeholder) {
			t.Errorf("%q became %q", s, got)
		}
	}
}

// A secret that Terraform marks in one place is found in all others, however it
// is written there.
func TestLearn(t *testing.T) {
	t.Parallel()
	var r Redactor
	r.Learn(parse(t, `{"a":{"b":["`+strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(secret)+`"]},"c":"free","d":"abc"}`), parse(t, `{"a":{"b":[true]},"d":true}`))
	long := strings.Repeat("some words before it ", 9) + secret + strings.Repeat(" and some behind", 9)
	encoded := base64.StdEncoding.EncodeToString([]byte(long))
	var lines strings.Builder
	for i := 0; i < len(encoded); i += 61 {
		lines.WriteString(encoded[i:min(i+61, len(encoded))] + "\n")
	}
	nested := graph.NewList(graph.Str(secret))
	jsonText := show(nested)
	for name, s := range map[string]string{
		"plain": "x" + secret + "y", "query": "x=hunter2%2F%22do%5Cnot%26show", "json": jsonText, "json inside text": "run " + jsonText + " now",
		"base64": base64.StdEncoding.EncodeToString([]byte("x" + secret)), "url base64": base64.RawURLEncoding.EncodeToString([]byte("??>" + secret)),
		"gzip": zipped(t, "x"+secret), "base64 in lines": lines.String(), "python": graph.PyRepr(nested),
	} {
		got := r.Text(s)
		if !strings.Contains(got, Placeholder) || strings.Contains(got, "hunter2") {
			t.Errorf("%s: %q became %q", name, s, got)
		}
		if p, ok := Decode(got); ok && strings.Contains(p, "hunter2") {
			t.Errorf("%s: still encoded in %q", name, got)
		}
	}
	if got := r.Text("abc"); got != Placeholder {
		t.Errorf("a short secret alone became %q", got)
	}
	if got := r.Text("abcdef free"); got != "abcdef free" {
		t.Errorf("a short secret was looked for inside a word: %q", got)
	}
}

func TestShow(t *testing.T) {
	t.Parallel()
	r := Redactor{Show: true}
	r.LearnText("hunter22")
	in := parse(t, `{"password":"hunter22","user_data":"x"}`)
	if got := show(r.Attributes(in, graph.Bool(true))); got != show(in) {
		t.Errorf("got %s", got)
	}
	if got := r.Text("PASSWORD=hunter22"); got != "PASSWORD=hunter22" {
		t.Errorf("got %s", got)
	}
}

// The reference's cases for reading encoded user data.
func TestDecode(t *testing.T) {
	t.Parallel()
	const script = "#!/bin/bash\necho hello\n"
	for in, want := range map[string]string{
		"SGVsbG8sIFdvcmxkIQ==": "Hello, World!", "SGVsbG8": "Hello", zipped(t, script): script,
	} {
		if got, ok := Decode(in); !ok || got != want {
			t.Errorf("%q: %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"AAECAwQFBgcICQoLDA0ODw==", "not base64!", ""} {
		if got, ok := Decode(in); ok {
			t.Errorf("%q decoded to %q", in, got)
		}
	}
}

// 110 in project/qa/ACCEPTANCE-2.md: what is hidden for its name or form is found
// elsewhere, unless it is likely to be a word that means something else there.
func TestStudy(t *testing.T) {
	t.Parallel()
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for attrs, found := range map[string]string{
		`{"password":"s3cret-X"}`:                                                 "s3cret-X",
		`{"list":[{"api_key":"abc123def"}]}`:                                      "abc123def",
		`{"environment":[{"name":"DB_PASSWORD","value":"tr0ubadour"}]}`:           "tr0ubadour",
		`{"env":"[{\"name\":\"API_TOKEN\",\"value\":\"tr0ubadour\"}]"}`:           "tr0ubadour",
		`{"command":"run --password tr0ubadour"}`:                                 "tr0ubadour",
		`{"url":"postgres://app:tr0ubadour@db:5432/app"}`:                         "tr0ubadour",
		`{"connection_string":"postgres://app:tr0ubadour@db:5432/app"}`:           "tr0ubadour",
		`{"user_data":"` + b64("#!/bin/sh\nexport DB_PASSWORD=tr0ubadour") + `"}`: "tr0ubadour",
		`{"master_password":"swordfishes"}`:                                       "swordfishes",
	} {
		var r Redactor
		r.Study("", parse(t, attrs))
		for form, s := range map[string]string{
			"plain": "it is " + found + "!", "base64": b64("u:" + found), "gzip": zipped(t, "x "+found), "JSON": `{"note":"` + found + `"}`,
		} {
			if got := r.Text(s); !strings.Contains(got, Placeholder) || strings.Contains(got, found) {
				t.Errorf("%s, %s: %q", attrs, form, got)
			}
		}
	}
	var r Redactor
	r.Study("", parse(t, `{"password":"postgres","token":"abc","secret_id":"prod-database-1","token_url":"https://login.example.com/x",
		"secret_region":"eu-west-1","api_key":"${var.key}","auth_token":"12345678","secret":"changed","access_key":"aws_iam_access_key.a.id"}`))
	for _, s := range []string{"postgres", "abc", "prod-database-1", "https://login.example.com/x", "eu-west-1", "12345678", "changed", "aws_iam_access_key.a.id"} {
		if got := r.Text("is " + s); got != "is "+s {
			t.Errorf("%q became %q", s, got)
		}
	}
}
