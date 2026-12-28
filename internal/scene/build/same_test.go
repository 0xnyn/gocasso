package build_test

import (
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/scene/build"
	"github.com/0xnyn/gocasso/internal/scene/label"
)

// Resources that would have the same label show what is different in their
// addresses: the module, the name, or the type. Copies in different containers do
// not need that, and the reference's labels stay as they are.
func TestSameLabels(t *testing.T) {
	t.Parallel()
	st := state(t, `
		aws_vpc.main: aws_subnet.a aws_subnet.b
		aws_subnet.a: module.acm.aws_acm_certificate.this module.acm_alb.aws_acm_certificate.this aws_sqs_queue.this aws_instance.web~1
		aws_subnet.b: aws_sqs_queue.main aws_instance.web~2 aws_lambda_function.f~1 aws_lambda_function.f~2`, "")
	lines := func(opt build.Options) map[string]string {
		s, _ := scenes(t, st, opt)
		got := map[string]string{}
		for _, x := range s.Boxes {
			got[x.Name] = strings.Join(x.Lines, "|")
		}
		return got
	}
	got := lines(build.Options{})
	for name, want := range map[string]string{
		"module.acm.aws_acm_certificate.this":     "ACM Certificate|(acm)",
		"module.acm_alb.aws_acm_certificate.this": "ACM Certificate|(acm_alb)",
		"aws_sqs_queue.this":                      "SQS Queue",
		"aws_sqs_queue.main":                      "SQS Queue Main",
		"aws_instance.web~1":                      "EC2 Web",
		"aws_instance.web~2":                      "EC2 Web",
		"aws_lambda_function.f~1":                 "Lambda F|(#1)",
		"aws_lambda_function.f~2":                 "Lambda F|(#2)",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	for name, text := range lines(build.Options{Reference: true}) {
		if strings.Contains(text, "(") {
			t.Errorf("reference: %s is %q", name, text)
		}
	}
	if got := lines(build.Options{Names: label.ResourceNames})["module.acm_alb.aws_acm_certificate.this"]; !strings.Contains(got, "acm_alb") {
		t.Errorf("with resource names: %q", got)
	}
}
