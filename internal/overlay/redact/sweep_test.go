package redact

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

// planted is a secret whose own form says nothing.
const planted = "Zq7Lm2Xv9Rt4"

// form is one way to write a secret into free text.
type form struct {
	text string
	// open is set for what the standard mode does not find, with the reason.
	open string
	// code is the secret in another encoding, none of which may be left.
	code string
}

// wrapped breaks a text into lines, as base64 and PEM do.
func wrapped(s string, n int) string {
	var lines []string
	for ; len(s) > n; s = s[n:] {
		lines = append(lines, s[:n])
	}
	return strings.Join(append(lines, s), "\n")
}

// Sweep is every form in which a secret was found to get through, and those that
// never did, by name.
func sweep(t *testing.T) map[string]form {
	t.Helper()
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	setting := "export DB_PASSWORD=" + planted + "\n"
	long := zipped(t, "#!/bin/sh\n# sets up the application server and its agents\napt-get update && apt-get install -y nginx\n"+setting+"systemctl start nginx postgresql redis\n")
	return map[string]form{
		"option -p":                   {text: "mysql -h db -u app -p " + planted},
		"option -p joined":            {text: "mysqldump -uapp -p" + planted + " shop"},
		"option -p of sshpass":        {text: "sshpass -p " + planted + " ssh app@host"},
		"option -p of an unknown":     {text: "frobnicate -p " + planted, open: "-p is a port, a path or a profile in most programs"},
		"argv":                        {text: `run ["--password", "` + planted + `"] now`},
		"argv whole":                  {text: `["server","--password","` + planted + `"]`},
		"argv equals":                 {text: `["server","--token=` + planted + `"]`},
		"argv yaml":                   {text: "args:\n  - --password\n  - " + planted + "\n"},
		"hash rocket":                 {text: `password => "` + planted + `"`},
		"hash rocket quoted":          {text: `{'password' => '` + planted + `'}`},
		"XML element":                 {text: "<server><password>" + planted + "</password></server>"},
		"XML element attributes":      {text: `<password type="plain">` + planted + "</password>"},
		"XML attribute":               {text: `<user name="app" password="` + planted + `"/>`},
		"XML add":                     {text: `<add key="DbPassword" value="` + planted + `"/>`},
		"entities":                    {text: "{&quot;password&quot;:&quot;" + planted + "&quot;}"},
		"numeric entities":            {text: "x {&#34;password&#34;: &#34;" + planted + "&#34;} y"},
		"URL-encoded JSON":            {text: "q=%7B%22password%22%3A%22" + planted + "%22%7D"},
		"URL-encoded twice":           {text: "q=%257B%2522password%2522%253A%2522" + planted + "%2522%257D"},
		"Bearer":                      {text: "curl -H 'X-Auth: Bearer " + planted + "' https://api.example.com"},
		"Authorization":               {text: "Authorization: " + planted},
		"Authorization Basic":         {text: "Authorization: Basic " + b64("app:"+planted)},
		"Authorization quoted":        {text: `curl -H "Authorization: Token ` + planted + `" https://x.example.com`},
		"PWD":                         {text: "Server=db;Uid=app;Pwd=" + planted + ";"},
		"PWD variable":                {text: "PWD=" + planted},
		"PGPASSWORD":                  {text: "PGPASSWORD=" + planted + " psql"},
		"MYSQL_PWD":                   {text: "MYSQL_PWD=" + planted + " mysql"},
		"pair in prose":               {text: `set {"name": "DB_PASSWORD", "value": "` + planted + `"} there`},
		"connection_string":           {text: `use "connection_string": "` + planted + `" here`},
		"connection_string plain":     {text: "connection_string = " + planted},
		"pwd in JSON":                 {text: `cfg {"pwd": "` + planted + `"} end`},
		"list below a name":           {text: `cfg {"passwords": ["one", "` + planted + `"]} end`},
		"object below a name":         {text: `cfg {"credentials": {"user": "a", "x": "` + planted + `"}} end`},
		"list, no JSON":               {text: `secrets = ["one", "` + planted + `"]`},
		"after a comma":               {text: "password=abc," + planted},
		"after a semicolon":           {text: "export PASSWORD=abc;" + planted},
		"open quote":                  {text: `password = "abc def ` + planted},
		"YAML block":                  {text: "user: app\npassword: |\n  first line\n  " + planted + "\nport: 1\n"},
		"YAML folded":                 {text: "secret_key: >-\n    " + planted + "\n"},
		"truncated JSON":              {text: `{"user": "a", "passwords": ["one", "` + planted + `", "tw`},
		"gzip in lines in prose":      {text: "unpack this:\n" + wrapped(long, 60) + "\nand run it", code: long},
		"gzip in lines behind a name": {text: "content: " + wrapped(long, 76) + "\n", code: long},
		"base64 in lines in prose":    {text: "decode:\n  " + strings.ReplaceAll(wrapped(b64(strings.Repeat("echo hello there\n", 6)+setting), 64), "\n", "\n  ") + "\nand run"},
		"base64 after a path":         {text: "first/" + b64(setting)},
		"base64 after %22":            {text: "x=%22" + b64(setting) + "%22"},
		"base64 whole":                {text: b64(setting)},
		"plain setting":               {text: "DB_PASSWORD=" + planted},
		"no sign at all":              {text: "the launch code is " + planted, open: "nothing says that it is one"},
	}
}

func hiddenIn(t *testing.T, r *Redactor, text string) string {
	t.Helper()
	attrs := &graph.Dict{}
	attrs.Set("description", graph.Str(text))
	return show(r.Attributes(attrs))
}

// leaks reports whether a text has the secret, or its base64.
func leaks(out string) bool {
	if strings.Contains(out, planted) {
		return true
	}
	for i := range 3 {
		code := base64.StdEncoding.EncodeToString([]byte(strings.Repeat(" ", i) + planted))
		if strings.Contains(strings.NewReplacer(`\n`, "", " ", "").Replace(out), code[4:len(code)-4]) {
			return true
		}
	}
	return false
}

// partOf reports whether 16 characters of a code are left.
func partOf(code, out string) bool {
	for i := 0; i+16 <= len(code); i++ {
		if strings.Contains(out, code[i:i+16]) {
			return true
		}
	}
	return false
}

// The standard mode finds what is written like a secret. What it leaves is listed,
// so that the list is right: a form that is found by now has to lose its mark.
func TestSweepStandard(t *testing.T) {
	t.Parallel()
	for name, f := range sweep(t) {
		var r Redactor
		got := hiddenIn(t, &r, f.text)
		if leak := leaks(got) || f.code != "" && partOf(f.code, got); leak != (f.open != "") {
			t.Errorf("%s: leak %v: %q became %s", name, leak, f.text, got)
		}
	}
}

// Ordinary descriptions, scripts, policies and addresses stay as they are, also
// where they talk about secrets.
func TestOrdinaryTexts(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"Bearer tokens are checked by the gateway", "basic authentication is off", "Basic tier for tests", "a bearer of bad news",
		`{"authorization":"COGNITO_USER_POOLS","type":"REST"}`, "authorization = \"NONE\"", "Authorization: Bearer $TOKEN", "Authorization: Bearer ${var.token}",
		"nginx -p /etc/nginx", "docker run -p 8080:80 nginx", "mkdir -p /var/lib/mysql && chown mysql /var/lib/mysql", "ssh -p 2222 host", "psql -p 5432 -h db",
		"mysql -h db -P 3306 -u app", "cp -p a b; mysql --version", "cd $PWD && ls", "PWD=/home/app", "PWD=$PWD",
		"tokens.map(token => token.id)", "const secret => (x)", "<password>", "ssh user:<password>@host", "<b>Password</b> rules apply", "<token/>",
		"<name>web</name><size>3</size>", "a &amp; b &lt;c&gt;", "https://example.com/a%20b?next=https%3A%2F%2Fexample.com%2Fc", "100% of traffic, 50%25 more",
		`{"name": "LOG_LEVEL", "value": "debug"} and more`, "- name: LOG_LEVEL\n  value: debug\n", `x {"a": [1, 2], "b": {"c": "d"}} y`,
		"secrets:\n\nport: 1", "token: true, mode: b", "passwords: []", `secrets = {}`, `secrets = ["arn:aws:secretsmanager:eu-west-1:123456789012:secret:x"]`,
		"10.0.0.0/16, 10.1.0.0/16", "projects/example/locations/europe-west1/services/web-frontend-application",
		"/aws/lambda/orders-processing-function/2024/01/01", "aws_iam_role_policy_attachment\naws_iam_role_policy_document\n", "abcdefghijklmnopqrstuvwxyz\nabcdefghijklmnopqrstuvwxyz\n",
		`{"Effect":"Allow","Action":["secretsmanager:GetSecretValue","kms:Decrypt"],"Resource":"*","Condition":{"StringEquals":{"aws:PrincipalTag/team":"a"}}}`,
		"compass: north", "bypass = on", "pass the salt: now",
	} {
		var r Redactor
		if got := hiddenIn(t, &r, s); strings.Contains(got, Placeholder) {
			t.Errorf("%q became %s", s, got)
		}
	}
}

// What is around a secret stays.
func TestShapesAreNarrow(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{ //nolint:gosec // made up
		"mysql -u app -p x9 shop":                        "mysql -u app -p (sensitive) shop",
		"curl -u app:x9y https://a.example.com":          "curl -u app:(sensitive) https://a.example.com",
		"<db><password>x9</password><port>1</port></db>": "<db><password>(sensitive)</password><port>1</port></db>",
		`<add key="DbPassword" value="x9"/><b/>`:         `<add key="DbPassword" value=(sensitive)/><b/>`,
		"a: 1\npassword: |\n  x\n  y\nport: 1\n":         "a: 1\npassword: (sensitive)\nport: 1\n",
		"- password: >\n    x\n  port: 1\n":              "- password: (sensitive)\n  port: 1\n",
		"passwords:\n- a1\n- b2\nport: 1\n":              "passwords:\n(sensitive)\nport: 1\n",
		"password=a,b;c; run":                            "password=(sensitive); run",
		"password=a;user=b":                              "password=(sensitive);user=b",
		"connection_string=Server=db;User=b;X=c next":    "connection_string=(sensitive) next",
		`["mysql","-p","x9","shop"]`:                     `["mysql","-p","(sensitive)","shop"]`,
		`["server","--token","x9","--port","1"]`:         `["server","--token","(sensitive)","--port","1"]`,
		`cfg {"secrets": ["a1"], "port": 1} end`:         `cfg {"secrets":"(sensitive)","port":1} end`,
		"q=%7B%22password%22%3A%22x9%22%7D&page=2":       "q=(sensitive)&page=2",
		"password => 'x9', port => 1":                    "password => (sensitive), port => 1",
		"Authorization: Basic YTpi, Accept: text/html":   "Authorization: Basic (sensitive), Accept: text/html",
		"run:\n" + wrapped(base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\nexport DB_PASSWORD=x9\necho done")), 20) + "\nthen": "run:\n(sensitive)\n\n\nthen",
	} {
		var r Redactor
		if got := r.Text(in); got != want {
			t.Errorf("%q became\n%q, want\n%q", in, got, want)
		}
	}
}
