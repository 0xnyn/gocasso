"""The corpus for internal/ingest/source/pyhcl2: texts, and what python-hcl2
makes of them with TerraVision's options.

    tools/fixtures/run source/corpus.py record            # testdata/hcl/*.jsonl.gz
    tools/fixtures/run source/corpus.py live OUT SEED COUNT   # random cases
    tools/fixtures/run source/corpus.py files OUT DIR...      # every HCL file below

A line is {"name", "in", "out"}, or "error" instead of "out".
"""

import gzip
import io
import json
import pathlib
import random
import sys

REF = pathlib.Path("reference/terravision-0.60")
OUT = pathlib.Path("testdata/hcl")
sys.path.insert(0, str(REF.resolve()))
from modules import helpers  # noqa: E402

SUFFIXES = {".tf", ".tfvars", ".hcl", ".tofu"}


def evaluate(name, text):
    try:
        out = helpers.load_hcl(io.StringIO(text))
        return {"name": name, "in": text, "out": out}
    except Exception as e:  # the reference catches the same
        return {"name": name, "in": text, "error": type(e).__name__}


def files(roots):
    for root in roots:
        for p in sorted(pathlib.Path(root).rglob("*")):
            if p.suffix in SUFFIXES and p.is_file():
                try:
                    yield str(p), p.read_text(encoding="utf8")
                except UnicodeDecodeError:
                    print("not UTF-8:", p, file=sys.stderr)


# Expressions, one per line of the list. Each is tried in several places.
EXPRESSIONS = r'''
1|0|007|-1|-55|- 5|1.5|1.50|-1.5|-0|-0.0|1e10|1E+5|-1.5e-3|1.|.5|123456789012345678901234567890|-9223372036854775808|9223372036854775807|1.0000000000000000001|100000000000000000000000.5
true|false|null|!true|-true|!null|foo|for|in|if|else|endif|endfor|for_each|iffy|in_x|format|null_resource.x|true.x|a.true|a.null.b|a.for|a.in
"a"|""|"a b"|" a "|"a\"b"|"a\\b"|"a\nb"|"a\tb\r"|"\u00e9"|"\U0001F600"|"\ud800"|"\u12"|"\U00110000"|"\q"|"\é"|"\$"|"é日本😀"|"\\n"|"\\\\"|"\\"|"a\"
"${a}"|"${a.b}"|"x${a}"|"${a}x"|"${a}${b}"|"${a}-${b}"|"${"x"}"|"${"${a}"}"|"${"a${b}c"}"|"${ a }"|"${a ? "b" : "c"}"|"${1}"|"${1.50}"|"${true}"|"${null}"|"${-1}"|"${"\"q\""}"|"a\n${"b\n"}c\n"|"${[1,2]}"|"${{a=1}}"|"${}"|"${a"|"${a}}"|"$"|"$$"|"$a"|"$$a"|"$${a}"|"$${a"|"$$${a}"|"$$$${a}"|"%"|"%%"|"%{"|"%%{a}"|"%%%{a}"|"$%{a}"|"a$"|"a%"|"${~ a ~}"|"${a~}"|"${upper("x")}"|"$${a}\n"|"\${a}"|"{}"|"}"
"%{ if a }b%{ endif }"|"%{if a}b%{else}c%{endif}"|"%{~ if a ~}b%{~ else ~}c%{~ endif ~}"|"%{ if a ~}\n%{ endif }\n"|"%{ for x in y }${x}%{ endfor }"|"%{ for i, x in y }${i}%{ endfor }"|"%{~ for x in y ~}\t%{~ endfor ~}"|"%{ if a }%{ if b }c\n%{ endif }d%{ endif }e\n"|"%{ if a }"|"%{ endif }"|"%{ else }"|"%{ endfor }\n"|"%{ endif }%{ if a }\n%{ endif }"|"%{ if a }%{ endfor }\n%{ endif }"|"%{ if a }%{ else }%{ else }\n%{ endif }\n"|"%{ for x in y }%{ else }\n%{ endfor }\n"|"%{ for x in y }%{ endif }"|"%{ if a == \"b\" }c%{ endif }"|"%{ if a == "b" }c%{ endif }"|"%{ if \"a\\\\b\" == c }%{ endif }"|"%{ if a }%{ for x in y }%{ endif }%{ endfor }"|"%{ foo }"|"%{if !a}x%{endif}"
a.b|a.b.c|a[0]|a["b"]|a[b]|a[b.c]|a.0|a.0.b|a.0.1|a.00|a[0].b[1].c|a[*]|a[*].b|a[*].b.c[0]|a.*|a.*.b|a.*.b.*.c|a.*.b[0]|a[*][0]|a[*].b[*].c|a.b[*].c.0|a[-1]|a[b + 1]|a[ 0 ]|a [0]|a . b|a.b-c|a-b|a -b|a - b|a["b"]["c"]|a["${b}"]|a["b.c"].d|"x".y|"x"[0]|[1,2][0]|{a=1}.a|{a=1}["a"]|f(x).y|f(x)[0]|f(x)[*].y|(a).b|(a)[0]|(a)[*].b|data.aws_x.y.z|each.value["a"]|each.key|count.index|self.x|path.module|a.b.c[each.key].d[count.index]|a[*].b == []|a.-b|a[|a]|a[]|a[1,2]
a + b|a+b|a - b|a * b|a / b|a % b|a == b|a != b|a < b|a > b|a <= b|a >= b|a && b|a \|\| b|a + b + c|a + b * c|(a + b) * c|a * (b + c)|!a|!a.b|!(a)|!!a|-a|-(a)|-(1)|-a.b|- a|-"x"|--1|a && !b|a + -b|a + -1|a + -55|a -1|a -55|1 -55|1-1|1 - 1|1+1|a == null|a == true|a == "b"|a == 1.50|a ==b|a = b|a === b|a & b|a \| b|a \|\| b && c|a \|\| b \|\| c|a == b == c|a < b < c|1 / 0|a ?? b|((a))|(((1)))|((a)) + 1|(a) + (b)|(a == b) && (c == d)|a && b \|\| c && d ? e : f
(1)|(1.5)|("a")|("a\"b")|("${a}")|("${a}-${b}")|(true)|(null)|([1])|([1, "a", true, null])|({a = 1})|({a = "b"})|()|(a)|( a )|(a.b)|(a ? b : c)|(f(x))|(<<EOT)|((("a")))|([])|({})|(["it's"])|(a) ? b : c
a ? b : c|a?b:c|a ? b : c ? d : e|a ? b ? c : d : e|(a ? b : c)|a ? "b" : "c"|a == b ? 1 : 2|a ? [] : [1]|a ? {} : {b = 1}|a ? null : b|a ? true : false|a ? (b) : (c)|a ? b|a ? : c|a ? b :: c|!a ? b : c|a ? b.c : d[0]|a ? 1.50 : 007|a ? "x\n" : ""|a ? "${b}" : "${c}-${d}"
f()|f(a)|f( a )|f(a, b)|f(a,b)|f(a,)|f(a, b, )|f(a...)|f(a, b...)|f(a ...)|f(a..., b)|f(,)|f(f(f(a)))|f("a")|f("a\n")|f("a\"b")|f([1, 2])|f({a = 1})|f({a = 1, "b" = "c"})|f({a : 1})|f({a = {b = [1, {c = 2}]}})|f(true, null, 1.50)|f(a ? b : c)|f(a + b)|f((a))|f((1))|f(("a"))|f(-1)|f(!a)|f(a == "b")|a::b::c(d)|a::b(c)|provider::aws::arn_parse(x)|f (a)|f(a)(b)|jsonencode({Version = "2012-10-17", Statement = [{Action = ["s3:*"], Effect = "Allow"}]})|merge(a, {b = "c"})|concat([a], [b])|try(a.b, null)|lookup(a, "b", "")|format("%s-%s", a, b)|f(a b)|for(a)|if(a)|null(a)|f("${a}")|f("a-${b}-${c["d"]}")|cidrsubnet(a, 8, count.index)|file("${path.module}/x.json")|f({ (a) = b })|f({ "${a}" = b })|f({ 1 = 2, 1.5 = 3, true = 4, for = 5 })
[]|[ ]|[1]|[1, 2]|[1,2,]|[1, 2, ]|["a", "b"]|[a, b.c]|[[1], [2]]|[[], {}]|[{a = 1}, {b = 2}]|["${a}"]|[a ? b : c]|[f(x)]|[(a)]|[(1)]|[1 2]|[,]|[1,,2]|[-1, -1.5, - 2]|[a...]|[null, true]|[1e5]|["a\n"]|[for]|[for, in]
{}|{ }|{a = 1}|{a=1}|{a : 1}|{a: 1}|{"a" = 1}|{"a": 1}|{"a" : 1, "b" : 2}|{a = 1, b = 2}|{a = 1, b = 2,}|{a = 1 b = 2}|{(a) = 1}|{(a.b) = 1}|{("a") = 1}|{((a)) = 1}|{a.b = 1}|{a[0] = 1}|{"${a}" = 1}|{"${a}-b" = 1}|{f(a) = 1}|{f("a") = 1}|{1 = 2}|{1.50 = 2}|{007 = 1}|{1e5 = 1}|{-1 = 2}|{true = 1}|{null = 1}|{for = 1}|{in = 1}|{if = 1, else = 2}|{for_each = 1}|{endif = 1}|{a = 1, a = 2}|{a = {b = {c = 1}}}|{a = [1, 2]}|{a = "b"}|{a = "b\n"}|{a = b}|{a = b.c}|{a => 1}|{a == 1}|{a = b == c}|{a = b ? c : d}|{a = b ? c : d, e = 1}|{a ? b : c = 1}|{a + b = 1}|{"a.b/c" = 1}|{"" = 1}|{"a\"b" = 1}|{"a\nb" = 1}|{a, b}|{a}|{a = }|{= 1}|{a = 1;}|{true = {null = 1}}|{a-b = 1}|{é = 1}|{"é" = 1}|{[1] = 2}|{!a = 1}|{(a) = {(b) = [(c)]}}|{ in = "h", for = "x" }|{ name = "n", in = "h" }
[for a in b : c]|[for a in b: c]|[for a in b :c]|[for a, b in c : d]|[for a,b in c : d]|[for a in b : a if c]|[for a in b : a if a != ""]|[for a in b : a.b]|[for a in b : {c = a}]|[for a in b : [c, a]]|[for a in b : f(a)]|[for a in b : [for c in a : c]]|[for a in [1, 2] : a]|[for a in b : "${a}-x"]|[for a in b : a ? c : d]|[for a in b ? c : d : a]|[for a in b : a...]|[for a in b]|[for a : b]|[ for a in b : c ]|[for a in b : (a)]|[for a in b : a if c && d \|\| !e]|[for x in y.z[*].w : x.v]|[for for in b : c]|[for a in in : c]|[for a in b : c][0]|[for a in b : c].d|[for a in b : 1.50]
{for a in b : a => c}|{for a, b in c : a => b}|{for a, b in c : a => b if d}|{for a in b : a => c...}|{for a in b : a => c ...}|{for a in b : a.x => c... if d}|{for a in b : "${a}" => {x = 1}}|{for a in b : "${a}-b" => [1, 2]}|{for a in b : a => {x = {y = 1}}}|{for a in b : (a) => c}|{for a in b : f(a) => c}|{for a in b : a}|{for a in b : a = c}|{for a in b : a => c, d}|{ for a in b : a => c }|{for a in b:a=>c}|{for k, v in {a = 1} : k => v}|{for k, v in a : k => {for x, y in v : x => y}}|{for a in b : a => c ? d : e}|{for a in b : a == c => d}
string|list(string)|map(any)|object({a = string, b = optional(number, 1)})|object({ a = string })|set(object({a = list(string)}))|tuple([string, number])|any|optional(string)|map(object({ for = string }))
"a
b"|"a" "b"|a b|1 2|"a"b|a"b"|'a'|`a`|@|a;|a,|;|\|~|^a|a.b.|a..b|a...b|...|::|=>|#|//|/* x */ a|a /* x */|a /* x */ + /* y */ b|f(/* x */ a)|f(a /* x */)|[/* x */ 1, /* y */ 2]|{/* x */ a = 1 /* y */}|/* a|a */|/**/ a|/***/a|/* a */ /* b */ 1|a.b /* c */ .d|"/* a */"|"# a"|"// a"
'''.strip("\n")

# Texts that a one-line list cannot hold.
DOCUMENTS = [
    "", "\n", " ", "\t\n\n", "#", "# a", "# a\n", "// a", "/* a */", "/* a\nb */\n", "/* a", "\r\n", "\ufeffa = 1", "\x00",
    "a = 1", "a = 1\n", "a = 1\nb = 2", "a = 1 b = 2", "a = 1; b = 2", "a = 1\n\n\n# x\nb = 2 # y\n", "a = 1 // x\nb = 2 /* y */ c = 3\n",
    "a = 1\na = 2", "a {}\na = 1", "a = 1\na {}", "a {}\na {}", "a {}\nb {}\na {}", "a {} b {}", "a {} a = 1\n", "a {\n}\n", "a { b = 1 }", "a { b = 1, c = 2 }",
    "a { b = 1 c = 2 }", "a {\n b = 1\n c = 2\n}", "a {\n\n\n}\n", "a\n{\n}\n", "a # x\n{\n}\n", "a \"b\"\n{\n}\n", "a \"b\" {}", "a b {}", "a \"b\" c \"d\" {}",
    "a \"b\\\"c\" {}", "a \"${b}\" {}", "a \"\" {}", "a \"b\\n\" {}", "a 'b' {}", "a.b {}", "\"a\" {}", "\"a\" = 1", "1 = 2", "a-b = 1", "_a = 1", "é = 1", "A = 1",
    "for = 1", "in = 1", "if = 1", "true = 1", "null {}", "in {}", "for {\n x = 1\n}", "a in {}", "a for \"b\" {}", "for_each = a", "else = 1\nendif = 2\nendfor = 3",
    "a { b { c { d = 1 } } }", "a { b {} b {} }", "a { b = 1\n b {} }", "a {} }", "a {", "a }", "{}", "a = ", "= 1", "a =\n1", "a\n= 1", "a = {\n}", "a = [\n]",
    "a = -2\nb = -3", "a = 1\n-b = 2", "a = 1 -\n2", "a = 1\n- 2", "a = 1 +\n2", "a = 1\n+ 2", "a = b\n&& c", "a = b\n  && c\n  && d\n", "a = b &&\n c", "a = b ||\n\n c", "a = b\n\n&& c", "a = b # x\n&& c", "a = b\n# x\n&& c", "a = b /* x */ && c", "a = b /* x */\n&& c", "a = b && # x\n c", "a = b // x\n  || c\n",
    "a = b\n? c\n: d", "a = b ? c\n: d", "a = b ?\nc :\nd", "a = b\n  ? c\n  : d\ne = 1\n", "a = b ? # x\nc : # y\nd", "a = b # x\n? c : d", "a = (\nb\n)", "a = (\n b\n && c\n)", "a = (\n b &&\n c\n)", "a = ( # x\n b # y\n)", "a = !\nb", "a = (b\n? c\n: d)",
    "a = [\n1,\n2\n]", "a = [\n1,\n2,\n]", "a = [\n1\n,2\n]", "a = [ # x\n1, # y\n# z\n2 # w\n]", "a = [1\n2]", "a = [\n\n\n1\n\n]", "a = [\n  1, 2,\n  3\n]\nb = 1", "a = [ /* x */ ]", "a = [ # x\n]",
    "a = {\nb = 1\nc = 2\n}", "a = {\nb = 1,\nc = 2,\n}", "a = {\nb = 1\n,c = 2\n}", "a = {\nb = 1 # x\n# y\nc = 2\n}", "a = { # x\nb = 1 }", "a = {\n\nb = 1\n\n\nc = 2\n\n}", "a = {\nb =\n1\n}", "a = {\nb\n= 1\n}", "a = {\nin = 1\nfor = 2\n}", "a = {\nfor = 2\nin = 1\n}", "a = {\nb : 1\nc : 2\n}", "a = {\n\"b\" : 1\n\"c\" = 2\n(d) = 3\n}", "a = {\nif = 1\n}\n", "a = {\n b = c\n + d\n e = 1\n}", "a = {\n b = -1\n c = -d\n}", "a = {\nb = c ? d : e\nf = 1\n}", "a = {\nb = c == d\ne = 1\n}", "a = {\nb = c == d # x\ne = 1\n}", "a = {\ntrue = 1\nfalse = 2\n}",
    "a = f(\nb,\nc\n)", "a = f(\nb,\nc,\n)", "a = f(\n)", "a = f(\nb...\n)", "a = f(b\n, c)", "a = f( # x\nb # y\n, # z\nc)", "a = f\n(b)", "a = f(\n\n{\nb = 1\n}\n)", "a = f({\nb = 1\nc = [\n1,\n]\n})", "a = f(b +\nc)", "a = f(b\n+ c)", "a = f(b\n- c)",
    "a = [\nfor b in c :\nd\n]", "a = [\nfor b in c : d\nif e\n]", "a = [for b in c : d\n]", "a = {\nfor b in c :\nd => e\n}", "a = {\nfor b, c in d : b => c\nif e\n}\n", "a = {\nfor b in c : d => e...\n}", "a = {\nfor b in c : d =>\ne\n...\nif f\n}", "a = [ # x\nfor b in c : # y\nd # z\n]", "a = [for\nb in c : d]", "a = [for b,\nc in d : e]", "a = [for b, c\nin d : e]", "a = [for b\nin d : e]", "a = [for b in\nd : e]", "a = [for b in d\n: e]", "a = {for b in c : d\n=> e}", "a = [for b in c : d == e\nif f]", "a = [for b in c && d\n: e]",
    "a = b[\n0\n]", "a = b\n[0]", "a = b\n.c", "a = b.\nc", "a = b[ # x\n0]", "a = b[0\n]", "a = b[c == d\n]",
    "a = <<E\nE\n", "a = <<EOT\nx\nEOT\n", "a = <<EOT\nx\nEOT", "a = <<EOT\nx\n  EOT\n", "a = <<EOT\n  x\n y\nEOT\n", "a = <<EOT\n\nx\n\nEOT\n", "a = <<EOT\n\n\nEOT\n", "a = <<EOT\n\nEOT\n", "a = <<EOT\nx  \n\t\nEOT\n", "a = <<EOT\n${b}\nEOT\n", "a = <<EOT\n${b} \"c\" \\n \\\" $${d}\nEOT\n", "a = <<EOT\nEOTx\nxEOT\nEOT x\nEOT\n", "a = <<EOT\nx\nEOT b = 1\n", "a = <<EOT \nx\nEOT\n", "a = << EOT\nx\nEOT\n", "a = <<\"EOT\"\nx\nEOT\n", "a = <<EOT\nx", "a = <<1\nx\n1\n", "a = <<_E\nx\n_E\n", "a = <<A.B-c_1\nx\nA.B-c_1\n", "a = <<EOT\nEOT\nEOT\n", "a = <<A\nA A\nA\n",
    "a = <<-EOT\nx\nEOT\n", "a = <<-EOT\n    x\n      y\n    EOT\n", "a = <<-EOT\n    x\n\n      y\n  EOT\n", "a = <<-EOT\n\tx\n\ty\n\tEOT\n", "a = <<-EOT\n  \tx\n  y\nEOT\n", "a = <<-EOT\n  \"x\" \\n\n  ${b[\"c\"]}\n  EOT\n", "a = <<-EOT\n      \n  x\n \nEOT\n", "a = <<-EOT\n   \nEOT\n", "a = <<-EOT\nEOT\n", "a = <<-E\n  x\n  E\nb = 1\n",
    "a = f(<<EOT\nx\nEOT\n)", "a = f(<<-EOT\n  x\n  \"y\"\n  EOT\n, b)", "a = [<<EOT\nx\nEOT\n, 1]", "a = {\nb = <<EOT\nx\nEOT\nc = 1\n}", "a = {\nb = <<EOT\nx\nEOT\n\nc = 1\n}", "a = (<<EOT\n${x}\nEOT\n)", "a = f(<<EOT\n${x}\nEOT\n)", "a = b ? <<EOT\nx\nEOT\n: c", "a = <<EOT\nx\nEOT\n+ b", "a { b = <<EOT\nx\nEOT\n}", "a {\nb = <<EOT\nx\nEOT\n}\n", "a {\nb = <<-EOT\n  x\n  EOT\n\n  c {}\n}\n",
    "a = \"b\nc\"", "a = \"b\\\nc\"", "a = \"${\nb\n}\"", "a = \"${b\n}\"", "a = \"${b +\nc}\"", "a = \"${f(\nb\n)}\"", "a = \"${b # }\n}\"", "a = \"b\r\nc\"",
    "a = 1\r\nb = 2\r\n", "a {\r\n  b = [\r\n 1,\r\n ]\r\n}\r\n", "a = <<EOT\r\nx\r\ny\r\nEOT\r\n", "a = <<-EOT\r\n  x\r\n  y\r\n  EOT\r\n", "a = <<EOT\r\nEOT\r\n", "# a\r\nb = c\r\n&& d\r\n", "a = 1\rb = 2", "a = \"b\\\r\nc\"",
    "a = 1\u00a0", "a\u00a0= 1", "a = <<EOT\nx\n\u00a0EOT\n", "a = <<EOT\nx\n\x0b\x1cEOT\n", "a = <<-EOT\n  \u3000\n x\nEOT\n", "a = \"\u2028\"", "a = \"\x0b\x1f\"", "# é\u2028b\na = 1", "a = 1 # 日本\nb = \"日本\" # x",
    'variable "x" {\n  type = object({\n    a = string\n    b = optional(list(string), [])\n  })\n  default = {}\n  validation {\n    condition = length(var.x) > 0 && can(regex("^[a-z\\\\d]+$", var.x))\n    error_message = "Bad \\"x\\"."\n  }\n}\n',
    'resource "a" "b" {\n  for_each = toset(var.c)\n  dynamic "d" {\n    for_each = var.e\n    iterator = it\n    content {\n      f = it.value["g"]\n    }\n  }\n  lifecycle {\n    ignore_changes = [tags["x"], y]\n  }\n  provider = aws.west\n  depends_on = [a.c, module.d]\n}\n',
    'terraform {\n  required_version = ">= 1.0"\n  required_providers {\n    aws = {\n      source = "hashicorp/aws"\n      version = "~> 5.0"\n      configuration_aliases = [aws.a]\n    }\n  }\n  backend "s3" {}\n}\nprovider "aws" {\n  alias = "west"\n  default_tags { tags = { A = "b" } }\n}\n',
    'resource "a" "b" {}\nresource "a" "c" {}\nresource "d" "b" {}\nlocals { a = 1 }\nlocals {\n  b = local.a\n}\noutput "o" { value = a.b.c }\nmodule "m" { source = "./m" }\ndata "x" "y" {}\n',
    "a = 9" + "9" * 4298, "a = 9" + "9" * 4300, "a = " + "(" * 40 + "1" + ")" * 40, "a = " + "[" * 40 + "]" * 40, "a = " + " + ".join("b" * 80),
]


def snippets():
    for line in EXPRESSIONS.replace("\\|", "\x01").split("|"):
        yield from (e.replace("\x01", "|") for e in ([line] if line.startswith('"a\nb"') else line.split("\n")))


PLACES = {
    "value": "a = @",
    "then": "a = @\nb = 1\n",
    "block": 'r "t" "n" {\n  a = @\n  b { c = @ }\n}\n',
    "list": "a = [@, @]",
    "object": "a = {\n  b = @\n  c = @ }",
    "call": "a = f(@, x)",
    "template": 'a = "p-${@}-s"',
    "parens": "a = (@)",
    "operand": "a = x == @ && @",
}


def fixed():
    seen = set()
    for i, e in enumerate(snippets()):
        for place, frame in PLACES.items():
            text = frame.replace("@", e)
            if text not in seen:
                seen.add(text)
                yield f"expr-{i}-{place}", text
    for i, text in enumerate(DOCUMENTS):
        yield f"doc-{i}", text


class Generator:
    """Random HCL, mostly valid, with random spacing and comments."""

    def __init__(self, rng):
        self.r = rng

    def pick(self, *options):
        return self.r.choice(options)

    def often(self, p):
        return self.r.random() < p

    def sp(self):
        return self.r.choices(["", " ", "  ", "\t", " /* c */ "], [4, 8, 1, 1, 0.3])[0]

    def nl(self):
        return self.r.choices(["", " ", "\n", "\n  ", " # c\n", " // c\n  ", "\n\n", "/* c\n */", "\r\n", "\n# c\n"], [30, 30, 8, 8, 2, 2, 2, 1, 1, 1])[0]

    def name(self):
        return self.r.choice(["a", "b", "c1", "foo_bar", "x-y", "each", "value", "var", "local", "aws_vpc", "main", "id", "for", "in", "if", "true", "null", "for_each", "else", "iffy", "endif"][: self.pick(12, 12, 12, 21)])

    def chars(self):
        return "".join(self.r.choice(["a", "b c", " ", "-", "/", ".", ":", "\\n", "\\t", '\\"', "\\\\", "\\u00e9", "\\d", "$", "%", "$$", "%%", "$${x}", "%%{y}", "{", "}", "'", "é", "😀", "#", "//", "=", "~", "\n", "*"]) for _ in range(self.r.randint(0, 5)))

    def string(self, d):
        out = '"'
        for _ in range(self.r.randint(0, 3)):
            k = self.r.random()
            if k < 0.55 or d <= 0:
                out += self.chars()
            elif k < 0.9:
                out += "${" + self.sp() + self.expr(d - 1) + self.sp() + "}"
            else:
                a, b = self.pick("", "~"), self.pick("", "~")
                body = self.chars() + self.pick("", "${a}", "%{ if b }\\n%{ endif }")
                if self.often(0.5):
                    out += "%{" + a + self.sp() + "if " + self.expr(d - 1) + self.sp() + b + "}" + body
                    if self.often(0.4):
                        out += "%{" + b + " else " + a + "}" + self.chars()
                    out += "%{" + a + "endif" + b + "}"
                else:
                    out += "%{" + a + "for x" + self.pick("", ", y", ",y") + " in " + self.expr(d - 1) + self.sp() + b + "}" + body + "%{ endfor }"
        return out + '"'

    def heredoc(self):
        dash, mark = self.pick("", "-"), self.pick("EOT", "E", "EOF", "A.b-c")
        lines = [self.pick("", " ", "  ", "    ", "\t") + self.pick("", "x", '"q"', "\\n \\", "${a.b}", mark + "x", "é  ", "%{ if a }") for _ in range(self.r.randint(0, 4))]
        end = self.pick("\n", "\n", "\n", "\r\n")
        return f"<<{dash}{mark}{end}" + "".join(line + end for line in lines) + self.pick("", "  ", "\t") + mark + end

    def expr(self, d):
        if d <= 0:
            return self.pick(self.name(), self.name() + "." + self.name(), str(self.r.randint(0, 200)), "1.50", "-3", "2e3", "true", "false", "null", '"s"', '""', "[]", "{}")
        e, s, n = (lambda: self.expr(d - 1 - (self.r.random() < 0.3))), self.sp, self.nl
        k = self.r.randint(0, 19)
        if k <= 1:
            return self.string(d)
        if k <= 3:
            return e() + s() + self.pick(n(), "") + self.pick("+", "-", "*", "/", "%", "==", "!=", "<", ">", "<=", ">=", "&&", "||") + s() + self.pick(n(), "") + e()
        if k == 4:
            return self.pick("-", "!", "- ", "! ") + e()
        if k == 5:
            return "(" + n() + e() + n() + ")"
        if k == 6:
            return e() + n() + "?" + n() + e() + n() + ":" + n() + e()
        if k <= 8:
            args = ("," + n()).join(n() + e() for _ in range(self.r.randint(0, 3)))
            return self.pick("f", "merge", "jsonencode", "a::b::c") + "(" + args + (self.pick("", "", "", ",", "...", " ...") if args else "") + n() + ")"
        if k <= 10:
            items = ("," + n()).join(n() + e() + n() for _ in range(self.r.randint(0, 3)))
            return "[" + items + (self.pick("", ",", "," + n()) if items else "") + "]"
        if k <= 12:
            out = "{" + n()
            for _ in range(self.r.randint(0, 3)):
                key = self.pick(self.name(), self.name(), '"k"', self.string(1), "(" + self.expr(1) + ")", self.expr(1), "1")
                out += key + s() + self.pick("=", "=", ":") + s() + e() + self.pick(",", ", ", "\n", "\n  ", ",\n", " # c\n", n())
            return out + n() + "}"
        if k <= 15:
            out = self.pick(self.name(), self.name(), e(), "(" + e() + ")", "f(x)")
            for _ in range(self.r.randint(1, 3)):
                out += self.pick("." + self.name(), "." + self.name(), "[0]", "[" + n() + e() + n() + "]", ".0", "[*]", ".*", "[*]." + self.name(), ".*." + self.name())
            return out
        if k <= 17:
            v = self.pick("x", "x, y", "x,y", "x ,y")
            head = "for" + self.pick(" ", " ", n() or " ") + v + " in " + n() + e() + self.pick(" ", "", n()) + ":" + n()
            cond = n() + " if " + e() if self.often(0.4) else ""
            if self.often(0.5):
                return "[" + n() + head + e() + cond + n() + "]"
            return "{" + n() + head + e() + s() + "=>" + n() + e() + self.pick("", "", "...", " ...") + cond + n() + "}"
        if k == 18:
            return self.heredoc()
        return self.expr(0)

    def body(self, d):
        out = self.pick("", "\n")
        for _ in range(self.r.randint(0, 4)):
            out += self.pick("", "  ")
            if self.often(0.7) or d <= 0:
                out += self.name() + self.sp() + "=" + self.sp() + self.expr(self.r.randint(0, 4))
            else:
                labels = "".join(" " + self.pick('"l"', self.name(), self.string(0)) for _ in range(self.r.randint(0, 2)))
                out += self.name() + labels + self.pick(" ", "", "\n") + "{" + self.body(d - 1) + "}"
            out += self.r.choices(["\n", "\n\n", " # c\n", "\n# c\n", "\r\n", " ", ""], [20, 3, 2, 2, 1, 0.7, 0.3])[0]
        return out

    def mutate(self, text):
        for _ in range(self.r.randint(1, 3)):
            if not text:
                break
            i, j = self.r.randrange(len(text)), self.r.randint(1, 4)
            k = self.r.randint(0, 3)
            if k == 0:
                text = text[:i] + text[i + j :]
            elif k == 1:
                text = text[:i] + self.r.choice(list("\"'{}[]()$%\\=:.,?!&|+-*/~<># \n\r\t0a_") + ["${", "%{", "/*", "*/", "//", "<<E\n", "=>", "...", "::", " if ", " in ", " for "]) + text[i:]
            elif k == 2:
                text = text[:i] + text[i : i + j] + text[i:]
            else:
                at = self.r.randrange(len(text))
                text = text[:i] + text[at : at + self.r.randint(1, 12)] + text[i:]
        return text


def generated(seed, count, seeds=()):
    rng = random.Random(seed)
    g = Generator(rng)
    for i in range(count):
        k = rng.random()
        if k < 0.45:
            yield f"rand-{seed}-{i}", "a = " + g.expr(rng.randint(1, 4)) + g.pick("", "\n", "\nb = 1\n")
        elif k < 0.65:
            yield f"body-{seed}-{i}", g.body(2)
        elif k < 0.85 or not seeds:
            yield f"mutant-{seed}-{i}", g.mutate("a = " + g.expr(rng.randint(1, 3)) + "\nb = 1\n")
        else:
            # A few lines of a real file, damaged.
            lines = rng.choice(seeds).splitlines(keepends=True)
            at = rng.randrange(len(lines) or 1)
            yield f"damaged-{seed}-{i}", g.mutate("".join(lines[at : at + rng.randint(1, 25)]))


def write(out, cases):
    n = failed = 0
    for name, text in cases:
        case = evaluate(name, text)
        n, failed = n + 1, failed + ("error" in case)
        out.write(json.dumps(case) + "\n")
    print(f"{n} cases, python-hcl2 rejects {failed}", file=sys.stderr)


def record(name, cases):
    """Writes one case at a time; OUT / name is name if that is absolute."""
    with open(OUT / name, "wb") as raw, gzip.GzipFile("", "wb", 9, raw, mtime=0) as z:
        with io.TextIOWrapper(z, encoding="utf8") as out:
            print(name, end=": ", file=sys.stderr)
            write(out, cases)


def main():
    sys.setrecursionlimit(1000)
    mode, *args = sys.argv[1:]
    seeds = [t for _, t in files([REF / "tests/fixtures"]) if t]
    if mode == "record":
        OUT.mkdir(parents=True, exist_ok=True)
        record("files.jsonl.gz", files([REF, "testdata/hcl/configs", "testdata/plans"]))
        record("snippets.jsonl.gz", fixed())
        record("random.jsonl.gz", generated(1, 6000, seeds))
    elif mode == "live":
        record(pathlib.Path(args[0]).resolve(), generated(int(args[1]), int(args[2]), seeds))
    elif mode == "files":
        record(pathlib.Path(args[0]).resolve(), files(args[1:]))


if __name__ == "__main__":
    main()
