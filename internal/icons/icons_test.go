package icons

import "testing"

func table(t *testing.T, provider string) *Table {
	t.Helper()
	got, err := For(provider)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestIconPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ provider, resourceType, want string }{
		{"aws", "aws_acm", "resource_images/aws/security-identity/certificate-manager.png"},
		{"aws", "aws_nope", ""},
		{"aws", "aws_vpc", ""}, // a container
		{"azure", "tv_azurerm_server", "resource_images/generic/compute/rack.png"},
		{"gcp", "tv_gcp_client", "resource_images/onprem/client/client.png"},
		{"gcp", "tv_gcp_iot_device", "resource_images/aws/iot/iot-sensor.png"},
	} {
		got, ok := table(t, tc.provider).IconPath(tc.resourceType)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("IconPath(%s) = %q, %v; want %q", tc.resourceType, got, ok, tc.want)
		}
	}
}

func TestContainer(t *testing.T) {
	t.Parallel()
	subnet := table(t, "aws").Container("aws_subnet")
	if subnet == nil || subnet.Class != "SubnetGroup" {
		t.Fatalf("aws_subnet is drawn as %v", subnet)
	}
	if len(subnet.Variants) != 1 || subnet.Variants[0].LabelContains != "Public" {
		t.Errorf("aws_subnet has variants %v", subnet.Variants)
	}
	if got := table(t, "aws").Container("aws_lambda_function"); got != nil {
		t.Errorf("aws_lambda_function is drawn as %v", got)
	}
	if got := table(t, "gcp").Container("google_compute_network"); got == nil || got.PlacedIn == nil {
		t.Errorf("a VPC network's label does not depend on its place: %v", got)
	}
	// The cloud boundaries have no resource type
	for provider, class := range map[string]string{"aws": "AWSGroup", "azure": "AZUREGroup", "gcp": "GCPGroup"} {
		if table(t, provider).Class(class) == nil {
			t.Errorf("%s has no class %s", provider, class)
		}
	}
}
