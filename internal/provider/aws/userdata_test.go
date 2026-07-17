package aws

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestRenderMicroVMWorkerUserData(t *testing.T) {
	enc, err := renderMicroVMWorkerUserData(microVMWorkerVars{
		Name: "app", Env: "prod", Region: "us-east-1",
		ControlPlaneURL: "https://1.2.3.4:6443",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		t.Fatalf("user-data is not valid base64: %v", err)
	}
	out := string(raw)

	for _, want := range []string{
		`NAME="app"`,
		`REGION="us-east-1"`,
		`CONTROL_PLANE_URL="https://1.2.3.4:6443"`,
		"/bonsai/${NAME}/${ENV}/token",
		"--node-taint bonsai.io/microvm=true:NoSchedule",
		"--node-label bonsai.io/microvm=true",
		`KATA_VER="3.32.0"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("microvm user-data missing %q", want)
		}
	}
	// The k3s containerd base-template directive must survive our own
	// templating verbatim, not be executed.
	if !strings.Contains(out, `{{ template "base" . }}`) {
		t.Fatalf("k3s base-template directive was not emitted literally:\n%s", out)
	}
}
